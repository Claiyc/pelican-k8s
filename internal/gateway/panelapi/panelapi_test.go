package panelapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gbrlsnchs/jwt/v3"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/gateway/agents"
	"github.com/Claiyc/pelican-k8s/internal/gateway/config"
	"github.com/Claiyc/pelican-k8s/internal/gateway/jwtx"
	"github.com/Claiyc/pelican-k8s/internal/gateway/panel"
	"github.com/Claiyc/pelican-k8s/internal/gateway/serversync"
	"github.com/Claiyc/pelican-k8s/internal/gateway/store"
	"github.com/Claiyc/pelican-k8s/internal/httpserver/httpservertest"
	"github.com/Claiyc/pelican-k8s/internal/operator/names"
	"github.com/Claiyc/pelican-k8s/test/fakepanel"
)

const (
	ns        = "pelican-servers"
	nodeID    = "nodeid"
	nodeToken = "node-token-secret"
	agentID   = "agentid"
	agentTok  = "agent-token-secret"
	uuid      = "1a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
	otherUUID = "9a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"
)

// defaultUUID names uuid where a parameter shadows it.
const defaultUUID = uuid

// agentCall is one request the fake agent received.
type agentCall struct {
	method, uri, auth, body string
}

type fixture struct {
	t     *testing.T
	c     client.Client
	st    *store.Store
	fp    *fakepanel.Panel
	h     *Handler
	srv   *httptest.Server
	agent *httptest.Server

	mu        sync.Mutex
	agentCall []agentCall
	// stateStatus is the status the fake agent answers for the server state.
	stateStatus int
	// backupStatus, when set, is the agent's answer to backup calls.
	backupStatus int
	// stateHang, when set, makes the fake agent hold state requests until the
	// caller gives up.
	stateHang bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	cls := &v1alpha1.GameServerClass{ObjectMeta: metav1.ObjectMeta{Name: "default"}}
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: "node-1"},
		Status: corev1.NodeStatus{Allocatable: corev1.ResourceList{
			corev1.ResourceMemory:           resource.MustParse("8Gi"),
			corev1.ResourceEphemeralStorage: resource.MustParse("100Gi"),
		}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&v1alpha1.GameServer{}).WithObjects(cls, node).
		// The fake ignores the context; the API server does not.
		WithInterceptorFuncs(interceptor.Funcs{Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return c.Delete(ctx, obj, opts...)
		}}).Build()
	st := store.New(c, ns, "default")

	fp := fakepanel.New(nodeID, nodeToken)
	fp.Add(&fakepanel.Server{
		UUID: uuid, Settings: fakepanel.PaperSettings(uuid, 30565, 1024), ProcessConfiguration: fakepanel.PaperProcessConfiguration(),
		Install: fakepanel.InstallScript{ContainerImage: "img", Entrypoint: "ash", Script: "echo"},
	})
	ps := httptest.NewServer(fp.Handler())
	t.Cleanup(ps.Close)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{PanelURL: ps.URL, NodeTokenID: nodeID, NodeToken: nodeToken, ServersNamespace: ns, AdvertisedVersion: "1.2.3", StateCacheTTL: time.Millisecond}
	pc := panel.New(ps.URL, nodeID, nodeToken, cfg.UserAgent())

	f := &fixture{t: t, c: c, st: st, fp: fp, stateStatus: 200}
	f.agent = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.agentCall = append(f.agentCall, agentCall{r.Method, r.URL.RequestURI(), r.Header.Get("Authorization"), string(b)})
		status, backupStatus, hang := f.stateStatus, f.backupStatus, f.stateHang
		f.mu.Unlock()
		if backupStatus != 0 && strings.Contains(r.URL.Path, "/backup") {
			w.WriteHeader(backupStatus)
			return
		}
		w.Header().Set("User-Agent", "Pelican Wings/agent (id:secret)")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if strings.HasPrefix(r.URL.Path, "/api/servers/") && strings.Count(r.URL.Path, "/") == 3 {
			if hang {
				<-r.Context().Done()
				return
			}
			if status != 200 {
				w.WriteHeader(status)
				return
			}
			_, _ = w.Write([]byte(`{"state":"running","from":"agent"}`))
			return
		}
		_, _ = w.Write([]byte("agent says " + r.URL.Path))
	}))
	t.Cleanup(f.agent.Close)

	res := agents.NewResolver(st, time.Millisecond)
	res.HTTPWait, res.Poll = 50*time.Millisecond, 10*time.Millisecond
	agentAddr := strings.TrimPrefix(f.agent.URL, "http://")
	res.Transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, agentAddr)
	}
	f.h = &Handler{
		Cfg: cfg, Store: st, Agents: res, Log: log,
		Sync: &serversync.Syncer{Store: st, Panel: pc, Timezone: "UTC", Log: log},
	}
	f.srv = httptest.NewServer(f.h.Routes())
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fixture) calls() []agentCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agentCall(nil), f.agentCall...)
}

func (f *fixture) do(method, path, body string, token string) (int, string, http.Header) {
	f.t.Helper()
	req, err := http.NewRequest(method, f.srv.URL+path, strings.NewReader(body))
	if err != nil {
		f.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

// node calls with the node token.
func (f *fixture) node(method, path, body string) (int, string) {
	f.t.Helper()
	code, b, _ := f.do(method, path, body, nodeToken)
	return code, b
}

func (f *fixture) create() {
	f.t.Helper()
	if err := f.h.Sync.Create(context.Background(), uuid, false); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) addPod() {
	f.t.Helper()
	f.addPodFor(uuid)
}

// addPodFor gives a server a ready agent pod and its agent Secret.
func (f *fixture) addPodFor(uuid string) {
	f.t.Helper()
	ctx := context.Background()
	started := true
	uid := types.UID("agent-pod-1")
	if uuid != defaultUUID {
		uid = types.UID("agent-pod-" + uuid)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: names.AgentPod(uuid), Namespace: ns, UID: uid}}
	if err := f.c.Create(ctx, pod); err != nil {
		f.t.Fatal(err)
	}
	pod.Status = corev1.PodStatus{PodIP: "10.0.0.1", ContainerStatuses: []corev1.ContainerStatus{{Name: "agent", Started: &started}}}
	if err := f.c.Status().Update(ctx, pod); err != nil {
		f.t.Fatal(err)
	}
	sec := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: names.AgentSecret(uuid), Namespace: ns,
		Labels: map[string]string{v1alpha1.LabelServerUUID: uuid, v1alpha1.LabelComponent: "agent"}},
		Data: map[string][]byte{"token_id": []byte(agentID), "token": []byte(agentTok)}}
	if err := f.c.Create(ctx, sec); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) gs() *v1alpha1.GameServer {
	f.t.Helper()
	gs, err := f.st.Get(context.Background(), uuid)
	if err != nil {
		f.t.Fatal(err)
	}
	return gs
}

func decodeMap(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("body %q: %v", s, err)
	}
	return m
}

