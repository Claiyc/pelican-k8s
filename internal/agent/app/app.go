// Package app boots Wings as a library for one server: configuration, remote
// client, activity database, the server manager with the shim environment and
// Job installer, cron, SFTP and the HTTP router. See ARCHITECTURE.md 6.3.
package app

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/pelican/wings/boot"
	"github.com/pelican/wings/config"
	"github.com/pelican/wings/environment"
	"github.com/pelican/wings/remote"
	"github.com/pelican/wings/router"
	"github.com/pelican/wings/server"
	"github.com/pelican/wings/sftp"

	"github.com/Claiyc/pelican-k8s/internal/agent/gatewayclient"
	"github.com/Claiyc/pelican-k8s/internal/agent/installer"
	"github.com/Claiyc/pelican-k8s/internal/agent/routes"
	"github.com/Claiyc/pelican-k8s/internal/agent/shimenv"
	"github.com/Claiyc/pelican-k8s/internal/httpserver"
	"github.com/Claiyc/pelican-k8s/internal/pki"
	"github.com/Claiyc/pelican-k8s/internal/shim/protocol"
	"github.com/Claiyc/pelican-k8s/internal/version"
)

// Options configure the agent.
type Options struct {
	ConfigPath string
	// ShimListen is the TCP address the agent listens on for the shim.
	ShimListen string
	// ShimToken is the secret the shim proves on every connection.
	ShimToken string
	// TLSDir, when set, holds the agent's certificate, key and the CA bundle
	// (pki.CertFile, pki.KeyFile, pki.CAFile). The HTTP API and the shim
	// listener then serve TLS, the HTTP API requires a client certificate
	// from the CA, and calls to the gateway verify it against the CA
	// (ARCHITECTURE.md 12.5).
	TLSDir string
	Logger *slog.Logger
	// Ready, when non-nil, is closed once the HTTP server is listening.
	Ready chan struct{}
}

