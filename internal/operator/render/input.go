// Package render builds the Kubernetes objects owned by a GameServer from the
// CR, its class and the parsed Panel settings. Functions here are pure so that
// they can be unit tested without a cluster. See ARCHITECTURE.md 7.4-7.5, 8.2.
package render

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/settings"
)

// Well-known ports and paths shared by the components.
const (
	AgentPort   = 8080
	SFTPPort    = 2022
	GatewayPort = 8081
	ShimPort    = 8082
	// ReadyPort is where the game container's shim listens while the game
	// process runs, for the tcpSocket readiness probe, unless an allocation
	// takes it (GameReadyPort).
	ReadyPort      = 8083
	ArgvFile       = "/pelican/etc/argv"
	PasswdFile     = "/pelican/etc/passwd" //nolint:gosec // a file path, not a credential
	GroupFile      = "/pelican/etc/group"
	ContainerHome  = "/home/container"
	AgentRoot      = "/var/lib/pelican"
	ScratchDir     = "/scratch"
	GameContainer  = "game"
	AgentContainer = "agent"
	// ShimTokenKey is the key of the shim token in the ShimSecret.
	ShimTokenKey = "token"

	// AnnotationTemplateHash marks a pod with the hash of the template it was created from.
	AnnotationTemplateHash = "pelican-k8s.io/template-hash"
	// LabelPartOf is set on every pelican-k8s component pod.
	LabelPartOf = "app.kubernetes.io/part-of"
	PartOfValue = "pelican-k8s"
	LabelName   = "app.kubernetes.io/name"
)

// Where the certificates are mounted when TLS is on (ARCHITECTURE.md 12.5).
const (
	// AgentTLSDir holds the agent's certificate Secret.
	AgentTLSDir = "/etc/pelican-tls"
	// GameCAFile is the CA bundle the shim verifies the agent with.
	GameCAFile = "/pelican/tls/ca.crt"
)

// AgentURL is the base URL of the agent API on a pod IP without TLS: plain
// HTTP on the pod network, each request carrying the agent's token, the port
// admitted only from pelican-k8s pods by the agent pod's NetworkPolicy (12.4).
// With TLS callers use https and a name from pki.AgentHost instead (12.6).
func AgentURL(ip string) string {
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(ip, strconv.Itoa(AgentPort))}).String()
}

// Input is everything needed to render the owned objects.
type Input struct {
	GS       *v1alpha1.GameServer
	Class    *v1alpha1.GameServerClass
	Settings *settings.Settings
	// UID is the resolved pinned UID/GID for the game pod.
	UID int64
	// Image is the game image to run, possibly digest pinned.
	Image     string
	NeverPull bool
	// Argv is the resolved entrypoint; nil lets the probe init container decide.
	Argv []string
	// ServerDirMounts are the extra paths where the game container mounts the
	// server directory (class serverDirMounts matching the image), already
	// checked with v1alpha1.CheckServerDirMount.
	ServerDirMounts []string
	// SystemNamespace is where the gateway and operator run (for NetworkPolicies).
	SystemNamespace string
	// EnvSecretExists reports whether the egg variable Secret is present (install Job envFrom).
	EnvSecretExists bool
	// NodeNames, when set, are the only nodes the game pod may run on: the
	// nodes that own the allocation IP under NodePort (externalTrafficPolicy
	// Local) and HostPort exposure.
	NodeNames []string
	// SharedIPNode, when set, is the only node a new game pod sharing its
	// LoadBalancer address may run on: the node of the other game pods on
	// that address, or of its busy agent pod while there are none
	// (ARCHITECTURE.md 9.3).
	SharedIPNode string
	// GameAffinity is the game pod's pod affinity toward the agent pod.
	GameAffinity GameAffinity
	// AgentNode, when set, is the only node the agent pod may run on: the
	// game pod's node.
	AgentNode string
	// TLS secures the agent's HTTP API and the shim connection with the
	// certificate in names.TLSSecret (ARCHITECTURE.md 12.5).
	TLS bool
}

// UUID returns the server UUID.
func (in *Input) UUID() string { return in.Settings.UUID }

// Labels returns the common labels of owned objects.
func (in *Input) Labels(component string) map[string]string {
	l := map[string]string{
		v1alpha1.LabelServerUUID:       in.UUID(),
		LabelPartOf:                    PartOfValue,
		LabelName:                      "gameserver",
		"app.kubernetes.io/managed-by": "pelican-operator",
	}
	if component != "" {
		l[v1alpha1.LabelComponent] = component
	}
	if in.Settings.Egg.ID != "" {
		l[v1alpha1.LabelEggUUID] = in.Settings.Egg.ID
	}
	return l
}

// Meta returns object metadata in the GameServer namespace.
func (in *Input) Meta(name, component string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: in.GS.Namespace, Labels: in.Labels(component)}
}

