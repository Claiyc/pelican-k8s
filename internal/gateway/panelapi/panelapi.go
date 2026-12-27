// Package panelapi serves the node-facing Wings HTTP API to the Panel and
// browsers (ARCHITECTURE.md 5.2).
package panelapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	googleuuid "github.com/google/uuid"
	"github.com/pelican/wings/system"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/gateway/agents"
	"github.com/Claiyc/pelican-k8s/internal/gateway/config"
	"github.com/Claiyc/pelican-k8s/internal/gateway/jwtx"
	"github.com/Claiyc/pelican-k8s/internal/gateway/panel"
	"github.com/Claiyc/pelican-k8s/internal/gateway/serversync"
	"github.com/Claiyc/pelican-k8s/internal/gateway/store"
	"github.com/Claiyc/pelican-k8s/internal/httpserver"
	"github.com/Claiyc/pelican-k8s/internal/operator/settings"
	"github.com/Claiyc/pelican-k8s/internal/version"
)

// Handler serves the Panel-facing API.
type Handler struct {
	Cfg    *config.Config
	Store  *store.Store
	Agents *agents.Resolver
	Sync   *serversync.Syncer
	Log    *slog.Logger
	// WS handles websocket upgrades (set by the wsproxy package).
	WS http.Handler
	// Diagnostics renders the /api/diagnostics report.
	Diagnostics func(ctx context.Context) string
	// Pools offers the addresses a load balancer can assign, so the Panel's
	// allocation form does not invite IPs that will never be announced. Nil
	// disables discovery.
	Pools AddressPools
}

// AddressPools reports the addresses a load balancer is configured to hand out.
type AddressPools interface {
	Addresses(ctx context.Context) []string
}

// Routes returns the HTTP handler.
func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version.Version})
	})
	mux.HandleFunc("GET "+backupDownloadPath, h.signedProxy(backupDownloadScope, false))
	mux.HandleFunc("GET /download/file", h.signedProxy("file-download", false))
	mux.HandleFunc("POST /upload/file", h.signedProxy("file-upload", false))
	mux.HandleFunc("GET /api/servers/{server}/ws", h.websocket)
	mux.HandleFunc("POST /api/transfers", h.transfers)

	auth := h.requireNodeToken
	mux.HandleFunc("POST /api/update", auth(h.update))
	mux.HandleFunc("GET /api/system", auth(h.systemInfo))
	mux.HandleFunc("GET /api/diagnostics", auth(h.diagnostics))
	mux.HandleFunc("GET /api/system/docker/disk", auth(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, system.DockerDiskUsage{}) }))
	mux.HandleFunc("DELETE /api/system/docker/image/prune", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ImagesDeleted": nil, "SpaceReclaimed": 0})
	}))
	mux.HandleFunc("GET /api/system/ips", auth(h.systemIPs))
	mux.HandleFunc("GET /api/system/utilization", auth(h.utilization))
	mux.HandleFunc("GET "+extensionPrefix+"/info", auth(h.extensionInfo))
	mux.HandleFunc("GET "+extensionPrefix+"/servers", auth(h.extensionServers))
	mux.HandleFunc("GET "+extensionPrefix+"/servers/{uuid}", auth(h.extensionServer))
	mux.HandleFunc("GET "+extensionPrefix+"/topology", auth(h.extensionTopology))
	mux.HandleFunc("GET /api/servers", auth(h.listServers))
	mux.HandleFunc("POST /api/servers", auth(h.createServer))
	mux.HandleFunc("DELETE /api/transfers/{server}", auth(h.unsupported))
	mux.HandleFunc("DELETE /api/backups/{server}/{backup}", auth(h.deleteKeptBackup))
	mux.HandleFunc("POST /api/deauthorize-user", auth(h.deauthorize))

	mux.HandleFunc("GET /api/servers/{server}", auth(h.serverExists(h.getServer)))
	mux.HandleFunc("DELETE /api/servers/{server}", auth(h.serverExists(h.deleteServer)))
	mux.HandleFunc("POST /api/servers/{server}/sync", auth(h.serverExists(h.syncServer)))
	mux.HandleFunc("POST /api/servers/{server}/install", auth(h.serverExists(h.install(false))))
	mux.HandleFunc("POST /api/servers/{server}/reinstall", auth(h.serverExists(h.install(true))))
	mux.HandleFunc("POST /api/servers/{server}/power", auth(h.serverExists(h.power)))
	mux.HandleFunc("POST /api/servers/{server}/transfer", auth(h.serverExists(h.unsupported)))
	mux.HandleFunc("DELETE /api/servers/{server}/transfer", auth(h.serverExists(h.unsupported)))
	mux.HandleFunc("POST /api/servers/{server}/backup", auth(h.serverExists(h.backupProxy)))
	mux.HandleFunc("POST /api/servers/{server}/backup/{backup}/restore", auth(h.serverExists(h.backupProxy)))
	// Everything else under a server is proxied by prefix.
	mux.HandleFunc("/api/servers/{server}/", auth(h.serverExists(h.proxy)))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "The requested resource does not exist.")
	})
	return h.wrap(mux)
}

