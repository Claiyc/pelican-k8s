// Package agents resolves the agent behind a server, proxies HTTP requests to
// it with the agent token and keeps the short-lived state cache (ARCHITECTURE.md 5.3, 5.8).
package agents

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Claiyc/pelican-k8s/internal/gateway/store"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
	"github.com/Claiyc/pelican-k8s/internal/pki"
)

// Target is a resolved agent.
type Target struct {
	UUID    string
	PodIP   string
	TokenID string
	Token   string
	// PodUID identifies the agent pod, so a caller can tell a replacement.
	PodUID string
	// Namespace is the agent pod's namespace.
	Namespace string
	// TLS selects HTTPS and WSS to a name the agent's certificate carries
	// (pki.AgentHost); the resolver's transport dials the pod address.
	TLS bool
}

// host returns the agent's host and port.
func (t Target) host() string {
	if t.TLS {
		return net.JoinHostPort(pki.AgentHost(t.PodIP, t.UUID, t.Namespace), strconv.Itoa(render.AgentPort))
	}
	return net.JoinHostPort(t.PodIP, strconv.Itoa(render.AgentPort))
}

// HTTPBase returns the agent's HTTP base URL.
func (t Target) HTTPBase() string {
	return t.base("http", "https")
}

// WSBase returns the agent's websocket base URL.
func (t Target) WSBase() string {
	return t.base("ws", "wss")
}

func (t Target) base(plain, secure string) string {
	if t.TLS {
		return (&url.URL{Scheme: secure, Host: t.host()}).String()
	}
	return (&url.URL{Scheme: plain, Host: t.host()}).String()
}

// SFTPAddr returns the agent's SFTP address.
func (t Target) SFTPAddr() string { return net.JoinHostPort(t.PodIP, strconv.Itoa(render.SFTPPort)) }

// ErrUnavailable means the pod or agent container is not running.
var ErrUnavailable = errors.New("server pod unavailable")

// Resolver resolves servers to agents.
type Resolver struct {
	Store *store.Store
	// Transport is shared by all proxied requests.
	Transport *http.Transport

	// HTTPWait is how long Wait holds a request for an agent that is being
	// replaced (ARCHITECTURE.md 5.9); Poll is how often it looks.
	HTTPWait time.Duration
	Poll     time.Duration

	// tls, when set, returns the client configuration toward agents: their
	// certificates are verified against the internal CA and the gateway
	// presents its own (ARCHITECTURE.md 12.5). It is called per connection
	// so a renewed CA bundle is picked up.
	tls func() *tls.Config

	cacheMu sync.Mutex
	cache   map[string]cachedState
	ttl     time.Duration
}

type cachedState struct {
	body []byte
	at   time.Time
}

// NewResolver returns a resolver with a proxy transport tuned for long requests.
func NewResolver(s *store.Store, ttl time.Duration) *Resolver {
	return &Resolver{
		Store: s,
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			MaxIdleConnsPerHost:   16,
			IdleConnTimeout:       90 * time.Second,
			ResponseHeaderTimeout: 20 * time.Minute, // compress/decompress can take up to 15 min
			DisableCompression:    true,
		},
		HTTPWait: 10 * time.Second,
		Poll:     500 * time.Millisecond,
		cache:    map[string]cachedState{},
		ttl:      ttl,
	}
}

// EnableTLS makes every call to an agent HTTPS with the client
// configuration that config returns for each connection. Call it before the
// resolver is used.
func (r *Resolver) EnableTLS(config func() *tls.Config) {
	r.tls = config
	r.Transport.DialContext = pki.AgentDialer(r.Transport.DialContext)
	r.Transport.DialTLSContext = pki.TLSDialer(r.Transport.DialContext, config)
}

// TLSConfig returns the per-connection client configuration toward agents,
// nil without TLS.
func (r *Resolver) TLSConfig() func() *tls.Config { return r.tls }