// GameResources maps the Panel build limits to container resources (section 11).
func GameResources(b settings.Build, r v1alpha1.ResourcesSpec) corev1.ResourceRequirements {
	memMiB := b.MemoryLimit
	if memMiB <= 0 {
		memMiB = int64(r.UnlimitedMemoryMiB)
	}
	if memMiB <= 0 {
		memMiB = 4096
	}
	overhead := int64(r.MemoryOverheadPercent)
	if overhead < 0 {
		overhead = 0
	}
	limMiB := memMiB * (100 + overhead) / 100
	// The Panel's memory_limit is a cap, not an estimate. Reserving all of it
	// is the safe default; a class may reserve less and overcommit on purpose.
	reqPct := int64(r.MemoryRequestPercentOfLimit)
	if reqPct <= 0 || reqPct > 100 {
		reqPct = 100
	}
	reqMiB := memMiB * reqPct / 100
	if reqMiB < 1 {
		reqMiB = 1
	}
	req := corev1.ResourceList{corev1.ResourceMemory: *resource.NewQuantity(reqMiB*1024*1024, resource.BinarySI)}
	lim := corev1.ResourceList{corev1.ResourceMemory: *resource.NewQuantity(limMiB*1024*1024, resource.BinarySI)}

	minCPU := r.MinCPU
	if minCPU.IsZero() {
		minCPU = resource.MustParse("100m")
	}
	pct := b.CPULimit
	if pct <= 0 {
		pct = int64(r.UnlimitedCPUPercent)
	}
	if pct > 0 {
		limit := resource.NewMilliQuantity(pct*10, resource.DecimalSI)
		reqPct := int64(r.CPURequestPercentOfLimit)
		if reqPct <= 0 {
			reqPct = 25
		}
		reqm := pct * 10 * reqPct / 100
		request := resource.NewMilliQuantity(reqm, resource.DecimalSI)
		if request.Cmp(minCPU) < 0 {
			request = &minCPU
		}
		if request.Cmp(*limit) > 0 {
			request = limit
		}
		lim[corev1.ResourceCPU] = *limit
		req[corev1.ResourceCPU] = *request
	} else {
		req[corev1.ResourceCPU] = minCPU
	}
	return corev1.ResourceRequirements{Requests: req, Limits: lim}
}

// PVCSize returns the volume size for the Panel disk_space (section 10.1).
func PVCSize(b settings.Build, s v1alpha1.StorageSpec) resource.Quantity {
	diskMiB := b.DiskSpace
	if diskMiB <= 0 {
		gib := int64(s.DefaultSizeGiB)
		if gib <= 0 {
			gib = 20
		}
		diskMiB = gib * 1024
	}
	overhead := int64(s.OverheadPercent)
	if overhead < 0 {
		overhead = 0
	}
	sizeMiB := diskMiB * (100 + overhead) / 100
	return *resource.NewQuantity(sizeMiB*1024*1024, resource.BinarySI)
}

// ScratchSize returns the scratch volume size.
func ScratchSize(pvc resource.Quantity, s v1alpha1.StorageSpec) resource.Quantity {
	if s.Scratch.SizeGiB > 0 {
		return *resource.NewQuantity(int64(s.Scratch.SizeGiB)*1024*1024*1024, resource.BinarySI)
	}
	return pvc
}

// InstallResources returns the install Job resources: limits of max(server,
// class) as Wings does, and requests that do not depend on the size of the
// server: the game container's memory request capped at the class's install
// memory, and the class's minimum CPU.
func InstallResources(b settings.Build, r v1alpha1.ResourcesSpec, i v1alpha1.InstallJobSpec) corev1.ResourceRequirements {
	game := GameResources(b, r)
	mem := game.Limits[corev1.ResourceMemory]
	if !i.Resources.Memory.IsZero() && i.Resources.Memory.Cmp(mem) > 0 {
		mem = i.Resources.Memory
	}
	// The request is the game container's, so a class that overcommits memory
	// is not undone by every install Job reserving the full limit, and at
	// most the class's install memory: an install script does not need the
	// memory of the server it installs reserved.
	memReq := game.Requests[corev1.ResourceMemory]
	if !i.Resources.Memory.IsZero() && memReq.Cmp(i.Resources.Memory) > 0 {
		memReq = i.Resources.Memory
	}
	if memReq.Cmp(mem) > 0 {
		memReq = mem
	}
	out := corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceMemory: memReq},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: mem},
	}
	// The CPU request is the class minimum, not the game container's: an
	// install uses what is free up to its limit, and reserving a share of the
	// server's limit keeps the Job Pending on a node the script would run
	// fine on.
	cpuReq := r.MinCPU
	if cpuReq.IsZero() {
		cpuReq = resource.MustParse("100m")
	}
	if cpuLimit, hasLimit := game.Limits[corev1.ResourceCPU]; hasLimit {
		if !i.Resources.CPU.IsZero() && i.Resources.CPU.Cmp(cpuLimit) > 0 {
			cpuLimit = i.Resources.CPU
		}
		out.Limits[corev1.ResourceCPU] = cpuLimit
		if cpuReq.Cmp(cpuLimit) > 0 {
			cpuReq = cpuLimit
		}
	}
	out.Requests[corev1.ResourceCPU] = cpuReq
	return out
}

// Hash returns a short stable hash of an object.
func Hash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "error"
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

// GameReadyPort returns the port of the game container's readiness listener:
// ReadyPort, or the next port above it that no allocation uses. The listener
// shares the pod's network namespace with the game process, which must keep
// every allocation port to itself.
func GameReadyPort(in *Input) int32 {
	used := map[int32]bool{}
	for _, p := range in.Settings.Ports() {
		used[p] = true
	}
	port := int32(ReadyPort)
	for used[port] {
		port++
	}
	return port
}

func boolPtr(b bool) *bool    { return &b }
func int64Ptr(i int64) *int64 { return &i }
func int32Ptr(i int32) *int32 { return &i }

// RuntimeClass returns the class's RuntimeClassName, nil when unset.
func RuntimeClass(cls v1alpha1.GameServerClassSpec) *string {
	return nonEmpty(cls.RuntimeClassName)
}

// AgentRuntimeClass returns the RuntimeClass of agent pods: the class's
// AgentRuntimeClassName when set (empty meaning the node's default runtime),
// otherwise its RuntimeClassName. nil means the node's default runtime.
func AgentRuntimeClass(cls v1alpha1.GameServerClassSpec) *string {
	if cls.AgentRuntimeClassName != nil {
		return nonEmpty(*cls.AgentRuntimeClassName)
	}
	return RuntimeClass(cls)
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func fmtUID(uid int64) string { return fmt.Sprintf("%d", uid) }