// wrap sets the Wings User-Agent and CORS headers on every response, answers
// preflight requests and recovers panics.
func (h *Handler) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("User-Agent", h.Cfg.UserAgent())
		h.setCORS(w.Header(), r.Header.Get("Origin"))
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		defer func() {
			if rec := recover(); rec != nil {
				h.Log.Error("panic in panel api", "error", rec, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// setCORS lets the Panel's pages read answers, as Wings does
// (router/middleware SetAccessControlHeaders): the browser uploads files to the
// node and checks whether it reaches it. An origin that is not allowed is
// answered with the Panel's, which its browser refuses.
func (h *Handler) setCORS(header http.Header, origin string) {
	allow := h.Cfg.PanelURL
	if origin != h.Cfg.PanelURL {
		for _, o := range h.Cfg.AllowedOrigins {
			if o == "*" || o == origin {
				allow = o
				break
			}
		}
	}
	header.Set("Access-Control-Allow-Origin", allow)
	header.Set("Access-Control-Allow-Credentials", "true")
	header.Set("Access-Control-Allow-Methods", "GET, POST, PATCH, PUT, DELETE, OPTIONS")
	header.Set("Access-Control-Allow-Headers", "Accept, Accept-Encoding, Authorization, Cache-Control, Content-Type, Content-Length, Origin, X-Real-IP, X-CSRF-Token")
	header.Set("Access-Control-Max-Age", "7200")
	header.Add("Vary", "Origin")
}

func (h *Handler) requireNodeToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
		if len(auth) != 2 || auth[0] != "Bearer" {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "The required authorization heads were not present in the request.")
			return
		}
		if subtle.ConstantTimeCompare([]byte(auth[1]), []byte(h.Cfg.NodeToken)) != 1 {
			writeError(w, http.StatusForbidden, "You are not authorized to access this endpoint.")
			return
		}
		httpserver.ClearDeadlines(w)
		next(w, r)
	}
}