func TestHealthzNeedsNoAuthAndSetsUserAgent(t *testing.T) {
	f := newFixture(t)
	code, body, hdr := f.do("GET", "/healthz", "", "")
	if code != 200 || decodeMap(t, body)["ok"] != true {
		t.Fatalf("%d %s", code, body)
	}
	if got := hdr.Get("User-Agent"); got != "Pelican Wings/v1.2.3 (id:nodeid)" {
		t.Fatalf("User-Agent = %q", got)
	}
}

func TestNodeTokenAuth(t *testing.T) {
	f := newFixture(t)
	tests := []struct {
		name, header string
		code         int
	}{
		{"missing", "", 401},
		{"wrong scheme", "Basic abc", 401},
		{"no token", "Bearer", 401},
		{"wrong token", "Bearer nope", 403},
		{"right token", "Bearer " + nodeToken, 200},
	}
	for _, tt := range tests {
		req, _ := http.NewRequest("GET", f.srv.URL+"/api/system", nil)
		if tt.header != "" {
			req.Header.Set("Authorization", tt.header)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tt.code {
			t.Errorf("%s: %d, want %d", tt.name, res.StatusCode, tt.code)
		}
		if tt.code == 401 && res.Header.Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: missing WWW-Authenticate", tt.name)
		}
	}
}

func TestUnknownRouteAndPanicRecovery(t *testing.T) {
	f := newFixture(t)
	if code, body, _ := f.do("GET", "/nope", "", ""); code != 404 || !strings.Contains(body, "does not exist") {
		t.Fatalf("%d %s", code, body)
	}
	f.h.Diagnostics = func(context.Context) string { panic("boom") }
	if code, body := f.node("GET", "/api/diagnostics", ""); code != 500 || !strings.Contains(body, "internal error") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestStaticEndpoints(t *testing.T) {
	f := newFixture(t)
	if code, body := f.node("POST", "/api/update", ""); code != 200 || decodeMap(t, body)["applied"] != false {
		t.Fatalf("update: %d %s", code, body)
	}
	if code, body := f.node("GET", "/api/system/docker/disk", ""); code != 200 || decodeMap(t, body) == nil {
		t.Fatalf("disk: %d %s", code, body)
	}
	if code, body := f.node("DELETE", "/api/system/docker/image/prune", ""); code != 200 || decodeMap(t, body)["SpaceReclaimed"] != float64(0) {
		t.Fatalf("prune: %d %s", code, body)
	}
}

func TestUnsupportedTransfers(t *testing.T) {
	f := newFixture(t)
	f.create()
	for _, c := range [][2]string{
		{"DELETE", "/api/transfers/" + uuid},
		{"POST", "/api/servers/" + uuid + "/transfer"},
		{"DELETE", "/api/servers/" + uuid + "/transfer"},
	} {
		if code, body := f.node(c[0], c[1], ""); code != 501 || !strings.Contains(body, "not supported") {
			t.Errorf("%s %s: %d %s", c[0], c[1], code, body)
		}
	}
	// A transfer of a server that does not exist is a 404 first.
	if code, _ := f.node("POST", "/api/servers/"+otherUUID+"/transfer", ""); code != 404 {
		t.Fatalf("code = %d", code)
	}
}

func TestSystemInfo(t *testing.T) {
	f := newFixture(t)
	f.create()
	if err := f.st.PatchStatus(context.Background(), uuid, map[string]any{"process": map[string]any{"state": "running"}}); err != nil {
		t.Fatal(err)
	}
	code, body := f.node("GET", "/api/system", "")
	m := decodeMap(t, body)
	if code != 200 || m["version"] != "1.2.3" || m["os"] != "linux" || m["architecture"] == "" || m["cpu_count"].(float64) < 1 {
		t.Fatalf("v1: %d %s", code, body)
	}

	code, body = f.node("GET", "/api/system?v=2", "")
	m = decodeMap(t, body)
	if code != 200 || m["version"] != "1.2.3" {
		t.Fatalf("v2: %d %s", code, body)
	}
	docker := m["docker"].(map[string]any)
	containers := docker["containers"].(map[string]any)
	if containers["total"] != float64(1) || containers["running"] != float64(1) || containers["stopped"] != float64(0) {
		t.Fatalf("containers = %v", containers)
	}
	if docker["storage"].(map[string]any)["driver"] != "csi" {
		t.Fatalf("docker = %v", docker)
	}
}

func TestDiagnostics(t *testing.T) {
	f := newFixture(t)
	code, body, hdr := f.do("GET", "/api/diagnostics", "", nodeToken)
	if code != 200 || !strings.HasPrefix(body, "pelican-k8s gateway ") || !strings.HasPrefix(hdr.Get("Content-Type"), "text/plain") {
		t.Fatalf("default: %d %q %v", code, body, hdr)
	}
	f.h.Diagnostics = func(context.Context) string { return "custom report" }
	if code, body := f.node("GET", "/api/diagnostics", ""); code != 200 || body != "custom report" {
		t.Fatalf("custom: %d %q", code, body)
	}
}

func TestUtilization(t *testing.T) {
	f := newFixture(t)
	f.create()
	now := metav1.Now()
	if err := f.st.PatchStatus(context.Background(), uuid, map[string]any{"usage": map[string]any{"memoryBytes": 1000, "diskBytes": 2000, "updatedAt": now}}); err != nil {
		t.Fatal(err)
	}
	code, body := f.node("GET", "/api/system/utilization", "")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	m := decodeMap(t, body)
	var u struct {
		MemoryTotal, MemoryUsed, DiskTotal, DiskUsed float64
	}
	u.MemoryTotal, _ = m["memory_total"].(float64)
	u.MemoryUsed, _ = m["memory_used"].(float64)
	u.DiskTotal, _ = m["disk_total"].(float64)
	u.DiskUsed, _ = m["disk_used"].(float64)
	if u.MemoryTotal != 8<<30 || u.DiskTotal != 100<<30 || u.MemoryUsed != 1000 || u.DiskUsed != 2000 {
		t.Fatalf("utilization = %s", body)
	}
}

func TestListAndGetServerFallbackState(t *testing.T) {
	f := newFixture(t)
	f.create()

	// Without a pod the state is "missing" and the configuration is served.
	code, body := f.node("GET", "/api/servers/"+uuid, "")
	m := decodeMap(t, body)
	if code != 200 || m["state"] != "missing" || m["is_suspended"] != false || m["configuration"].(map[string]any)["uuid"] != uuid {
		t.Fatalf("get: %d %s", code, body)
	}
	if m["utilization"].(map[string]any)["state"] != "missing" {
		t.Fatalf("utilization = %v", m["utilization"])
	}

	code, body = f.node("GET", "/api/servers", "")
	var list []map[string]any
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != 200 || len(list) != 1 || list[0]["state"] != "missing" {
		t.Fatalf("list: %d %s (%v)", code, body, err)
	}

	// With a pod, the recorded process state is used when the agent is unreachable.
	f.addPod()
	f.mu.Lock()
	f.stateStatus = 500
	f.mu.Unlock()
	if err := f.st.PatchStatus(context.Background(), uuid, map[string]any{"process": map[string]any{"state": "starting"}}); err != nil {
		t.Fatal(err)
	}
	_, body = f.node("GET", "/api/servers/"+uuid, "")
	if decodeMap(t, body)["state"] != "starting" {
		t.Fatalf("body = %s", body)
	}
	// No recorded state means offline.
	if err := f.st.PatchStatus(context.Background(), uuid, map[string]any{"process": map[string]any{"state": ""}}); err != nil {
		t.Fatal(err)
	}
	_, body = f.node("GET", "/api/servers/"+uuid, "")
	if decodeMap(t, body)["state"] != "offline" {
		t.Fatalf("body = %s", body)
	}

	if code, _ := f.node("GET", "/api/servers/"+otherUUID, ""); code != 404 {
		t.Fatalf("unknown server code = %d", code)
	}
}

func TestFallbackStateReportsSuspension(t *testing.T) {
	f := newFixture(t)
	f.fp.Get(uuid).Settings["suspended"] = true
	f.create()
	_, body := f.node("GET", "/api/servers/"+uuid, "")
	if decodeMap(t, body)["is_suspended"] != true {
		t.Fatalf("body = %s", body)
	}
}

func TestGetServerUsesAgentState(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	code, body := f.node("GET", "/api/servers/"+uuid, "")
	if code != 200 || decodeMap(t, body)["from"] != "agent" {
		t.Fatalf("%d %s", code, body)
	}
	calls := f.calls()
	if len(calls) == 0 || calls[0].auth != "Bearer "+agentTok {
		t.Fatalf("agent calls = %+v", calls)
	}
	_, body = f.node("GET", "/api/servers", "")
	if !strings.Contains(body, `"from":"agent"`) {
		t.Fatalf("list = %s", body)
	}
}

func TestListServersBoundsAgentPolls(t *testing.T) {
	oldParallel, oldBudget := listParallel, listBudget
	listParallel, listBudget = 2, 300*time.Millisecond
	t.Cleanup(func() { listParallel, listBudget = oldParallel, oldBudget })

	f := newFixture(t)
	uuids := f.addRunningServers(t, 5)

	// Answering agents: every entry comes from its agent.
	list, _ := f.listServers(t, len(uuids))
	for _, e := range list {
		if e["from"] != "agent" {
			t.Fatalf("entry not from its agent: %v", e)
		}
	}

	// Hanging agents: one at a time they would take 900 ms each, 5.4 s in all,
	// past the Panel's 5 s. The list answers within its budget instead, from
	// the GameServers.
	f.mu.Lock()
	f.stateHang = true
	f.mu.Unlock()
	time.Sleep(5 * time.Millisecond) // past the state cache TTL
	start := time.Now()
	list, body := f.listServers(t, len(uuids))
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("list took %s", took)
	}
	seen := map[string]bool{}
	for _, e := range list {
		u, _ := e["configuration"].(map[string]any)["uuid"].(string)
		if e["state"] != "running" || e["from"] != nil {
			t.Fatalf("entry %s not from its GameServer: %v", u, e)
		}
		seen[u] = true
	}
	for _, u := range uuids {
		if !seen[u] {
			t.Fatalf("server %s missing from %s", u, body)
		}
	}
}

