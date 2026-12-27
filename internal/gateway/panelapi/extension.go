package panelapi

import (
	"context"
	"net/http"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/gateway/config"
	"github.com/Claiyc/pelican-k8s/internal/version"
)

// The extension API tells the optional Panel plugin what the Wings API has no
// place for (ARCHITECTURE.md 5.10). It only reads, and it answers from the
// gateway's caches.
const (
	extensionPrefix = "/api/pelican-k8s/v1"
	// extensionAPIVersion is the major version in extensionPrefix.
	extensionAPIVersion = 1
)

// extensionCapabilities names what this gateway can answer. The plugin hides
// what it does not find here, so a plugin newer than its gateway keeps working.
var extensionCapabilities = []string{"setup", "problems", "topology"}

// Where /api/system/ips takes its addresses from.
const (
	addressesFromGateway = "gateway"
	addressesFromClass   = "class"
	addressesFromMetalLB = "metallb"
	addressesFromNodes   = "nodes"
)

type extensionInfo struct {
	APIVersion   int              `json:"api_version"`
	Version      string           `json:"version"`
	Capabilities []string         `json:"capabilities"`
	Nodes        extensionNodes   `json:"nodes"`
	DefaultClass extensionClass   `json:"default_class"`
	Addresses    string           `json:"address_source"`
	NodePorts    config.PortRange `json:"node_port_range"`
}

type extensionNodes struct {
	Ready int `json:"ready"`
	Total int `json:"total"`
}

type extensionClass struct {
	Name string `json:"name"`
	// Found is false when the class new servers get does not exist.
	Found        bool                  `json:"found"`
	ExposureMode v1alpha1.ExposureMode `json:"exposure_mode,omitempty"`
}

// extensionInfo serves GET /api/pelican-k8s/v1/info, by which the plugin also
// recognises a pelican-k8s node: Wings answers 404.
func (h *Handler) extensionInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	info := extensionInfo{
		APIVersion:   extensionAPIVersion,
		Version:      version.Version,
		Capabilities: extensionCapabilities,
		DefaultClass: extensionClass{Name: h.Store.DefaultClass},
		NodePorts:    h.Cfg.NodePortRange,
	}
	nodes := &corev1.NodeList{}
	if err := h.Store.Client.List(ctx, nodes); err != nil {
		h.extensionError(w, err)
		return
	}
	info.Nodes.Total = len(nodes.Items)
	for i := range nodes.Items {
		if nodeReady(&nodes.Items[i]) {
			info.Nodes.Ready++
		}
	}
	cls, err := h.Store.Class(ctx, nil)
	switch {
	case err == nil:
		info.DefaultClass.Found = true
		info.DefaultClass.ExposureMode = cls.Spec.Exposure.Mode
		if info.DefaultClass.ExposureMode == "" {
			info.DefaultClass.ExposureMode = v1alpha1.ExposureLoadBalancer
		}
	case !apierrors.IsNotFound(err):
		h.extensionError(w, err)
		return
	}
	_, info.Addresses = h.addresses(ctx)
	writeJSON(w, http.StatusOK, info)
}

// extensionError hides the cause from the answer; it goes to the log.
func (h *Handler) extensionError(w http.ResponseWriter, err error) {
	h.Log.Error("extension api: cannot read the cluster state", "error", err)
	writeError(w, http.StatusInternalServerError, "cannot read the cluster state")
}

func nodeReady(n *corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

// addresses returns the IPs offered to the Panel for allocations and which
// source they come from: the first non-empty one.
func (h *Handler) addresses(ctx context.Context) (ips []string, source string) {
	if len(h.Cfg.ExternalIPs) > 0 {
		return h.Cfg.ExternalIPs, addressesFromGateway
	}
	if cls, err := h.Store.Class(ctx, nil); err == nil && len(cls.Spec.Exposure.ExternalIPs) > 0 {
		return cls.Spec.Exposure.ExternalIPs, addressesFromClass
	}
	if h.Pools != nil {
		if ips = h.Pools.Addresses(ctx); len(ips) > 0 {
			return ips, addressesFromMetalLB
		}
	}
	return h.nodeAddresses(ctx), addressesFromNodes
}

func (h *Handler) nodeAddresses(ctx context.Context) []string {
	nodes := &corev1.NodeList{}
	if err := h.Store.Client.List(ctx, nodes); err != nil {
		return nil
	}
	var ips []string
	for _, n := range nodes.Items {
		for _, a := range n.Status.Addresses {
			if a.Type == corev1.NodeExternalIP || a.Type == corev1.NodeInternalIP {
				ips = append(ips, a.Address)
			}
		}
	}
	return ips
}