// Resolve returns the agent target of a server, or ErrUnavailable.
func (r *Resolver) Resolve(ctx context.Context, uuid string) (*Target, error) {
	pod, err := r.Store.AgentPod(ctx, uuid)
	if err != nil {
		return nil, err
	}
	ready, ip := store.PodAgentReady(pod)
	if !ready {
		return nil, ErrUnavailable
	}
	id, token, err := r.Store.AgentToken(ctx, uuid)
	if err != nil {
		return nil, err
	}
	return &Target{UUID: uuid, PodIP: ip, TokenID: id, Token: token, PodUID: string(pod.UID), Namespace: pod.Namespace, TLS: r.tls != nil}, nil
}

// Wait is Resolve for HTTP calls: while the agent pod is not ready (being
// replaced, starting) it retries for up to HTTPWait before returning
// ErrUnavailable.
func (r *Resolver) Wait(ctx context.Context, uuid string) (*Target, error) {
	return r.WaitFor(ctx, uuid, r.HTTPWait)
}

// WaitFor is Wait with its own limit, for an agent that is still being
// created rather than replaced.
func (r *Resolver) WaitFor(ctx context.Context, uuid string, limit time.Duration) (*Target, error) {
	t, err := r.Resolve(ctx, uuid)
	if !errors.Is(err, ErrUnavailable) || limit <= 0 {
		return t, err
	}
	poll := r.Poll
	if poll <= 0 {
		poll = 500 * time.Millisecond
	}
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	tick := time.NewTicker(poll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ErrUnavailable
		case <-deadline.C:
			return nil, ErrUnavailable
		case <-tick.C:
			t, err = r.Resolve(ctx, uuid)
			if !errors.Is(err, ErrUnavailable) {
				return t, err
			}
		}
	}
}

// Proxy forwards the request to the agent with the agent token. The path and
// query are passed unchanged unless rewrite is given.
func (r *Resolver) Proxy(w http.ResponseWriter, req *http.Request, t *Target, rewrite func(*http.Request)) {
	target, _ := url.Parse(t.HTTPBase())
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Host = target.Host
			pr.Out.Header.Set("Authorization", "Bearer "+t.Token)
			pr.Out.Header.Del("X-Forwarded-For")
			if rewrite != nil {
				rewrite(pr.Out)
			}
		},
		Transport:     r.Transport,
		FlushInterval: 100 * time.Millisecond,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = fmt.Fprintf(w, `{"error":"agent request failed: %s"}`, jsonEscape(err.Error()))
		},
		ModifyResponse: func(res *http.Response) error {
			// The agent's User-Agent header carries its own token id; the Panel
			// validates ours. The caller sets the node header after we return.
			res.Header.Del("User-Agent")
			// The same goes for the agent's CORS headers: it does not know the
			// Panel's URL, and a browser refuses an answer with both.
			for name := range res.Header {
				if strings.HasPrefix(name, "Access-Control-") {
					res.Header.Del(name)
				}
			}
			return nil
		},
	}
	p.ServeHTTP(w, req)
}

func jsonEscape(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// Do performs a request against the agent and returns the status and body.
func (r *Resolver) Do(ctx context.Context, t *Target, method, path string, body io.Reader, contentType string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, t.HTTPBase()+path, body)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+t.Token)
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	client := &http.Client{Transport: r.Transport, Timeout: 30 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	return res.StatusCode, b, err
}

// State returns the agent's GET /api/servers/:s body (Wings APIResponse) with
// a short cache. force bypasses the cache.
func (r *Resolver) State(ctx context.Context, t *Target, force bool) ([]byte, error) {
	r.cacheMu.Lock()
	c, ok := r.cache[t.UUID]
	r.cacheMu.Unlock()
	if ok && !force && time.Since(c.at) < r.ttl {
		return c.body, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 900*time.Millisecond) // the Panel waits 1 s
	defer cancel()
	status, body, err := r.Do(ctx, t, http.MethodGet, "/api/servers/"+t.UUID, nil, "")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("agent returned HTTP %d", status)
	}
	r.cacheMu.Lock()
	r.cache[t.UUID] = cachedState{body: body, at: time.Now()}
	r.cacheMu.Unlock()
	return body, nil
}

// Invalidate drops the cached state of a server.
func (r *Resolver) Invalidate(uuid string) {
	r.cacheMu.Lock()
	delete(r.cache, uuid)
	r.cacheMu.Unlock()
}