// addRunningServers adds n Panel servers next to uuid and creates each one
// with an agent pod and a running process; it returns all their UUIDs.
func (f *fixture) addRunningServers(t *testing.T, n int) []string {
	t.Helper()
	uuids := []string{uuid}
	for i := range n {
		u := fmt.Sprintf("%08d-5e6f-4a7b-8c9d-0e1f2a3b4c5d", i)
		f.fp.Add(&fakepanel.Server{UUID: u, Settings: fakepanel.PaperSettings(u, 30566+i, 1024), ProcessConfiguration: fakepanel.PaperProcessConfiguration()})
		uuids = append(uuids, u)
	}
	for _, u := range uuids {
		if err := f.h.Sync.Create(context.Background(), u, false); err != nil {
			t.Fatal(err)
		}
		f.addPodFor(u)
		if err := f.st.PatchStatus(context.Background(), u, map[string]any{"process": map[string]any{"state": "running"}}); err != nil {
			t.Fatal(err)
		}
	}
	return uuids
}

// listServers calls GET /api/servers and wants a 200 with want entries.
func (f *fixture) listServers(t *testing.T, want int) ([]map[string]any, string) {
	t.Helper()
	code, body := f.node("GET", "/api/servers", "")
	var list []map[string]any
	if err := json.Unmarshal([]byte(body), &list); err != nil || code != 200 || len(list) != want {
		t.Fatalf("list: %d %s (%v)", code, body, err)
	}
	return list, body
}

func TestCreateServer(t *testing.T) {
	f := newFixture(t)
	for name, body := range map[string]string{
		"not json":  `nope`,
		"short id":  `{"uuid":"abc"}`,
		"no id":     `{}`,
		"long id":   `{"uuid":"` + uuid + `0"}`,
		"wrong typ": `{"uuid":5}`,
	} {
		if code, b := f.node("POST", "/api/servers", body); code != 422 || !strings.Contains(b, "could not be validated") {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
	if code, body := f.node("POST", "/api/servers", `{"uuid":"`+uuid+`","start_on_completion":true}`); code != 202 {
		t.Fatalf("%d %s", code, body)
	}
	if gs := f.gs(); !gs.Spec.Install.StartOnInstall || gs.Spec.Install.Generation != 1 {
		t.Fatalf("install = %+v", gs.Spec.Install)
	}
	// The Panel does not know this server.
	if code, body := f.node("POST", "/api/servers", `{"uuid":"`+otherUUID+`"}`); code != 500 || !strings.Contains(body, "failed to create server") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestDeleteServer(t *testing.T) {
	f := newFixture(t)
	f.create()
	if code, _ := f.node("DELETE", "/api/servers/"+uuid, ""); code != 204 {
		t.Fatalf("code = %d", code)
	}
	if f.st.Exists(context.Background(), uuid) {
		t.Fatal("server still exists")
	}
	if code, _ := f.node("DELETE", "/api/servers/"+uuid, ""); code != 404 {
		t.Fatalf("second delete = %d", code)
	}
}

func TestSyncServer(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.fp.Get(uuid).Settings["meta"].(map[string]any)["name"] = "Renamed"
	if code, body := f.node("POST", "/api/servers/"+uuid+"/sync", ""); code != 204 {
		t.Fatalf("%d %s", code, body)
	}
	if f.gs().Annotations[v1alpha1.AnnotationPanelName] != "Renamed" {
		t.Fatal("sync did not apply the Panel configuration")
	}
	// The Panel forgot the server.
	delete(f.fp.Servers, uuid)
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/sync", ""); code != 500 {
		t.Fatalf("code = %d", code)
	}
}

func TestInstallAndReinstall(t *testing.T) {
	f := newFixture(t)
	f.create()
	if code, body := f.node("POST", "/api/servers/"+uuid+"/install", ""); code != 202 {
		t.Fatalf("%d %s", code, body)
	}
	if in := f.gs().Spec.Install; in.Generation != 2 || in.Reinstall {
		t.Fatalf("install = %+v", in)
	}
	if code, body := f.node("POST", "/api/servers/"+uuid+"/reinstall", ""); code != 202 {
		t.Fatalf("%d %s", code, body)
	}
	if in := f.gs().Spec.Install; in.Generation != 3 || !in.Reinstall {
		t.Fatalf("install = %+v", in)
	}

	// A reinstall right after a power action is refused, a plain install is not.
	err := f.st.PatchStatus(context.Background(), uuid, map[string]any{"power": map[string]any{"lastAction": map[string]any{"action": "start", "at": metav1.Now()}}})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := f.node("POST", "/api/servers/"+uuid+"/reinstall", ""); code != 409 || !strings.Contains(body, "power action") {
		t.Fatalf("%d %s", code, body)
	}
	if f.gs().Spec.Install.Generation != 3 {
		t.Fatal("a refused reinstall must not bump the generation")
	}
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/install", ""); code != 202 {
		t.Fatalf("install after power action = %d", code)
	}
	// An old power action no longer blocks.
	old := metav1.NewTime(time.Now().Add(-time.Minute))
	_ = f.st.PatchStatus(context.Background(), uuid, map[string]any{"power": map[string]any{"lastAction": map[string]any{"action": "start", "at": old}}})
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/reinstall", ""); code != 202 {
		t.Fatalf("reinstall after an old action = %d", code)
	}

	delete(f.fp.Servers, uuid)
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/install", ""); code != 500 {
		t.Fatalf("install without panel server = %d", code)
	}
}

