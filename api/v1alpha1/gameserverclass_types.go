package v1alpha1

import (
	"fmt"
	"strings"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ScratchVolumeType selects how the agent's scratch volume is provisioned.
// +kubebuilder:validation:Enum=Ephemeral;EmptyDir
type ScratchVolumeType string

// Scratch volume types.
const (
	ScratchEphemeral ScratchVolumeType = "Ephemeral"
	ScratchEmptyDir  ScratchVolumeType = "EmptyDir"
)

// DeletionPolicy selects what happens to the server PVC when the CR is deleted.
// +kubebuilder:validation:Enum=Delete;Retain;SnapshotThenDelete
type DeletionPolicy string

// Deletion policies.
const (
	DeletionDelete             DeletionPolicy = "Delete"
	DeletionRetain             DeletionPolicy = "Retain"
	DeletionSnapshotThenDelete DeletionPolicy = "SnapshotThenDelete"
)

// ExposureMode selects how game ports are exposed.
// +kubebuilder:validation:Enum=LoadBalancer;NodePort;HostPort
type ExposureMode string

// Exposure modes.
const (
	ExposureLoadBalancer ExposureMode = "LoadBalancer"
	ExposureNodePort     ExposureMode = "NodePort"
	ExposureHostPort     ExposureMode = "HostPort"
)

// ScratchSpec configures the scratch volume holding backup archives and agent temp files.
type ScratchSpec struct {
	// +kubebuilder:default=Ephemeral
	Type             ScratchVolumeType `json:"type,omitempty"`
	StorageClassName string            `json:"storageClassName,omitempty"`
	// SizeGiB is the scratch volume size; 0 means the size of the server PVC.
	// +kubebuilder:validation:Minimum=0
	SizeGiB int32 `json:"sizeGiB,omitempty"`
}

// StorageSpec configures per-server storage.
type StorageSpec struct {
	// StorageClassName must allow volume expansion. Empty selects the cluster default.
	StorageClassName string `json:"storageClassName,omitempty"`
	// DefaultSizeGiB is used when the Panel disk_space is 0 (unlimited).
	// +kubebuilder:default=20
	// +kubebuilder:validation:Minimum=1
	DefaultSizeGiB int32 `json:"defaultSizeGiB,omitempty"`
	// OverheadPercent grows the PVC beyond disk_space for logs, the activity database and install output.
	// +kubebuilder:default=10
	// +kubebuilder:validation:Minimum=0
	OverheadPercent int32       `json:"overheadPercent,omitempty"`
	Scratch         ScratchSpec `json:"scratch,omitempty"`
	// +kubebuilder:default=Delete
	DeletionPolicy DeletionPolicy `json:"deletionPolicy,omitempty"`
	// VolumeSnapshotClassName is the VolumeSnapshotClass for SnapshotThenDelete
	// and snapshotSchedule. Empty uses the cluster's default VolumeSnapshotClass.
	VolumeSnapshotClassName string `json:"volumeSnapshotClassName,omitempty"`
	// SnapshotSchedule is an optional cron expression for crash-consistent VolumeSnapshots.
	SnapshotSchedule string `json:"snapshotSchedule,omitempty"`
	// SnapshotRetain is how many scheduled snapshots to keep per server.
	// +kubebuilder:default=7
	// +kubebuilder:validation:Minimum=1
	SnapshotRetain int32 `json:"snapshotRetain,omitempty"`
}

// LoadBalancerProvider names a load balancer implementation whose annotation
// keys are known, so a class does not have to spell them out. A wrong key is
// silently ignored by the provider, which is hard to notice.
// +kubebuilder:validation:Enum="";metallb
type LoadBalancerProvider string

const (
	// LoadBalancerMetalLB fills in the MetalLB annotation keys.
	LoadBalancerMetalLB LoadBalancerProvider = "metallb"
)

// LoadBalancerSpec carries implementation specific annotation keys.
type LoadBalancerSpec struct {
	// Provider supplies the annotation keys of a known implementation.
	// "metallb" means metallb.io/loadBalancerIPs and metallb.io/allow-shared-ip.
	// An explicit ipAnnotation or sharingAnnotation always wins.
	Provider LoadBalancerProvider `json:"provider,omitempty"`
	// IPAnnotation pins the Service to the allocation IP (e.g. metallb.io/loadBalancerIPs).
	IPAnnotation string `json:"ipAnnotation,omitempty"`
	// SharingAnnotation lets several Services share one IP (e.g. metallb.io/allow-shared-ip).
	// Under externalTrafficPolicy Local the game pods sharing an IP get one
	// selector and run on one node, as a load balancer announcing the IP from
	// one node (MetalLB) requires; a sharing annotation set through
	// Annotations instead shares the IP without grouping the pods.
	SharingAnnotation string `json:"sharingAnnotation,omitempty"`
	// Annotations are added verbatim to every exposure Service.
	Annotations map[string]string `json:"annotations,omitempty"`
}

// MetalLB annotation keys.
const (
	MetalLBIPAnnotation      = "metallb.io/loadBalancerIPs"
	MetalLBSharingAnnotation = "metallb.io/allow-shared-ip"
)

// IPKey returns the annotation that pins a Service to an address.
func (l LoadBalancerSpec) IPKey() string {
	if l.IPAnnotation != "" {
		return l.IPAnnotation
	}
	if l.Provider == LoadBalancerMetalLB {
		return MetalLBIPAnnotation
	}
	return ""
}

// SharingKey returns the annotation that lets Services share an address.
func (l LoadBalancerSpec) SharingKey() string {
	if l.SharingAnnotation != "" {
		return l.SharingAnnotation
	}
	if l.Provider == LoadBalancerMetalLB {
		return MetalLBSharingAnnotation
	}
	return ""
}

// ExposureSpec configures how game ports reach players.
type ExposureSpec struct {
	// Mode is LoadBalancer, NodePort or HostPort. Under NodePort with
	// externalTrafficPolicy Local, and under HostPort, the operator schedules
	// the game pod onto the node whose InternalIP or ExternalIP is the
	// allocation IP (ExposureReady=False, reason AllocationIPNotOnNode, when a
	// cluster with more than one node has no such node).
	// +kubebuilder:default=LoadBalancer
	Mode ExposureMode `json:"mode,omitempty"`
	// ExternalTrafficPolicy of the exposure Services. Local delivers player
	// traffic only on nodes running the game pod and keeps each player's IP
	// address; servers sharing a LoadBalancer IP then run on one node, and
	// NodePort pins the pod to the allocation IP's node. Cluster forwards from
	// any node so pods run anywhere, but kube-proxy rewrites the source
	// address and game servers see a node IP instead of the player's (IP bans,
	// whitelists and per-IP limits stop working). See docs/classes.md.
	// +kubebuilder:default=Local
	ExternalTrafficPolicy corev1.ServiceExternalTrafficPolicy `json:"externalTrafficPolicy,omitempty"`
	LoadBalancer          LoadBalancerSpec                    `json:"loadBalancer,omitempty"`
	// ExternalIPs are the addresses advertised to the Panel through /api/system/ips.
	// Only the default class's list is used, when the gateway has none
	// configured; empty falls back to the MetalLB pool addresses (when
	// discovered), then to the node addresses.
	ExternalIPs []string `json:"externalIPs,omitempty"`
}

// EgressRule allows game pods and agent pods to reach an in-cluster destination.
type EgressRule struct {
	CIDR  string  `json:"cidr"`
	Ports []int32 `json:"ports,omitempty"`
}

// InClusterEgressSpec lists in-cluster destinations game pods (GameServers,
// Additional) and agent pods (Additional) may reach.
type InClusterEgressSpec struct {
	// GameServers allows game pods to reach other game pods on any port.
	// +kubebuilder:default=true
	GameServers *bool        `json:"gameServers,omitempty"`
	Additional  []EgressRule `json:"additional,omitempty"`
}

// DefaultBlockedEgressCIDRs is NetworkSpec.BlockedEgressCIDRs when unset; it
// matches the field's CRD default.
var DefaultBlockedEgressCIDRs = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10"}

// LinkLocalCIDR is excluded from the egress of game pods and agent pods while
// NetworkSpec.Enabled is true, and from install Job egress while the chart's
// networkPolicies.enabled is true.
const LinkLocalCIDR = "169.254.0.0/16"

// NetworkSpec configures NetworkPolicies.
type NetworkSpec struct {
	InClusterEgress InClusterEgressSpec `json:"inClusterEgress,omitempty"`
	// BlockedEgressCIDRs are IPv4 ranges excluded from the 0.0.0.0/0 egress rule
	// of game pods and agent pods. Unset means the private and shared ranges
	// (10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 100.64.0.0/10), which cover the
	// usual pod, service, node and LAN ranges; an explicit empty list blocks only
	// link-local. The DNS, remote API and
	// inClusterEgress rules are separate allow rules and still reach
	// destinations in these ranges; allow further private destinations with
	// inClusterEgress.additional.
	// +kubebuilder:default={"10.0.0.0/8","172.16.0.0/12","192.168.0.0/16","100.64.0.0/10"}
	BlockedEgressCIDRs []string `json:"blockedEgressCIDRs,omitempty"`
	// NodeCIDRs are admitted on the agent HTTP port for kubelet probes and hooks.
	NodeCIDRs []string `json:"nodeCIDRs,omitempty"`
	// Enabled restricts the server's pods with per-server NetworkPolicies.
	// false makes both policies admit all traffic, which also lifts the
	// chart's default-deny for these pods.
	// +kubebuilder:default=true
	Enabled *bool `json:"enabled,omitempty"`
}

// ContainerResources are simple resource amounts.
type ContainerResources struct {
	CPU         resource.Quantity `json:"cpu,omitempty"`
	Memory      resource.Quantity `json:"memory,omitempty"`
	MemoryLimit resource.Quantity `json:"memoryLimit,omitempty"`
}

// ResourcesSpec maps Panel build limits to pod resources.
type ResourcesSpec struct {
	// MemoryOverheadPercent grows the memory limit beyond memory_limit (Wings docker.overhead).
	// +kubebuilder:default=5
	// +kubebuilder:validation:Minimum=0
	MemoryOverheadPercent int32 `json:"memoryOverheadPercent,omitempty"`
	// CPURequestPercentOfLimit is the overcommit knob.
	// +kubebuilder:default=25
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	CPURequestPercentOfLimit int32 `json:"cpuRequestPercentOfLimit,omitempty"`
	// MemoryRequestPercentOfLimit is the memory overcommit knob. 100 reserves
	// the Panel's memory_limit for every server, which is what the scheduler
	// needs to guarantee it. Lower values overcommit deliberately: memory is
	// incompressible, so a server that grows into its limit on a full node is
	// evicted rather than throttled.
	// +kubebuilder:default=100
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=100
	MemoryRequestPercentOfLimit int32 `json:"memoryRequestPercentOfLimit,omitempty"`
	// UnlimitedMemoryMiB is used when memory_limit is 0.
	// +kubebuilder:default=4096
	// +kubebuilder:validation:Minimum=1
	UnlimitedMemoryMiB int32 `json:"unlimitedMemoryMiB,omitempty"`
	// UnlimitedCPUPercent is used when cpu_limit is 0; 0 means no limit.
	// +kubebuilder:validation:Minimum=0
	UnlimitedCPUPercent int32 `json:"unlimitedCpuPercent,omitempty"`
	// +kubebuilder:default="100m"
	MinCPU resource.Quantity `json:"minCpu,omitempty"`
	// +kubebuilder:default=100
	TmpSizeMiB int32              `json:"tmpSizeMiB,omitempty"`
	Agent      ContainerResources `json:"agent,omitempty"`
}

// SecuritySpec pins the UID game pods run as.
type SecuritySpec struct {
	// RunAsUser is the pinned non-root UID and GID.
	// +kubebuilder:default=1000
	// +kubebuilder:validation:Minimum=1
	RunAsUser int64 `json:"runAsUser,omitempty"`
	// GeneratePasswdEntry generates an /etc/passwd entry for the UID inside the game container.
	// +kubebuilder:default=true
	GeneratePasswdEntry *bool `json:"generatePasswdEntry,omitempty"`
	// UseNamespaceUIDRange reads the OpenShift UID range annotation of the namespace and
	// uses its start instead of RunAsUser.
	UseNamespaceUIDRange bool `json:"useNamespaceUIDRange,omitempty"`
}

// InstallJobSpec configures install Jobs.
type InstallJobSpec struct {
	// +kubebuilder:default=pelican-installer
	ServiceAccountName string             `json:"serviceAccountName,omitempty"`
	Resources          ContainerResources `json:"resources,omitempty"`
	// StrictExitCode makes a non-zero script exit code fail the install, as in Wings.
	StrictExitCode bool `json:"strictExitCode,omitempty"`
	// +kubebuilder:default=3600
	ActiveDeadlineSeconds int64 `json:"activeDeadlineSeconds,omitempty"`
	// PrepareTimeoutSeconds bounds how long the operator waits for the agent to report prepared.
	// +kubebuilder:default=600
	PrepareTimeoutSeconds int64 `json:"prepareTimeoutSeconds,omitempty"`
	// RunAsRoot runs the install container as UID 0 (egg scripts expect it).
	// +kubebuilder:default=true
	RunAsRoot *bool `json:"runAsRoot,omitempty"`
	// DisableSeccomp leaves the seccomp profile unset on install pods. OpenShift's
	// anyuid SCC (needed for root installs) rejects pods that set one.
	DisableSeccomp bool `json:"disableSeccomp,omitempty"`
}

// FailoverSpec configures node-loss handling.
type FailoverSpec struct {
	// ForceDeleteAfter force-deletes a pod stuck Terminating on a NotReady node (e.g. 5m). Empty = never.
	ForceDeleteAfter *metav1.Duration `json:"forceDeleteAfter,omitempty"`
}

// ImageResolutionSpec configures how the operator finds the image ENTRYPOINT/CMD.
type ImageResolutionSpec struct {
	// RegistryLookup resolves the image config from the registry.
	RegistryLookup bool     `json:"registryLookup,omitempty"`
	PullSecrets    []string `json:"pullSecrets,omitempty"`
	// EntrypointOverrides maps an image reference glob to the argv to run.
	EntrypointOverrides map[string][]string `json:"entrypointOverrides,omitempty"`
	// ServerDirMounts maps an image reference glob, matched like
	// EntrypointOverrides, to extra paths where the game container also mounts
	// the server directory, for images that keep their files somewhere other
	// than /home/container (itzg/minecraft-server uses /data).
	// +kubebuilder:validation:MaxProperties=64
	ServerDirMounts map[string]ServerDirMountPaths `json:"serverDirMounts,omitempty"`
	// PinDigest resolves tags to digests on every pod creation (Wings' pull-on-start).
	// +kubebuilder:default=true
	PinDigest *bool `json:"pinDigest,omitempty"`
}

// ServerDirMountPaths are absolute paths in the game container where the server
// directory is mounted in addition to /home/container. A path must not equal,
// contain or lie under a path pelican-k8s mounts itself or a kernel filesystem
// (ServerDirMountReserved).
// +kubebuilder:validation:MaxItems=8
// +kubebuilder:validation:items:MaxLength=255
// +kubebuilder:validation:items:Pattern=`^(/[^/]+)+$`
// +kubebuilder:validation:XValidation:rule="self.all(p, !p.matches('(^|/)[.][.]?(/|$)'))",message="paths must not contain . or .. segments"
// +kubebuilder:validation:XValidation:rule="self.all(p, ['/home/container', '/pelican', '/etc', '/tmp', '/proc', '/sys', '/dev'].all(r, p != r && !p.startsWith(r + '/') && !r.startsWith(p + '/')))",message="paths must not equal, contain or lie under /home/container, /pelican, /etc, /tmp, /proc, /sys or /dev"
// +listType=set
type ServerDirMountPaths []string

// ServerDirMountReserved are the paths a serverDirMounts entry must not equal,
// contain or lie under: the ones pelican-k8s mounts in the game container and
// the kernel filesystems. The CRD's validation rule repeats the list.
var ServerDirMountReserved = []string{"/home/container", "/pelican", "/etc", "/tmp", "/proc", "/sys", "/dev"}

// CheckServerDirMount reports why p cannot be a serverDirMounts path, or nil.
// It applies the CRD's rules again, for classes stored before them.
func CheckServerDirMount(p string) error {
	// maxLength in the CRD counts characters, not bytes.
	if !strings.HasPrefix(p, "/") || utf8.RuneCountInString(p) > 255 {
		return fmt.Errorf("%q is not an absolute path of at most 255 characters", p)
	}
	for _, seg := range strings.Split(p[1:], "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("%q has an empty, . or .. segment", p)
		}
	}
	for _, r := range ServerDirMountReserved {
		if p == r || strings.HasPrefix(p, r+"/") || strings.HasPrefix(r, p+"/") {
			return fmt.Errorf("%q overlaps %s, which pelican-k8s mounts itself", p, r)
		}
	}
	return nil
}