func (h *Handler) serverExists(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.Store.Exists(r.Context(), r.PathValue("server")) {
			writeError(w, http.StatusNotFound, "The requested resource does not exist on this instance.")
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func (h *Handler) unsupported(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotImplemented, "This transfer operation is not supported by pelican-k8s in this version; only receiving a server is.")
}

// TransferAgentWait is how long an incoming transfer waits for the agent of
// the server it creates: a new volume and pod, not a replacement.
var TransferAgentWait = 3 * time.Minute

// TransferCallTimeout bounds each cluster and Panel step of an incoming
// transfer (creating its server, removing it again).
var TransferCallTimeout = 60 * time.Second

// transfers receives a server another node pushes here (a Panel transfer).
// The Panel signs the push with this node's token and names the server in the
// subject. The server is created without an install and the request, re-signed
// for its agent, is proxied there: the agent's Wings extracts the archive and
// reports the result through the remote API (remoteapi.transferResult).
func (h *Handler) transfers(w http.ResponseWriter, r *http.Request) {
	auth := strings.SplitN(r.Header.Get("Authorization"), " ", 2)
	if len(auth) != 2 || auth[0] != "Bearer" {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "The required authorization headers were not present in the request.")
		return
	}
	claims, raw, err := jwtx.Verify([]byte(auth[1]), []byte(h.Cfg.NodeToken))
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	uuid := claims.Subject
	if _, err := googleuuid.Parse(uuid); err != nil || len(uuid) != 36 || !strings.Contains(" "+claims.Scope+" ", " transfer ") {
		writeError(w, http.StatusForbidden, "Forbidden.")
		return
	}
	// The body is the whole server archive.
	httpserver.ClearDeadlines(w)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), TransferCallTimeout)
	defer cancel()
	created, err := h.Sync.AdoptForTransfer(ctx, uuid)
	if err != nil {
		switch {
		case errors.Is(err, serversync.ErrTransferConflict):
			h.Log.Warn("incoming transfer refused", "uuid", uuid, "error", err)
			writeError(w, http.StatusConflict, err.Error())
		case panel.IsNotFound(err):
			h.Log.Warn("incoming transfer refused", "uuid", uuid, "error", err)
			writeError(w, http.StatusNotFound, "The requested resource does not exist on this instance.")
		default:
			h.Log.Error("incoming transfer failed", "uuid", uuid, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to create server: "+err.Error())
		}
		return
	}
	h.Log.Info("incoming transfer", "uuid", uuid)
	// No agent, no transfer: the source reports the failure to the Panel itself
	// and no result will reach the remote API, so remove what this push created.
	giveUp := func(ctx context.Context) {
		if !created {
			return
		}
		// Its own deadline: the wait for the agent can outlast the adoption's.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), TransferCallTimeout)
		defer cancel()
		if err := h.Sync.FinishTransfer(ctx, uuid, false); err != nil {
			h.Log.Warn("cannot remove the server of an abandoned transfer", "uuid", uuid, "error", err)
		}
	}
	t, err := h.Agents.WaitFor(r.Context(), uuid, TransferAgentWait)
	if err != nil {
		giveUp(r.Context())
		h.agentUnavailable(w, err)
		return
	}
	resigned, err := jwtx.Resign(raw, []byte(t.Token))
	if err != nil {
		giveUp(r.Context())
		writeError(w, 500, err.Error())
		return
	}
	h.Agents.Proxy(w, r, t, func(out *http.Request) {
		out.Header.Set("Authorization", "Bearer "+string(resigned))
	})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"applied": false})
}

func (h *Handler) systemInfo(w http.ResponseWriter, r *http.Request) {
	kernel := "unknown"
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(b))
	}
	info := system.Information{
		Version: h.Cfg.AdvertisedVersion,
		Docker: system.DockerInformation{
			Version:    "kubernetes",
			Cgroups:    system.DockerCgroups{Driver: "systemd", Version: "2"},
			Containers: system.DockerContainers{},
			Storage:    system.DockerStorage{Driver: "csi", Filesystem: "pvc"},
			Runc:       system.DockerRunc{Version: "pelican-k8s " + version.Version},
		},
		System: system.System{Architecture: runtime.GOARCH, CPUThreads: runtime.NumCPU(), KernelVersion: kernel, OS: "kubernetes", OSType: "linux"},
	}
	if n, err := h.countServers(r.Context()); err == nil {
		info.Docker.Containers.Total = n.total
		info.Docker.Containers.Running = n.running
		info.Docker.Containers.Stopped = n.total - n.running
	}
	if r.URL.Query().Get("v") == "2" {
		writeJSON(w, 200, info)
		return
	}
	writeJSON(w, 200, map[string]any{
		"architecture": info.System.Architecture, "cpu_count": info.System.CPUThreads, "kernel_version": info.System.KernelVersion,
		"os": info.System.OSType, "version": info.Version,
	})
}

type counts struct{ total, running int }