func TestPower(t *testing.T) {
	f := newFixture(t)
	f.create()
	if code, b := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"start"}`); code != 202 {
		t.Fatalf("%d %s", code, b)
	}
	if p := f.gs().Spec.Power; p.Desired != v1alpha1.PowerRunning || p.Generation != 1 {
		t.Fatalf("power = %+v", p)
	}
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"kill"}`); code != 202 {
		t.Fatalf("kill = %d", code)
	}
	if p := f.gs().Spec.Power; p.Desired != v1alpha1.PowerStopped || !p.Kill {
		t.Fatalf("power = %+v", p)
	}
	if code, b := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"explode"}`); code != 422 || !strings.Contains(b, "not valid") {
		t.Fatalf("%d %s", code, b)
	}
	if code, b := f.node("POST", "/api/servers/"+uuid+"/power", `nope`); code != 400 || !strings.Contains(b, "invalid body") {
		t.Fatalf("%d %s", code, b)
	}
	delete(f.fp.Servers, uuid)
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"restart"}`); code != 500 {
		t.Fatalf("restart with a failing sync = %d", code)
	}
	// Stop does not depend on the Panel.
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"stop"}`); code != 202 {
		t.Fatalf("stop = %d", code)
	}
}

func TestPowerRefusesStartOfSuspendedServer(t *testing.T) {
	f := newFixture(t)
	f.fp.Get(uuid).Settings["suspended"] = true
	f.create()
	for _, action := range []string{"start", "restart"} {
		if code, b := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"`+action+`"}`); code != 400 || !strings.Contains(b, "suspended") {
			t.Errorf("%s: %d %s", action, code, b)
		}
	}
	if f.gs().Spec.Power.Generation != 0 {
		t.Fatal("a refused start must not change the spec")
	}
	// Stopping a suspended server is fine.
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/power", `{"action":"stop"}`); code != 202 {
		t.Fatalf("stop = %d", code)
	}
}

func TestDeauthorize(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	if code, _ := f.node("POST", "/api/deauthorize-user", `{"user":"u1","servers":["`+uuid+`","`+otherUUID+`"]}`); code != 204 {
		t.Fatalf("code = %d", code)
	}
	calls := f.calls()
	if len(calls) != 1 || calls[0].uri != "/api/deauthorize-user" || calls[0].auth != "Bearer "+agentTok {
		t.Fatalf("agent calls = %+v", calls)
	}
	var sent struct {
		User    string   `json:"user"`
		Servers []string `json:"servers"`
	}
	_ = json.Unmarshal([]byte(calls[0].body), &sent)
	if sent.User != "u1" || len(sent.Servers) != 1 || sent.Servers[0] != uuid {
		t.Fatalf("payload = %s", calls[0].body)
	}

	// No server list means all servers; garbage bodies are tolerated.
	if code, _ := f.node("POST", "/api/deauthorize-user", `{"user":"u2"}`); code != 204 {
		t.Fatalf("code = %d", code)
	}
	if code, _ := f.node("POST", "/api/deauthorize-user", `garbage`); code != 204 {
		t.Fatalf("code = %d", code)
	}
	if got := len(f.calls()); got != 3 {
		t.Fatalf("agent calls = %d, want 3", got)
	}
	// An unreachable agent is only logged.
	f.agent.Close()
	if code, _ := f.node("POST", "/api/deauthorize-user", `{"user":"u3"}`); code != 204 {
		t.Fatalf("code = %d", code)
	}
}