// Run boots the agent and blocks until ctx is cancelled or a fatal error occurs.
func Run(ctx context.Context, o Options) error {
	configPath, shimListen, logger := o.ConfigPath, o.ShimListen, o.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if err := config.FromFile(configPath); err != nil {
		return fmt.Errorf("load config %s: %w", configPath, err)
	}
	// The agent runs as the pod's pinned UID; Wings' chown logic must use it.
	config.Update(func(c *config.Configuration) {
		c.System.User.Uid = os.Getuid()
		c.System.User.Gid = os.Getgid()
		c.System.User.Rootless.Enabled = true
		c.System.User.Rootless.ContainerUID = os.Getuid()
		c.System.User.Rootless.ContainerGID = os.Getgid()
		allowGatewayRestores(c)
	})
	cfg := config.Get()
	if cfg.Token.ID == "" || cfg.Token.Token == "" {
		return errors.New("WINGS_TOKEN_ID and WINGS_TOKEN must be set")
	}
	if err := config.ConfigureTimezone(); err != nil {
		return err
	}
	if err := config.ConfigureDirectories(); err != nil {
		return fmt.Errorf("configure directories: %w", err)
	}
	for _, d := range []string{cfg.System.ArchiveDirectory, cfg.System.BackupDirectory, filepath.Join(cfg.System.LogDirectory, "install")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	logger.Info("pelican-k8s agent starting", "version", version.Version, "remote", cfg.PanelLocation, "root", cfg.System.RootDirectory)

	certs, gatewayTransport, err := loadTLS(o.TLSDir)
	if err != nil {
		return err
	}
	client := remote.New(cfg.PanelLocation,
		remote.WithCredentials(cfg.Token.ID, cfg.Token.Token),
		remote.WithCustomHeaders(cfg.RemoteQuery.CustomHeaders),
		remote.WithHttpClient(&http.Client{Timeout: time.Second * time.Duration(cfg.RemoteQuery.Timeout), Transport: gatewayTransport}),
	)
	if err := boot.InitializeDatabase(); err != nil {
		return fmt.Errorf("initialize activity database: %w", err)
	}

	if o.ShimToken == "" {
		return errors.New("the shim token is not set")
	}
	if shimListen == "" {
		shimListen = ":8082"
	}
	shimListener, err := protocol.Listen(shimListen, []byte(o.ShimToken), certs.shimConfig(), logger.With("component", "shim-listener"))
	if err != nil {
		return err
	}
	defer func() { _ = shimListener.Close() }()
	registry := shimenv.NewRegistry(shimListener, nil, logger)
	gw := gatewayclient.New(cfg.PanelLocation, cfg.Token.ID, cfg.Token.Token, gatewayTransport)
	inst := &installer.Installer{Gateway: gw, Root: cfg.System.RootDirectory, LogDir: cfg.System.LogDirectory, Logger: logger}

	// Retry the initial server fetch: the gateway may not have the CR yet.
	var manager *server.Manager
	for attempt := 1; ; attempt++ {
		var err error
		manager, err = server.NewManager(ctx, inst.Client(client), managerOptions(registry, inst, certs)...)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		logger.Warn("failed to load server configuration from gateway, retrying", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(time.Duration(attempt)*2*time.Second, 30*time.Second)):
		}
	}
	if manager.Len() == 0 {
		return errors.New("gateway returned no server for this agent token")
	}
	for _, s := range manager.All() {
		if _, err := s.EnsureDataDirectoryExists(); err != nil {
			return err
		}
		// Never auto-start here: the operator drives spec.power. The shim
		// environment re-attaches on its own if the game already runs.
		if s.Environment.State() == environment.ProcessOfflineState {
			s.Log().Info("server loaded, waiting for the operator")
		}
	}

	sched, err := boot.Scheduler(ctx, manager)
	if err != nil {
		return fmt.Errorf("cron: %w", err)
	}
	sched.Start()
	defer func() { _ = sched.Shutdown() }()

	go func() {
		if err := sftp.New(manager).Run(); err != nil {
			logger.Error("sftp server failed", "error", err)
			cancel()
		}
	}()

	engine := router.Configure(manager, client)
	srv := newServer(cfg.Api.Host+":"+strconv.Itoa(cfg.Api.Port), routes.Handler(engine, manager, registry, inst.ReportPending), certs.serverConfig())
	go func() {
		<-ctx.Done()
		sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer scancel()
		_ = srv.Shutdown(sctx)
		for _, s := range manager.All() {
			s.CtxCancel()
		}
	}()
	ln, err := listen(srv)
	if err != nil {
		return err
	}
	logger.Info("agent listening", "addr", ln.Addr().String(), "sftp", cfg.System.Sftp.Port, "tls", srv.TLSConfig != nil)
	if o.Ready != nil {
		close(o.Ready)
	}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// agentCerts is the agent's certificate directory; nil without TLS.
type agentCerts struct{ dir *pki.Dir }

// loadTLS loads the certificate directory, when one is set, and returns the
// transport for calls to the gateway that trusts the internal CA.
func loadTLS(dir string) (*agentCerts, http.RoundTripper, error) {
	if dir == "" {
		return nil, nil, nil
	}
	d, err := pki.LoadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("tls: %w", err)
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialTLSContext = pki.TLSDialer(t.DialContext, d.ClientConfig)
	return &agentCerts{dir: d}, t, nil
}

// allowGatewayRestores adds the gateway's host to Wings' restore allowlist.
// A restore of a local backup that is not on this agent downloads it from the
// gateway's remote API listener (ARCHITECTURE.md 8.7), at a cluster-internal
// address. Wings allows private addresses for links to local backups, but not
// for the s3 adapter, which the Panel uses when that backup is already being
// restored elsewhere.
func allowGatewayRestores(c *config.Configuration) {
	u, err := url.Parse(c.PanelLocation)
	if err != nil || u.Hostname() == "" || slices.Contains(c.System.Backups.RestoreHostAllowlist, u.Hostname()) {
		return
	}
	c.System.Backups.RestoreHostAllowlist = append(c.System.Backups.RestoreHostAllowlist, u.Hostname())
}

// managerOptions are the Wings hooks the agent sets on its server manager.
func managerOptions(registry *shimenv.Registry, inst *installer.Installer, certs *agentCerts) []server.ManagerOption {
	opts := []server.ManagerOption{
		server.WithEnvironmentFactory(registry.Factory), server.WithInstaller(inst),
		// The gateway creates the server before a Panel transfer pushes its files.
		server.WithTransfersIntoExistingServers(),
	}
	if certs != nil {
		opts = append(opts, server.WithRestoreTLSConfig(certs.restoreTLSConfig))
	}
	return opts
}

// restoreTLSConfig is the TLS configuration of a backup restore download
// (server.WithRestoreTLSConfig): the system roots and the internal CA bundle
// as it is on disk now. A restore of another server's local backup downloads
// it from the gateway's remote API listener (ARCHITECTURE.md 8.7), whose
// certificate the internal CA signs; the bundle follows a CA rotation.
func (c *agentCerts) restoreTLSConfig() *tls.Config {
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.dir.Roots.WithSystemRoots()}
}

// shimConfig is the shim listener's TLS configuration: the agent's
// certificate, no client certificate (the shim proves the shim token).
func (c *agentCerts) shimConfig() *tls.Config {
	if c == nil {
		return nil
	}
	return c.dir.ServerConfig(false)
}

// serverConfig is the TLS configuration of the HTTP API, which asks for a
// client certificate; nil without TLS.
func (c *agentCerts) serverConfig() *tls.Config {
	if c == nil {
		return nil
	}
	return c.dir.ServerConfig(true)
}

// newServer returns the agent's HTTP server. With tlsConfig it serves TLS and
// requires a client certificate: kubelet probes and the preStop hook cannot
// present one; everything else comes from the gateway or the operator. The
// unauthenticated deadline applies before that check, so a refused request
// cannot hold the connection either; Wings' middleware and the agent's own
// routes clear it once a request authenticates.
func newServer(addr string, handler http.Handler, tlsConfig *tls.Config) *http.Server {
	if tlsConfig != nil {
		handler = routes.RequireClientCert(handler)
	}
	srv := httpserver.New(addr, handler)
	srv.TLSConfig = tlsConfig
	return srv
}

// listen opens the HTTP listener, with TLS when the server has a configuration.
func listen(srv *http.Server) (net.Listener, error) {
	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil || srv.TLSConfig == nil {
		return ln, err
	}
	return tls.NewListener(ln, srv.TLSConfig), nil
}
