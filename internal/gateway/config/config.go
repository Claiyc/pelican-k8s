// Package config holds the gateway configuration.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the gateway configuration, populated from flags and environment.
type Config struct {
	// PanelURL is the Panel base URL (e.g. https://panel.example.com).
	PanelURL string
	// NodeTokenID and NodeToken are the Panel node's daemon credentials.
	NodeTokenID string
	NodeToken   string
	// ListenPanel serves the Wings API towards the Panel and browsers.
	ListenPanel string
	// ListenRemote serves the remote API towards agents.
	ListenRemote string
	// ListenSFTP serves SFTP towards users.
	ListenSFTP string
	// RemoteURL is how agents reach ListenRemote (their Wings `remote`).
	RemoteURL string
	// ServersNamespace holds GameServers.
	ServersNamespace string
	// SystemNamespace holds the gateway itself (host key Secret).
	SystemNamespace string
	// DefaultClass is written into new GameServers.
	DefaultClass string
	// AdvertisedVersion is the Wings version shown to the Panel.
	AdvertisedVersion string
	// AllowedOrigins are extra websocket origins besides PanelURL.
	AllowedOrigins []string
	// ExternalIPs override the addresses returned by /api/system/ips.
	ExternalIPs []string
	// MetalLBPools makes /api/system/ips offer the addresses of MetalLB's
	// IPAddressPools, so Panel allocations land on IPs MetalLB can announce.
	MetalLBPools bool
	// MetalLBPoolNames limits discovery to these pools. Empty means every pool.
	MetalLBPoolNames []string
	// MetalLBMaxAddresses caps the discovered addresses. Zero means the default.
	MetalLBMaxAddresses int
	// NodePortRange is the API server's --service-node-port-range, which it
	// does not publish. It is only used to warn about allocation ports.
	NodePortRange PortRange
	// ResyncInterval is the Panel/CR drift check period.
	ResyncInterval time.Duration
	// SFTPHostKeySecret names the Secret holding the gateway's SSH host key.
	SFTPHostKeySecret string
	// SFTPKeyOnly disables password authentication for SFTP.
	SFTPKeyOnly bool
	// SFTPMaxPending and SFTPMaxPendingPerIP limit the SFTP connections in
	// the SSH handshake, in total and per client address (0: the relay's
	// defaults).
	SFTPMaxPending      int
	SFTPMaxPendingPerIP int
	// StateCacheTTL bounds how often an agent is polled for GET /api/servers/:s.
	StateCacheTTL time.Duration
	// AgentWait is how long an open console is held while the server's agent
	// pod is replaced (ARCHITECTURE.md 5.9).
	AgentWait time.Duration
	// Timezone is passed to install Jobs as TZ.
	Timezone string
	// TLSDir, when set, holds the gateway's certificate, key and the internal
	// CA (pki.CertFile, pki.KeyFile, pki.CAFile): the remote API serves TLS
	// and calls to agents are HTTPS with a client certificate.
	TLSDir string
}

// PortRange is an inclusive range of ports.
type PortRange struct {
	From int32 `json:"from"`
	To   int32 `json:"to"`
}

// defaultNodePortRange is Kubernetes' default --service-node-port-range.
const defaultNodePortRange = "30000-32767"

func parsePortRange(v string) (PortRange, error) {
	from, to, ok := strings.Cut(strings.TrimSpace(v), "-")
	a, errA := strconv.ParseInt(from, 10, 32)
	b, errB := strconv.ParseInt(to, 10, 32)
	if !ok || errA != nil || errB != nil || a < 1 || a > b || b > 65535 {
		return PortRange{}, fmt.Errorf("%q is not a port range like %s", v, defaultNodePortRange)
	}
	return PortRange{From: int32(a), To: int32(b)}, nil
}