func TestProxy(t *testing.T) {
	f := newFixture(t)
	f.create()
	// No pod yet.
	if code, body := f.node("GET", "/api/servers/"+uuid+"/files/list-directory", ""); code != 503 || !strings.Contains(body, "unavailable") {
		t.Fatalf("%d %s", code, body)
	}
	f.addPod()
	code, body, hdr := f.do("GET", "/api/servers/"+uuid+"/files/list-directory?directory=%2F", "", nodeToken)
	if code != 200 || body != "agent says /api/servers/"+uuid+"/files/list-directory" {
		t.Fatalf("%d %s", code, body)
	}
	if hdr.Get("User-Agent") != "Pelican Wings/v1.2.3 (id:nodeid)" {
		t.Fatalf("the agent's User-Agent leaked: %q", hdr.Get("User-Agent"))
	}
	last := f.calls()[len(f.calls())-1]
	if last.uri != "/api/servers/"+uuid+"/files/list-directory?directory=%2F" || last.auth != "Bearer "+agentTok {
		t.Fatalf("agent call = %+v", last)
	}
	// Proxying needs the node token and an existing server.
	if code, _, _ := f.do("GET", "/api/servers/"+uuid+"/files/list-directory", "", ""); code != 401 {
		t.Fatalf("unauthenticated proxy = %d", code)
	}
	if code, _ := f.node("GET", "/api/servers/"+otherUUID+"/files/list-directory", ""); code != 404 {
		t.Fatalf("unknown server = %d", code)
	}
	// A dead agent is a bad gateway.
	f.agent.Close()
	if code, body := f.node("GET", "/api/servers/"+uuid+"/files/list-directory", ""); code != 502 || !strings.Contains(body, "agent request failed") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestAgentUnavailableMapping(t *testing.T) {
	f := newFixture(t)
	f.create()
	// A pod that is ready but has no agent secret maps to 404 (not found).
	f.addPod()
	if err := f.c.Delete(context.Background(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: names.AgentSecret(uuid), Namespace: ns}}); err != nil {
		t.Fatal(err)
	}
	if code, _ := f.node("GET", "/api/servers/"+uuid+"/files/list-directory", ""); code != 404 {
		t.Fatalf("missing secret = %d", code)
	}
	w := httptest.NewRecorder()
	f.h.agentUnavailable(w, errors.New("dial failed"))
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "dial failed") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestBackupProxyRecordsPendingBackups(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()

	// Create: the backup uuid is in the body, which the agent still receives.
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/backup", `{"uuid":"b-1","ignore":""}`); code != 200 {
		t.Fatalf("create code = %d", code)
	}
	last := f.calls()[len(f.calls())-1]
	if last.uri != "/api/servers/"+uuid+"/backup" || last.body != `{"uuid":"b-1","ignore":""}` {
		t.Fatalf("agent call = %+v", last)
	}
	pending := f.gs().Status.Backups.Pending
	if len(pending) != 1 || pending[0].UUID != "b-1" || pending[0].Agent != "agent-pod-1/" {
		t.Fatalf("pending = %+v", pending)
	}
	// The same backup again is not recorded twice.
	f.node("POST", "/api/servers/"+uuid+"/backup", `{"uuid":"b-1"}`)
	if got := len(f.gs().Status.Backups.Pending); got != 1 {
		t.Fatalf("pending = %d", got)
	}
	// Restore: the backup uuid is in the path.
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/backup/b-2/restore", `{}`); code != 200 {
		t.Fatalf("restore code = %d", code)
	}
	if got := len(f.gs().Status.Backups.Pending); got != 2 {
		t.Fatalf("pending = %+v", f.gs().Status.Backups.Pending)
	}
	// A body without a uuid records nothing.
	f.node("POST", "/api/servers/"+uuid+"/backup", `nope`)
	if got := len(f.gs().Status.Backups.Pending); got != 2 {
		t.Fatalf("pending = %d", got)
	}
}

// A backup the agent refuses runs nothing, so its record goes again; records
// of an earlier agent instance are dropped with the next write.
func TestBackupProxyDropsRefusedAndEndedBackups(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	ended := []map[string]any{{"uuid": "old", "startedAt": metav1.Now(), "agent": "agent-pod-0/"}}
	if err := f.st.PatchStatus(context.Background(), uuid, map[string]any{"backups": map[string]any{"pending": ended}}); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.backupStatus = http.StatusBadRequest
	f.mu.Unlock()
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/backup", `{"uuid":"b-1","ignore":"["}`); code != http.StatusBadRequest {
		t.Fatalf("code = %d", code)
	}
	if pending := f.gs().Status.Backups.Pending; len(pending) != 0 {
		t.Fatalf("pending = %+v", pending)
	}
	f.mu.Lock()
	f.backupStatus = 0
	f.mu.Unlock()
	if code, _ := f.node("POST", "/api/servers/"+uuid+"/backup", `{"uuid":"b-2"}`); code != 200 {
		t.Fatalf("code = %d", code)
	}
	if pending := f.gs().Status.Backups.Pending; len(pending) != 1 || pending[0].UUID != "b-2" {
		t.Fatalf("pending = %+v", pending)
	}
}

const restoreBackup = "5b1d2c3e-0000-4000-8000-000000000001"

// newRestoreFixture is a fixture with this server's agent, a second server
// (otherUUID) as a restore source and a remote API listener URL. restore
// posts a restore of restoreBackup and returns the body the agent got.
func newRestoreFixture(t *testing.T) (f *fixture, restore func(body string) string) {
	t.Helper()
	f = newFixture(t)
	f.h.Cfg.RemoteURL = "https://gw.example.svc:8081"
	f.create()
	f.addPod()
	source := &v1alpha1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: names.ForUUID(otherUUID), Namespace: ns}}
	if err := f.c.Create(context.Background(), source); err != nil {
		t.Fatal(err)
	}
	return f, func(body string) string {
		t.Helper()
		if code, _ := f.node("POST", "/api/servers/"+uuid+"/backup/"+restoreBackup+"/restore", body); code != 200 {
			t.Fatalf("%s: restore code = %d", body, code)
		}
		return f.calls()[len(f.calls())-1].body
	}
}

// A restore of another server's local backup gets a link to the backup on the
// source server's agent, through the gateway's remote API listener.
func TestRestoreLinksAnotherServersLocalBackup(t *testing.T) {
	_, restore := newRestoreFixture(t)
	got := decodeMap(t, restore(`{"adapter":"wings","truncate_directory":true,"source_server":"`+otherUUID+`"}`))
	if got["source_server"] != otherUUID || got["truncate_directory"] != true || got["adapter"] != "wings" {
		t.Fatalf("the Panel's fields must reach the agent: %v", got)
	}
	link, _ := got["download_url"].(string)
	prefix := "https://gw.example.svc:8081/download/backup?token="
	if !strings.HasPrefix(link, prefix) {
		t.Fatalf("download_url = %q", link)
	}
	claims, _, err := jwtx.Verify([]byte(strings.TrimPrefix(link, prefix)), []byte(nodeToken))
	if err != nil {
		t.Fatal(err)
	}
	if claims.ServerUUID != otherUUID || claims.Scope != "backup-download" || claims.UserUUID != "" ||
		claims.ExpirationTime == nil || time.Until(claims.ExpirationTime.Time) > sourceBackupTTL {
		t.Fatalf("claims = %+v", claims)
	}
}

// A link to this node's own backup download goes to the remote API listener
// with the Panel's token: the Panel's restore link when the backup is already
// being restored (adapter s3), and the user's download link of an in-place
// restore, which Wings uses only when the backup is not on disk.
func TestRestoreMovesOwnBackupLinks(t *testing.T) {
	_, restore := newRestoreFixture(t)
	restoreLink := signToken(t, nodeToken, map[string]any{"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
		"jti": "j", "server_uuid": otherUUID, "backup_uuid": restoreBackup, "unique_id": "u", "scope": "backup-download"})
	userLink := signToken(t, nodeToken, map[string]any{"iat": time.Now().Unix(), "exp": time.Now().Add(15 * time.Minute).Unix(),
		"jti": "j", "server_uuid": uuid, "backup_uuid": restoreBackup, "user_uuid": "u", "unique_id": "u", "scope": "backup-download"})
	for adapter, token := range map[string]string{"s3": restoreLink, "wings": userLink} {
		got := decodeMap(t, restore(`{"adapter":"`+adapter+`","truncate_directory":true,"download_url":"https://node.example:8443/download/backup?token=`+token+`"}`))
		if got["download_url"] != "https://gw.example.svc:8081/download/backup?token="+token || got["adapter"] != adapter {
			t.Fatalf("%s: %v", adapter, got)
		}
	}
}