func (h *Handler) countServers(ctx context.Context) (counts, error) {
	list, err := h.Store.List(ctx)
	if err != nil {
		return counts{}, err
	}
	c := counts{total: len(list)}
	for _, gs := range list {
		if gs.Status.Process.State == v1alpha1.ProcessRunning || gs.Status.Process.State == v1alpha1.ProcessStarting {
			c.running++
		}
	}
	return c, nil
}

func (h *Handler) diagnostics(w http.ResponseWriter, r *http.Request) {
	var report string
	if h.Diagnostics != nil {
		report = h.Diagnostics(r.Context())
	} else {
		report = "pelican-k8s gateway " + version.Version + "\n"
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(report))
}

func (h *Handler) systemIPs(w http.ResponseWriter, r *http.Request) {
	ips, _ := h.addresses(r.Context())
	if ips == nil {
		ips = []string{}
	}
	writeJSON(w, 200, system.IpAddresses{IpAddresses: ips})
}

func (h *Handler) utilization(w http.ResponseWriter, r *http.Request) {
	u := system.Utilization{DiskDetails: []system.DiskInfo{}}
	nodes := &corev1.NodeList{}
	if err := h.Store.Client.List(r.Context(), nodes); err == nil {
		for _, n := range nodes.Items {
			u.MemoryTotal += nonNegative(n.Status.Allocatable.Memory().Value())
			u.DiskTotal += nonNegative(n.Status.Allocatable.StorageEphemeral().Value())
		}
	}
	if list, err := h.Store.List(r.Context()); err == nil {
		for _, gs := range list {
			if gs.Status.Usage != nil {
				u.MemoryUsed += nonNegative(gs.Status.Usage.MemoryBytes)
				u.DiskUsed += nonNegative(gs.Status.Usage.DiskBytes)
			}
		}
	}
	writeJSON(w, 200, u)
}

// apiResponse mirrors Wings' server.APIResponse for servers without a reachable agent.
func (h *Handler) fallbackState(ctx context.Context, gs *v1alpha1.GameServer) map[string]any {
	state := gs.Status.Process.State
	if state == "" {
		state = v1alpha1.ProcessOffline
	}
	// Without an agent pod nothing is known about the server; a missing
	// game pod is the normal state of a stopped server.
	pod, _ := h.Store.AgentPod(ctx, gs.Spec.Panel.UUID)
	if pod == nil {
		state = "missing"
	}
	st, _ := settings.Parse(gs.Spec.Panel.Settings)
	var cfg any = json.RawMessage(gs.Spec.Panel.Settings.Raw)
	suspended := st != nil && st.Suspended
	return map[string]any{
		"state":         state,
		"is_suspended":  suspended,
		"utilization":   map[string]any{"memory_bytes": 0, "memory_limit_bytes": 0, "cpu_absolute": 0, "network": map[string]any{"rx_bytes": 0, "tx_bytes": 0}, "disk_io": map[string]any{"read_bytes": 0, "write_bytes": 0}, "uptime": 0, "state": state, "disk_bytes": 0},
		"configuration": cfg,
	}
}

// serverState asks the agent for the server's state, polling it within poll,
// and otherwise answers from the GameServer, reading it within ctx.
func (h *Handler) serverState(ctx, poll context.Context, gs *v1alpha1.GameServer) json.RawMessage {
	t, err := h.Agents.Resolve(ctx, gs.Spec.Panel.UUID)
	if err == nil {
		if body, err := h.Agents.State(poll, t, false); err == nil && json.Valid(body) {
			return body
		}
	}
	b, _ := json.Marshal(h.fallbackState(ctx, gs))
	return b
}

// The Panel lists a node's servers in one GET /api/servers with a 5 s limit
// (DaemonServerRepository::getAllDetails) and marks the whole node unreachable
// when it is not answered in time. The agents are therefore polled a few at a
// time, and once listBudget has passed the servers not polled yet are answered
// from their GameServers.
var (
	listParallel = 16
	listBudget   = 3 * time.Second
)