// FromEnv builds a Config from environment variables (PELICAN_GW_*).
func FromEnv() (*Config, error) {
	c := &Config{
		PanelURL:          strings.TrimSuffix(os.Getenv("PELICAN_GW_PANEL_URL"), "/"),
		NodeTokenID:       os.Getenv("PELICAN_GW_TOKEN_ID"),
		NodeToken:         os.Getenv("PELICAN_GW_TOKEN"),
		ListenPanel:       envOr("PELICAN_GW_LISTEN_PANEL", ":8080"),
		ListenRemote:      envOr("PELICAN_GW_LISTEN_REMOTE", ":8081"),
		ListenSFTP:        envOr("PELICAN_GW_LISTEN_SFTP", ":2022"),
		RemoteURL:         strings.TrimSuffix(envOr("PELICAN_GW_REMOTE_URL", "http://pelican-gateway.pelican-system.svc:8081"), "/"),
		ServersNamespace:  envOr("PELICAN_SERVERS_NAMESPACE", "pelican-servers"),
		SystemNamespace:   envOr("PELICAN_SYSTEM_NAMESPACE", "pelican-system"),
		DefaultClass:      envOr("PELICAN_DEFAULT_CLASS", "default"),
		AdvertisedVersion: envOr("PELICAN_GW_ADVERTISED_VERSION", "1.0.0"),
		AllowedOrigins:    splitList(os.Getenv("PELICAN_GW_ALLOWED_ORIGINS")),
		ExternalIPs:       splitList(os.Getenv("PELICAN_GW_EXTERNAL_IPS")),
		MetalLBPools:      os.Getenv("PELICAN_GW_METALLB_POOLS") == "true",
		MetalLBPoolNames:  splitList(os.Getenv("PELICAN_GW_METALLB_POOL_NAMES")),
		SFTPHostKeySecret: envOr("PELICAN_GW_SFTP_HOSTKEY_SECRET", "pelican-gateway-sftp-hostkey"),
		SFTPKeyOnly:       os.Getenv("PELICAN_GW_SFTP_KEY_ONLY") == "true",
		Timezone:          envOr("TZ", "UTC"),
		TLSDir:            os.Getenv("PELICAN_GW_TLS_DIR"),
		ResyncInterval:    15 * time.Minute,
		StateCacheTTL:     2 * time.Second,
		AgentWait:         2 * time.Minute,
	}
	if v := os.Getenv("PELICAN_GW_RESYNC_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("PELICAN_GW_RESYNC_INTERVAL: %w", err)
		}
		c.ResyncInterval = d
	}
	if v := os.Getenv("PELICAN_GW_AGENT_WAIT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return nil, fmt.Errorf("PELICAN_GW_AGENT_WAIT: %w", err)
		}
		c.AgentWait = d
	}
	r, err := parsePortRange(envOr("PELICAN_GW_NODE_PORT_RANGE", defaultNodePortRange))
	if err != nil {
		return nil, fmt.Errorf("PELICAN_GW_NODE_PORT_RANGE: %w", err)
	}
	c.NodePortRange = r
	sftpErr := c.sftpLimitsFromEnv()
	if v := os.Getenv("PELICAN_GW_METALLB_MAX_ADDRESSES"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("PELICAN_GW_METALLB_MAX_ADDRESSES: %w", err)
		}
		c.MetalLBMaxAddresses = n
	}
	// Tokens may be supplied through files (mounted Secrets).
	if c.NodeToken == "" {
		if p := os.Getenv("PELICAN_GW_TOKEN_FILE"); p != "" {
			b, err := os.ReadFile(p) //nolint:gosec // PELICAN_GW_TOKEN_FILE, a mounted Secret set by whoever deploys the gateway
			if err != nil {
				return nil, err
			}
			c.NodeToken = strings.TrimSpace(string(b))
		}
	}
	if c.NodeTokenID == "" {
		if p := os.Getenv("PELICAN_GW_TOKEN_ID_FILE"); p != "" {
			b, err := os.ReadFile(p) //nolint:gosec // PELICAN_GW_TOKEN_ID_FILE, a mounted Secret set by whoever deploys the gateway
			if err != nil {
				return nil, err
			}
			c.NodeTokenID = strings.TrimSpace(string(b))
		}
	}
	return c, errors.Join(sftpErr, c.Validate())
}

// Validate checks required fields.
func (c *Config) Validate() error {
	switch {
	case c.PanelURL == "":
		return errors.New("PELICAN_GW_PANEL_URL is required")
	case c.NodeTokenID == "" || c.NodeToken == "":
		return errors.New("PELICAN_GW_TOKEN_ID and PELICAN_GW_TOKEN are required")
	}
	return nil
}

// PlainHTTPPanel reports whether PanelURL is plain http, which sends SFTP
// passwords and the node token to the Panel unencrypted.
func (c *Config) PlainHTTPPanel() bool {
	u, err := url.Parse(c.PanelURL)
	return err == nil && u.Scheme == "http"
}

// UserAgent is the Wings User-Agent the Panel expects on every response.
func (c *Config) UserAgent() string {
	return fmt.Sprintf("Pelican Wings/v%s (id:%s)", c.AdvertisedVersion, c.NodeTokenID)
}

// sftpLimitsFromEnv reads the SFTP relay's connection limits.
func (c *Config) sftpLimitsFromEnv() error {
	var err error
	if c.SFTPMaxPending, err = envCount("PELICAN_GW_SFTP_MAX_PENDING"); err != nil {
		return err
	}
	c.SFTPMaxPendingPerIP, err = envCount("PELICAN_GW_SFTP_MAX_PENDING_PER_IP")
	return err
}

// envCount reads a non-negative count from k; unset is 0.
func envCount(k string) (int, error) {
	v := os.Getenv(k)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s: %q is not a number of connections", k, v)
	}
	return n, nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func splitList(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