// Any other restore reaches the agent as the Panel sent it: a body without a
// link, an S3 backup, another node's links (signed with another key, or not a
// backup download), a source server this gateway does not have and bodies
// that do not decode.
func TestRestoreLeavesOtherBodiesAlone(t *testing.T) {
	_, restore := newRestoreFixture(t)
	other := signToken(t, "another-node", map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "server_uuid": otherUUID, "scope": "backup-download"})
	fileTok := signToken(t, nodeToken, fileClaims("file-download", time.Now().Add(time.Hour)))
	for _, body := range []string{
		`{"adapter":"wings","download_url":"https://node-2.example:8080/download/backup?token=` + other + `","source_server":"` + otherUUID + `"}`,
		`{"adapter":"s3","download_url":"https://node.example:8443/download/file?token=` + fileTok + `"}`,
		`{"adapter":"s3","download_url":"https://node.example:8443/download/backup?token=` + fileTok + `"}`,
		`{"adapter":"wings","truncate_directory":false}`,
		`{"adapter":"wings","source_server":"` + uuid + `"}`,
		`{"adapter":"s3","download_url":"https://s3.example/b","source_server":"` + otherUUID + `"}`,
		`{"adapter":"wings","download_url":"https://node-2.example:8080/download/backup?token=x","source_server":"` + otherUUID + `"}`,
		`{"adapter":"wings","source_server":"7a2b3c4d-5e6f-4a7b-8c9d-0e1f2a3b4c5d"}`,
		`{"adapter":5,"source_server":"` + otherUUID + `"}`,
		`not json`,
	} {
		if got := restore(body); got != body {
			t.Fatalf("agent got %q, want %q", got, body)
		}
	}
}

// BackupDownload is the Panel-facing backup download: the token is verified
// with the node token and re-signed for the agent of its server.
func TestBackupDownloadForAgents(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	claims := map[string]any{"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "jti": "j",
		"server_uuid": uuid, "backup_uuid": "b", "unique_id": "u", "scope": "backup-download"}
	srv := httptest.NewServer(f.h.BackupDownload())
	t.Cleanup(srv.Close)
	res, err := http.Get(srv.URL + "/download/backup?token=" + signToken(t, nodeToken, claims))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("User-Agent") != "Pelican Wings/v1.2.3 (id:nodeid)" {
		t.Fatalf("code = %d, User-Agent = %q", res.StatusCode, res.Header.Get("User-Agent"))
	}
	last := f.calls()[len(f.calls())-1]
	tok := strings.TrimPrefix(last.uri, "/download/backup?token=")
	if _, _, err := jwtx.Verify([]byte(tok), []byte(agentTok)); err != nil {
		t.Fatalf("the agent must get the token re-signed with its own token: %v (%s)", err, last.uri)
	}
	res, err = http.Get(srv.URL + "/download/backup?token=" + signToken(t, agentTok, claims))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("a token not signed with the node token: code = %d", res.StatusCode)
	}
	// A server this node does not have (a backup kept after its server was
	// deleted) answers 404 at once instead of waiting for an agent.
	claims["server_uuid"] = otherUUID
	start := time.Now()
	res, err = http.Get(srv.URL + "/download/backup?token=" + signToken(t, nodeToken, claims))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound || time.Since(start) > time.Second {
		t.Fatalf("unknown server: code = %d after %s", res.StatusCode, time.Since(start))
	}
}

// A token the gateway minted is re-signed for the source agent as issued now,
// so a source agent that restarted since the link was made still takes it.
// The Panel's tokens, and the public route, keep the claims as they are.
func TestBackupDownloadRefreshesOwnTokens(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	old := time.Now().Add(-10 * time.Minute)
	claims := func(iss string) map[string]any {
		c := map[string]any{"iat": old.Unix(), "nbf": old.Unix(), "exp": time.Now().Add(time.Minute).Unix(), "jti": "j",
			"server_uuid": uuid, "backup_uuid": "b", "unique_id": "u", "scope": "backup-download"}
		if iss != "" {
			c["iss"] = iss
		}
		return c
	}
	agentClaims := func(h http.Handler, token string) *jwtx.Claims {
		t.Helper()
		srv := httptest.NewServer(h)
		defer srv.Close()
		res, err := http.Get(srv.URL + "/download/backup?token=" + token)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		got, _, err := jwtx.Verify([]byte(strings.TrimPrefix(f.calls()[len(f.calls())-1].uri, "/download/backup?token=")), []byte(agentTok))
		if err != nil || got.IssuedAt == nil {
			t.Fatalf("agent token: %v %+v", err, got)
		}
		return got
	}
	issuedAt := func(h http.Handler, token string) time.Time { return agentClaims(h, token).IssuedAt.Time }
	own := signToken(t, nodeToken, claims(gatewayIssuer))
	if got := agentClaims(f.h.BackupDownload(), own); time.Since(got.IssuedAt.Time) > time.Minute {
		t.Fatalf("a gateway token must be re-issued now, iat = %s", got.IssuedAt.Time)
	} else if got.NotBefore == nil || got.IssuedAt.Sub(got.NotBefore.Time) != jwtx.NotBeforeSkew {
		// Wings checks nbf against the agent's clock, which can be behind.
		t.Fatalf("nbf must be %s before iat: %+v", jwtx.NotBeforeSkew, got.Payload)
	}
	if at := issuedAt(f.h.BackupDownload(), signToken(t, nodeToken, claims("https://panel.example"))); at.Unix() != old.Unix() {
		t.Fatalf("a Panel token must keep its iat, got %s", at)
	}
	if at := issuedAt(f.h.Routes(), own); at.Unix() != old.Unix() {
		t.Fatalf("the public route must not refresh tokens, got %s", at)
	}
	minted, _, err := jwtx.Verify([]byte(f.h.sourceBackupToken(otherUUID, "b")), []byte(nodeToken))
	if err != nil || minted.Issuer != gatewayIssuer || minted.NotBefore == nil || minted.IssuedAt.Sub(minted.NotBefore.Time) != jwtx.NotBeforeSkew {
		t.Fatalf("minted token: %v %+v", err, minted)
	}
}