// ImagesSpec names the pelican-k8s images injected into game pods.
type ImagesSpec struct {
	Shim  string `json:"shim,omitempty"`
	Agent string `json:"agent,omitempty"`
	// +kubebuilder:default=IfNotPresent
	PullPolicy corev1.PullPolicy `json:"pullPolicy,omitempty"`
}

// SchedulingSpec configures where game pods are placed (ARCHITECTURE.md 7.7).
type SchedulingSpec struct {
	// PreferAgentNode gives the game pod a preferred pod affinity toward its
	// agent pod's node, so the agent moves only when that node does not fit.
	// +kubebuilder:default=true
	PreferAgentNode *bool `json:"preferAgentNode,omitempty"`
}

// PrefersAgentNode reports the effective preferAgentNode (default true).
func (s SchedulingSpec) PrefersAgentNode() bool {
	return s.PreferAgentNode == nil || *s.PreferAgentNode
}

// GameServerClassSpec is the cluster-side policy for a set of GameServers.
type GameServerClassSpec struct {
	Storage         StorageSpec         `json:"storage,omitempty"`
	Exposure        ExposureSpec        `json:"exposure,omitempty"`
	Network         NetworkSpec         `json:"network,omitempty"`
	Resources       ResourcesSpec       `json:"resources,omitempty"`
	Security        SecuritySpec        `json:"security,omitempty"`
	Install         InstallJobSpec      `json:"install,omitempty"`
	Failover        FailoverSpec        `json:"failover,omitempty"`
	ImageResolution ImageResolutionSpec `json:"imageResolution,omitempty"`
	Images          ImagesSpec          `json:"images,omitempty"`
	Scheduling      SchedulingSpec      `json:"scheduling,omitempty"`
	// ServiceAccountName is the ServiceAccount of game pods.
	// +kubebuilder:default=pelican-game
	ServiceAccountName string `json:"serviceAccountName,omitempty"`
	// AgentServiceAccountName is the ServiceAccount of agent pods.
	// +kubebuilder:default=pelican-agent
	AgentServiceAccountName string `json:"agentServiceAccountName,omitempty"`
	// AgentConfigMap names the ConfigMap holding the agent's Wings config.yml.
	// +kubebuilder:default=pelican-agent-config
	AgentConfigMap string `json:"agentConfigMap,omitempty"`
	// SuspendScalesToZero also runs no agent pod for a suspended server.
	SuspendScalesToZero bool `json:"suspendScalesToZero,omitempty"`
	// TerminationGracePeriodSeconds must exceed Wings' 10 minute stop wait.
	// +kubebuilder:default=660
	TerminationGracePeriodSeconds int64 `json:"terminationGracePeriodSeconds,omitempty"`
	// NodeSelector and Tolerations are applied to both pods and install Jobs.
	NodeSelector map[string]string   `json:"nodeSelector,omitempty"`
	Tolerations  []corev1.Toleration `json:"tolerations,omitempty"`
	// RuntimeClassName is applied to both pods and install Jobs, for example
	// a sandboxed runtime such as gVisor. Empty uses the node's default runtime.
	RuntimeClassName string `json:"runtimeClassName,omitempty"`
	// AgentRuntimeClassName overrides RuntimeClassName for agent pods: unset
	// uses RuntimeClassName, empty uses the node's default runtime.
	AgentRuntimeClassName *string `json:"agentRuntimeClassName,omitempty"`
	// PriorityClassName is applied to game pods.
	PriorityClassName string `json:"priorityClassName,omitempty"`
	// AgentPriorityClassName is applied to agent pods. It should rank above
	// game pods, so an agent that follows its game pod to a full node can
	// preempt lower-priority pods there.
	// +kubebuilder:default=pelican-agent
	AgentPriorityClassName string `json:"agentPriorityClassName,omitempty"`
}

// GameServerClass is admin-owned, cluster-scoped policy referenced by GameServer.spec.className.
//
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Cluster,shortName=gsc
// +kubebuilder:printcolumn:name="Exposure",type=string,JSONPath=`.spec.exposure.mode`
// +kubebuilder:printcolumn:name="StorageClass",type=string,JSONPath=`.spec.storage.storageClassName`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type GameServerClass struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec GameServerClassSpec `json:"spec,omitempty"`
}

// GameServerClassList contains a list of GameServerClass.
//
// +kubebuilder:object:root=true
type GameServerClassList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []GameServerClass `json:"items"`
}

func init() {
	SchemeBuilder.Register(&GameServerClass{}, &GameServerClassList{})
}