func (h *Handler) listServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := h.Store.List(ctx)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	poll, cancel := context.WithTimeout(ctx, listBudget)
	defer cancel()
	out := make([]json.RawMessage, len(list))
	slots := make(chan struct{}, max(listParallel, 1))
	var wg sync.WaitGroup
	for i := range list {
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-poll.Done():
				// A cached state is still served; a poll would fail at once.
			}
			out[i] = h.serverState(ctx, poll, &list[i])
		})
	}
	wg.Wait()
	writeJSON(w, 200, out)
}

func (h *Handler) getServer(w http.ResponseWriter, r *http.Request) {
	gs, err := h.Store.Get(r.Context(), r.PathValue("server"))
	if err != nil {
		writeError(w, 404, "The requested resource does not exist on this instance.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(h.serverState(r.Context(), r.Context(), gs))
}

func (h *Handler) createServer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UUID              string `json:"uuid"`
		StartOnCompletion bool   `json:"start_on_completion"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.UUID) != 36 {
		writeError(w, http.StatusUnprocessableEntity, "The data provided in the request could not be validated.")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 60*time.Second)
	defer cancel()
	if err := h.Sync.Create(ctx, body.UUID, body.StartOnCompletion); err != nil {
		h.Log.Error("create server failed", "uuid", body.UUID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create server: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) deleteServer(w http.ResponseWriter, r *http.Request) {
	if err := h.Sync.Delete(r.Context(), r.PathValue("server")); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	h.Agents.Invalidate(r.PathValue("server"))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) syncServer(w http.ResponseWriter, r *http.Request) {
	if err := h.Sync.Sync(r.Context(), r.PathValue("server")); err != nil {
		h.Log.Error("sync failed", "uuid", r.PathValue("server"), "error", err)
		writeError(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) install(reinstall bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uuid := r.PathValue("server")
		if reinstall {
			if gs, err := h.Store.Get(r.Context(), uuid); err == nil && gs.Status.Power.LastAction != nil && time.Since(gs.Status.Power.LastAction.At.Time) < 3*time.Second {
				writeError(w, http.StatusConflict, "Cannot execute server reinstall event while another power action is running.")
				return
			}
		}
		if err := h.Sync.RequestInstall(r.Context(), uuid, reinstall); err != nil {
			h.Log.Error("install request failed", "uuid", uuid, "error", err)
			writeError(w, 500, err.Error())
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}

func (h *Handler) power(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, 400, "invalid body")
		return
	}
	switch body.Action {
	case "start", "stop", "restart", "kill":
	default:
		writeError(w, http.StatusUnprocessableEntity, `The power action provided was not valid, should be one of "stop", "start", "restart", "kill"`)
		return
	}
	uuid := r.PathValue("server")
	if body.Action == "start" || body.Action == "restart" {
		if gs, err := h.Store.Get(r.Context(), uuid); err == nil {
			if st, err := settings.Parse(gs.Spec.Panel.Settings); err == nil && st.Suspended {
				writeError(w, http.StatusBadRequest, "Cannot start or restart a server that is suspended.")
				return
			}
		}
	}
	if err := h.Sync.Power(r.Context(), uuid, body.Action); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) deauthorize(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	var data struct {
		User    string   `json:"user"`
		Servers []string `json:"servers"`
	}
	_ = json.Unmarshal(body, &data)
	targets := data.Servers
	if len(targets) == 0 {
		list, _ := h.Store.List(r.Context())
		for _, gs := range list {
			targets = append(targets, gs.Spec.Panel.UUID)
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	for _, uuid := range targets {
		t, err := h.Agents.Resolve(ctx, uuid)
		if err != nil {
			continue
		}
		payload, _ := json.Marshal(map[string]any{"user": data.User, "servers": []string{uuid}})
		if _, _, err := h.Agents.Do(ctx, t, http.MethodPost, "/api/deauthorize-user", strings.NewReader(string(payload)), "application/json"); err != nil {
			h.Log.Warn("deauthorize forward failed", "uuid", uuid, "error", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteKeptBackup deletes a local backup by its server's UUID, which the
// Panel sends for a backup kept after its server was deleted, and after a 404
// from DELETE /api/servers/:s/backup/:b. A server this node has is asked
// through its agent. Without the server there is no backup: local backups live
// on the agent's scratch volume and go with it (ARCHITECTURE.md 8.7), so the
// answer is Wings' 404, which the Panel accepts. Identifiers that are not
// canonical UUIDs are a 400, as in Wings.
func (h *Handler) deleteKeptBackup(w http.ResponseWriter, r *http.Request) {
	if !canonicalUUID(r.PathValue("server")) {
		writeError(w, http.StatusBadRequest, "The server identifier must be a valid UUID.")
		return
	}
	if !canonicalUUID(r.PathValue("backup")) {
		writeError(w, http.StatusBadRequest, "The backup identifier must be a valid UUID.")
		return
	}
	if !h.Store.Exists(r.Context(), r.PathValue("server")) {
		writeError(w, http.StatusNotFound, "The requested backup was not found on this node.")
		return
	}
	h.proxy(w, r)
}

// canonicalUUID reports whether value is a UUID in its canonical lowercase
// form, which is how Wings accepts identifiers it uses in paths.
func canonicalUUID(value string) bool {
	parsed, err := googleuuid.Parse(value)
	return err == nil && value == parsed.String()
}

// proxy forwards a server-scoped request to its agent.
func (h *Handler) proxy(w http.ResponseWriter, r *http.Request) {
	uuid := r.PathValue("server")
	t, err := h.Agents.Wait(r.Context(), uuid)
	if err != nil {
		h.agentUnavailable(w, err)
		return
	}
	h.Agents.Proxy(w, r, t, nil)
}

// backupProxy records the backup as pending so the agent's remote-API calls
// for it are allowed, then proxies. An agent that refuses the backup or
// restore, or cannot be reached, runs nothing, so its record is dropped again.
func (h *Handler) backupProxy(w http.ResponseWriter, r *http.Request) {
	uuid := r.PathValue("server")
	backup := h.readBackupBody(r, uuid)
	t, err := h.Agents.Wait(r.Context(), uuid)
	if err != nil {
		h.agentUnavailable(w, err)
		return
	}
	if backup == "" {
		h.Agents.Proxy(w, r, t, nil)
		return
	}
	// Recorded before the agent sees the request: it may report on the
	// backup before it answers.
	added := false
	err = h.Store.UpdateBackups(r.Context(), uuid, func(live []v1alpha1.PendingBackup, agent string) []v1alpha1.PendingBackup {
		added = false
		for _, p := range live {
			if p.UUID == backup {
				return live
			}
		}
		added = true
		return append(live, v1alpha1.PendingBackup{UUID: backup, StartedAt: nowMeta(), Agent: agent})
	})
	if err != nil {
		h.Log.Warn("cannot record the pending backup", "uuid", uuid, "error", err)
	}
	rec := &statusRecorder{ResponseWriter: w}
	h.Agents.Proxy(rec, r, t, nil)
	if added && (rec.status < 200 || rec.status > 299) {
		// WithoutCancel: the client may be gone, the record must still go.
		ctx := context.WithoutCancel(r.Context())
		if err := h.Store.UpdateBackups(ctx, uuid, func(live []v1alpha1.PendingBackup, _ string) []v1alpha1.PendingBackup {
			return withoutBackup(live, backup)
		}); err != nil {
			h.Log.Warn("cannot drop the refused backup", "uuid", uuid, "error", err)
		}
	}
}

// backupDownloadPath and backupDownloadScope are Wings' backup download route
// and the scope of its JWT.
const (
	backupDownloadPath  = "/download/backup"
	backupDownloadScope = "backup-download"
)

// gatewayIssuer is the iss claim of the JWTs the gateway mints itself
// (sourceBackupToken); the Panel's carry its own URL.
const gatewayIssuer = "pelican-k8s-gateway"

// issuedNow returns the claims with iat set to now and nbf jwtx.NotBeforeSkew
// before it.
func issuedNow(raw json.RawMessage) json.RawMessage {
	var claims map[string]json.RawMessage
	if json.Unmarshal(raw, &claims) != nil {
		return raw
	}
	now := time.Now()
	claims["iat"], _ = json.Marshal(now.Unix())
	claims["nbf"], _ = json.Marshal(now.Add(-jwtx.NotBeforeSkew).Unix())
	out, _ := json.Marshal(claims) // values decoded from JSON
	return out
}

// sourceBackupTTL is how long the link to another server's local backup works.
// The agent opens it before it answers the restore request.
const sourceBackupTTL = 15 * time.Minute

// linkSourceBackup points a restore at a backup on another server's agent.
// Every server here has an agent and a scratch volume of its own, while the
// Panel sees one node, so:
//
//   - a restore of another server's local backup (adapter wings,
//     source_server) comes without a link, because Wings would find the backup
//     on its own disk. The archive is on the source server's agent; the restore
//     gets a link to it, a backup-download JWT for the source server signed with
//     the node token like the Panel's.
//   - a link to this node's own GET /download/backup leads to the gateway's
//     public address, which agents cannot reach. The Panel sends one with every
//     in-place restore (the user's download link, adapter wings) and, with
//     adapter s3, for a backup that is already being restored elsewhere.
//
// Both links go to the gateway's backup download on the remote API listener,
// which agents reach and which re-signs the token for the agent of its
// server_uuid (BackupDownload). Wings in the target agent only uses a link
// for a local backup it does not have. It returns false when the body is left
// as it is.
func (h *Handler) linkSourceBackup(ctx context.Context, uuid, backup string, body []byte) ([]byte, bool) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return nil, false
	}
	var data struct {
		Adapter      string `json:"adapter"`
		DownloadURL  string `json:"download_url"`
		SourceServer string `json:"source_server"`
	}
	if json.Unmarshal(body, &data) != nil {
		return nil, false
	}
	var link string
	switch {
	case data.DownloadURL != "":
		query, ok := h.ownBackupLink(data.DownloadURL)
		if !ok {
			return nil, false
		}
		link = h.Cfg.RemoteURL + backupDownloadPath + "?" + query
	case data.Adapter == "wings" && data.SourceServer != "" && data.SourceServer != uuid && h.Store.Exists(ctx, data.SourceServer):
		link = h.Cfg.RemoteURL + backupDownloadPath + "?token=" + h.sourceBackupToken(data.SourceServer, backup)
	default:
		return nil, false
	}
	// Marshalling a string, and an object of values that were decoded from
	// JSON, cannot fail.
	fields["download_url"], _ = json.Marshal(link)
	out, _ := json.Marshal(fields)
	return out, true
}

// ownBackupLink reports whether link is a backup download of this node: the
// path is /download/backup and the token is signed with the node token, which
// no other node's links are. It returns the link's query.
func (h *Handler) ownBackupLink(link string) (string, bool) {
	u, err := url.Parse(link)
	if err != nil || u.Path != backupDownloadPath {
		return "", false
	}
	claims, _, err := jwtx.Verify([]byte(u.Query().Get("token")), []byte(h.Cfg.NodeToken))
	if err != nil || !strings.Contains(" "+claims.Scope+" ", " "+backupDownloadScope+" ") {
		return "", false
	}
	return u.RawQuery, true
}

// sourceBackupToken returns a backup-download JWT for a local backup of
// server, signed with the node token. Like the Panel's restore links it names
// no user.
func (h *Handler) sourceBackupToken(server, backup string) string {
	now := time.Now()
	// Neither can fail: the claims are strings and numbers, and HS256 signs
	// any valid JSON payload.
	raw, _ := json.Marshal(map[string]any{
		"iss": gatewayIssuer, "iat": now.Unix(), "nbf": now.Add(-jwtx.NotBeforeSkew).Unix(), "exp": now.Add(sourceBackupTTL).Unix(),
		"jti": googleuuid.NewString(), "unique_id": googleuuid.NewString(),
		"server_uuid": server, "backup_uuid": backup, "scope": backupDownloadScope,
	})
	token, _ := jwtx.Resign(raw, []byte(h.Cfg.NodeToken))
	return string(token)
}

// BackupDownload serves backup downloads to agents on the remote API
// listener, for restores of another server's local backup (linkSourceBackup).
// It is the Panel-facing GET /download/backup: the token is verified with the
// node token and re-signed for the agent of its server_uuid. Like every
// gateway response it carries the Wings User-Agent, and a panic is answered
// with a 500.
func (h *Handler) BackupDownload() http.Handler {
	return h.wrap(h.signedProxy(backupDownloadScope, true))
}

// readBackupBody reads the body of a backup or restore request, puts it back
// for the proxy and returns the backup's UUID: from the path for a restore,
// whose body may get a link to another server's backup (linkSourceBackup), or
// from the body for a new backup.
func (h *Handler) readBackupBody(r *http.Request, uuid string) string {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	backup := r.PathValue("backup")
	if backup == "" {
		var data struct {
			UUID string `json:"uuid"`
		}
		_ = json.Unmarshal(body, &data)
		backup = data.UUID
	} else if linked, ok := h.linkSourceBackup(r.Context(), uuid, backup, body); ok {
		body = linked
	}
	r.Body = io.NopCloser(strings.NewReader(string(body)))
	r.ContentLength = int64(len(body))
	return backup
}

// withoutBackup returns the entries other than backup.
func withoutBackup(pending []v1alpha1.PendingBackup, backup string) []v1alpha1.PendingBackup {
	out := []v1alpha1.PendingBackup{}
	for _, p := range pending {
		if p.UUID != backup {
			out = append(out, p)
		}
	}
	return out
}

// statusRecorder notes the status code a handler writes.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (h *Handler) agentUnavailable(w http.ResponseWriter, err error) {
	if errors.Is(err, agents.ErrUnavailable) {
		writeError(w, http.StatusServiceUnavailable, "server pod unavailable")
		return
	}
	if apierrors.IsNotFound(err) {
		writeError(w, http.StatusNotFound, "The requested resource does not exist on this instance.")
		return
	}
	writeError(w, http.StatusBadGateway, err.Error())
}

// signedProxy verifies the Panel-signed JWT in ?token=, re-signs it for the
// target agent and proxies the request (section 8.4).
//
// With refreshOwn, a token the gateway minted itself (sourceBackupToken) is
// re-signed as issued now, once its agent is up: Wings refuses a token issued
// before it started, and the source agent may have restarted while the
// restore waited for the target agent and then for it. Tokens the Panel
// issued keep their claims.
func (h *Handler) signedProxy(scope string, refreshOwn bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		claims, raw, err := jwtx.Verify([]byte(token), []byte(h.Cfg.NodeToken))
		if err != nil {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		// A server this node does not have has no agent to wait for: a backup
		// kept after its server was deleted went with the agent's scratch volume.
		if claims.ServerUUID == "" || !strings.Contains(" "+claims.Scope+" ", " "+scope+" ") || !h.Store.Exists(r.Context(), claims.ServerUUID) {
			writeError(w, http.StatusNotFound, "The requested resource was not found on this server.")
			return
		}
		// Uploads and downloads take as long as the file needs.
		httpserver.ClearDeadlines(w)
		t, err := h.Agents.Wait(r.Context(), claims.ServerUUID)
		if err != nil {
			h.agentUnavailable(w, err)
			return
		}
		if refreshOwn && claims.Issuer == gatewayIssuer {
			raw = issuedNow(raw)
		}
		resigned, err := jwtx.Resign(raw, []byte(t.Token))
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		h.Agents.Proxy(w, r, t, func(out *http.Request) {
			q := out.URL.Query()
			q.Set("token", string(resigned))
			out.URL.RawQuery = q.Encode()
		})
	}
}

func (h *Handler) websocket(w http.ResponseWriter, r *http.Request) {
	if h.WS == nil {
		writeError(w, 500, "websocket proxy not configured")
		return
	}
	h.WS.ServeHTTP(w, r)
}