func TestDeleteKeptBackup(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	const backup = "5b1d2c3e-0000-4000-8000-000000000001"
	if code, body := f.node("DELETE", "/api/backups/"+uuid+"/"+backup, ""); code != 200 || body != "agent says /api/backups/"+uuid+"/"+backup {
		t.Fatalf("a server this node has: %d %s", code, body)
	}
	before := len(f.calls())
	code, body := f.node("DELETE", "/api/backups/"+otherUUID+"/"+backup, "")
	if code != http.StatusNotFound || !strings.Contains(body, "not found on this node") || len(f.calls()) != before {
		t.Fatalf("a deleted server: %d %s", code, body)
	}
	if code, _, _ := f.do("DELETE", "/api/backups/"+uuid+"/"+backup, "", ""); code != http.StatusUnauthorized {
		t.Fatalf("without the node token: %d", code)
	}
	// Identifiers that are not canonical UUIDs are refused, as Wings does.
	before = len(f.calls())
	for _, path := range []string{"not-a-uuid/" + backup, uuid + "/not-a-uuid", strings.ToUpper(uuid) + "/" + backup} {
		if code, body := f.node("DELETE", "/api/backups/"+path, ""); code != http.StatusBadRequest || !strings.Contains(body, "valid UUID") {
			t.Fatalf("%s: %d %s", path, code, body)
		}
	}
	if len(f.calls()) != before {
		t.Fatal("an invalid identifier must not reach the agent")
	}
}

func signToken(t *testing.T, key string, claims map[string]any) string {
	t.Helper()
	tok, err := jwt.Sign(claims, jwt.NewHS256([]byte(key)))
	if err != nil {
		t.Fatal(err)
	}
	return string(tok)
}

func fileClaims(scope string, exp time.Time) map[string]any {
	return map[string]any{
		"iat": time.Now().Unix(), "exp": exp.Unix(), "jti": "j", "server_uuid": uuid,
		"user_uuid": "u", "scope": scope, "unique_id": "one", "file_path": "/x.txt",
	}
}

func transferClaims(subject, scope string, exp time.Time) map[string]any {
	return map[string]any{"iat": time.Now().Unix(), "exp": exp.Unix(), "jti": "j", "sub": subject, "scope": scope}
}

func TestIncomingTransfer(t *testing.T) {
	f := newFixture(t)
	f.addPod()
	tok := signToken(t, nodeToken, transferClaims(uuid, "transfer", time.Now().Add(time.Minute)))

	code, body, _ := f.do("POST", "/api/transfers", "the archive", tok)
	if code != 200 || body != "agent says /api/transfers" {
		t.Fatalf("%d %s", code, body)
	}
	gs := f.gs()
	if _, ok := gs.Annotations[v1alpha1.AnnotationTransferIn]; !ok || gs.Spec.Install.Generation != 0 {
		t.Fatalf("the server must be created for the transfer, without an install: %v %+v", gs.Annotations, gs.Spec.Install)
	}
	last := f.calls()[len(f.calls())-1]
	if last.method != "POST" || last.uri != "/api/transfers" || last.body != "the archive" {
		t.Fatalf("agent call = %+v", last)
	}
	agentToken, ok := strings.CutPrefix(last.auth, "Bearer ")
	if !ok || agentToken == tok {
		t.Fatalf("the agent must get a re-signed token: %q", last.auth)
	}
	claims, _, err := jwtx.Verify([]byte(agentToken), []byte(agentTok))
	if err != nil || claims.Subject != uuid || claims.Scope != "transfer" {
		t.Fatalf("the agent token must verify with the agent key: %+v %v", claims, err)
	}

	// The source retries a push with the same server.
	if code, _, _ := f.do("POST", "/api/transfers", "again", tok); code != 200 {
		t.Fatalf("retry = %d", code)
	}
}

func TestIncomingTransferRejections(t *testing.T) {
	f := newFixture(t)
	old := TransferAgentWait
	TransferAgentWait = 50 * time.Millisecond
	t.Cleanup(func() { TransferAgentWait = old })
	exp := time.Now().Add(time.Minute)

	tests := []struct {
		name  string
		token string
		code  int
	}{
		{"no token", "", 401},
		{"garbage", "garbage", 403},
		{"other key", signToken(t, "other", transferClaims(uuid, "transfer", exp)), 403},
		{"expired", signToken(t, nodeToken, transferClaims(uuid, "transfer", time.Now().Add(-time.Minute))), 403},
		{"wrong scope", signToken(t, nodeToken, transferClaims(uuid, "websocket", exp)), 403},
		{"no subject", signToken(t, nodeToken, transferClaims("", "transfer", exp)), 403},
		{"unknown to the panel", signToken(t, nodeToken, transferClaims(otherUUID, "transfer", exp)), 404},
		{"not a uuid", signToken(t, nodeToken, transferClaims("zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz", "transfer", exp)), 403},
		{"no agent", signToken(t, nodeToken, transferClaims(uuid, "transfer", exp)), 503},
	}
	for _, tt := range tests {
		if code, body, _ := f.do("POST", "/api/transfers", "x", tt.token); code != tt.code {
			t.Errorf("%s: %d %s, want %d", tt.name, code, body, tt.code)
		}
	}
	if f.st.Exists(context.Background(), otherUUID) {
		t.Fatal("a server the Panel does not know must not be created")
	}

	// A server that already runs here is never overwritten.
	g := newFixture(t)
	g.create()
	g.addPod()
	code, body, _ := g.do("POST", "/api/transfers", "x", signToken(t, nodeToken, transferClaims(uuid, "transfer", exp)))
	if code != 409 {
		t.Fatalf("existing server: %d %s", code, body)
	}
	if len(g.calls()) != 0 {
		t.Fatalf("the agent must not be called: %+v", g.calls())
	}
}

func TestIncomingTransferWithoutAgentRemovesOnlyItsOwnServer(t *testing.T) {
	// The wait for the agent outlasts a cluster step's deadline, as the real
	// 3 minutes outlast the 60 seconds: the removal must not run out of time.
	oldWait, oldCall := TransferAgentWait, TransferCallTimeout
	TransferAgentWait, TransferCallTimeout = 400*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { TransferAgentWait, TransferCallTimeout = oldWait, oldCall })
	tok := signToken(t, nodeToken, transferClaims(uuid, "transfer", time.Now().Add(time.Minute)))
	ctx := context.Background()

	f := newFixture(t)
	if code, _, _ := f.do("POST", "/api/transfers", "x", tok); code != 503 {
		t.Fatalf("code = %d", code)
	}
	if f.st.Exists(ctx, uuid) {
		t.Fatal("a push that never reached an agent must remove the server it created")
	}

	// A server left by an earlier attempt is not this push's to remove.
	g := newFixture(t)
	if _, err := g.h.Sync.AdoptForTransfer(ctx, uuid); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := g.do("POST", "/api/transfers", "x", tok); code != 503 {
		t.Fatalf("code = %d", code)
	}
	if !g.st.Exists(ctx, uuid) {
		t.Fatal("an earlier attempt's server must be kept for the next retry")
	}
}

func TestSignedProxyResignsForTheAgent(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	tok := signToken(t, nodeToken, fileClaims("file-download", time.Now().Add(time.Minute)))

	code, body, _ := f.do("GET", "/download/file?token="+tok, "", "")
	if code != 200 || body != "agent says /download/file" {
		t.Fatalf("%d %s", code, body)
	}
	last := f.calls()[len(f.calls())-1]
	_, agentToken, ok := strings.Cut(last.uri, "token=")
	if !ok {
		t.Fatalf("agent uri = %q", last.uri)
	}
	claims, _, err := jwtx.Verify([]byte(agentToken), []byte(agentTok))
	if err != nil || claims.ServerUUID != uuid || claims.Scope != "file-download" {
		t.Fatalf("the agent token must verify with the agent key: %+v %v", claims, err)
	}
	if agentToken == tok {
		t.Fatal("the Panel's token must not be forwarded")
	}

	// Each scope accepts only its own route.
	up := signToken(t, nodeToken, fileClaims("file-upload", time.Now().Add(time.Minute)))
	if code, _, _ := f.do("POST", "/upload/file?token="+up, "x", ""); code != 200 {
		t.Fatalf("upload = %d", code)
	}
	if code, _, _ := f.do("GET", "/download/backup?token="+up, "", ""); code != 404 {
		t.Fatalf("a file-upload token must not download a backup: %d", code)
	}
}

func TestSignedProxyRejections(t *testing.T) {
	f := newFixture(t)
	f.create()
	exp := time.Now().Add(time.Minute)

	noServer := fileClaims("file-download", exp)
	noServer["server_uuid"] = ""
	tests := []struct {
		name  string
		token string
		code  int
	}{
		{"garbage", "garbage", 403},
		{"other key", signToken(t, "other", fileClaims("file-download", exp)), 403},
		{"expired", signToken(t, nodeToken, fileClaims("file-download", time.Now().Add(-time.Minute))), 403},
		{"wrong scope", signToken(t, nodeToken, fileClaims("websocket", exp)), 404},
		{"no server", signToken(t, nodeToken, noServer), 404},
		{"no pod", signToken(t, nodeToken, fileClaims("file-download", exp)), 503},
	}
	for _, tt := range tests {
		code, body, _ := f.do("GET", "/download/file?token="+tt.token, "", "")
		if code != tt.code {
			t.Errorf("%s: %d, want %d", tt.name, code, tt.code)
		}
		// The library's errors already start with "jwt: "; it must not be doubled.
		if strings.Contains(body, "jwt: jwt:") {
			t.Errorf("%s: body %q has a doubled jwt prefix", tt.name, body)
		}
		if tt.name == "expired" && !strings.Contains(body, "jwt: token expired") {
			t.Errorf("%s: body %q, want the expiry error", tt.name, body)
		}
	}
	if code, _, _ := f.do("GET", "/download/file", "", ""); code != 403 {
		t.Errorf("no token: %d", code)
	}
}

func TestWebsocket(t *testing.T) {
	f := newFixture(t)
	if code, body, _ := f.do("GET", "/api/servers/"+uuid+"/ws", "", ""); code != 500 || !strings.Contains(body, "not configured") {
		t.Fatalf("%d %s", code, body)
	}
	f.h.WS = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "ws for "+r.PathValue("server"))
	})
	srv := httptest.NewServer(f.h.Routes())
	defer srv.Close()
	res, err := http.Get(srv.URL + "/api/servers/" + uuid + "/ws")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if string(b) != "ws for "+uuid {
		t.Fatalf("body = %q", b)
	}
}

// Requests that authenticate leave the server's unauthenticated deadline
// behind, so uploads, downloads, transfers and long Panel calls are not cut
// off; the others keep it.
func TestAuthenticatedRequestsClearDeadlines(t *testing.T) {
	f := newFixture(t)
	f.create()
	fileTok := signToken(t, nodeToken, fileClaims("file-download", time.Now().Add(time.Hour)))
	otherTok := signToken(t, "other", fileClaims("file-download", time.Now().Add(time.Hour)))
	// A server the Panel does not know: refused after the token checked out.
	transferTok := signToken(t, nodeToken, transferClaims(otherUUID, "transfer", time.Now().Add(time.Minute)))
	for _, tc := range []struct {
		name, method, path, auth string
		cleared                  bool
	}{
		{"node token", "GET", "/api/system", "Bearer " + nodeToken, true},
		{"wrong node token", "GET", "/api/system", "Bearer nope", false},
		{"no node token", "GET", "/api/system", "", false},
		{"signed download", "GET", "/download/file?token=" + fileTok, "", true},
		{"download signed by another key", "GET", "/download/file?token=" + otherTok, "", false},
		{"transfer token", "POST", "/api/transfers", "Bearer " + transferTok, true},
		{"transfer without token", "POST", "/api/transfers", "", false},
		{"unknown path", "POST", "/nope", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("{}"))
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httpservertest.NewRecorder()
			f.h.Routes().ServeHTTP(rec, req)
			if rec.Cleared() != tc.cleared {
				t.Fatalf("cleared = %v (status %d)", rec.Cleared(), rec.Code)
			}
		})
	}
}

// The Panel's pages call the node from the browser, which reads an answer, an
// error too, only with exactly one matching Access-Control-Allow-Origin.
func TestCORS(t *testing.T) {
	f := newFixture(t)
	f.create()
	f.addPod()
	f.h.Cfg.AllowedOrigins = []string{"https://other.example.com"}
	request := func(method, path, origin, token string) (int, http.Header) {
		t.Helper()
		req, err := http.NewRequest(method, f.srv.URL+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Origin", origin)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode, res.Header
	}
	panelURL := f.h.Cfg.PanelURL
	for _, tc := range []struct {
		name, method, path, origin, token string
		status                            int
		allow                             string
	}{
		{"reachability check", http.MethodGet, "/api/system", panelURL, "", http.StatusUnauthorized, panelURL},
		{"upload preflight", http.MethodOptions, "/upload/file", panelURL, "", http.StatusNoContent, panelURL},
		{"answer of the agent", http.MethodGet, "/api/servers/" + uuid + "/files/list-directory", panelURL, nodeToken, http.StatusOK, panelURL},
		{"allowed origin", http.MethodGet, "/api/system", "https://other.example.com", "", http.StatusUnauthorized, "https://other.example.com"},
		{"foreign origin", http.MethodGet, "/api/system", "https://evil.example.com", "", http.StatusUnauthorized, panelURL},
	} {
		status, header := request(tc.method, tc.path, tc.origin, tc.token)
		if got := header.Values("Access-Control-Allow-Origin"); status != tc.status || len(got) != 1 || got[0] != tc.allow {
			t.Errorf("%s: HTTP %d, allowed origins %q, want %d and %q", tc.name, status, got, tc.status, tc.allow)
		}
	}
	if len(f.calls()) != 1 {
		t.Fatalf("calls to the agent: %v", f.calls())
	}
	f.h.Cfg.AllowedOrigins = []string{"*"}
	if _, header := request(http.MethodGet, "/api/system", "https://any.example.com", ""); header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("any origin: %v", header)
	}
}
