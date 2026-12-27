package panelapi

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
	"github.com/Claiyc/pelican-k8s/internal/operator/settings"
)

// Severities. Danger: the server cannot work until someone acts. Warning: it
// waits, or lost something, and may recover by itself. Info: nothing is wrong.
const (
	severityDanger  = "danger"
	severityWarning = "warning"
	severityInfo    = "info"
)

// problem is something that is wrong with a server. Code is the contract with
// the Panel plugin, which has the texts; Message is the cluster's own.
type problem struct {
	Code     string      `json:"code"`
	Severity string      `json:"severity"`
	Since    metav1.Time `json:"since"`
	Message  string      `json:"message"`
}

// problemRule derives a problem from a condition (ARCHITECTURE.md 5.10). A
// condition no rule names is not a problem: a pending recreate for a new
// template, for one, is on every running server after an upgrade.
type problemRule struct {
	code      string
	severity  string
	condition string
	status    metav1.ConditionStatus
	reasons   []string // nil: any
	// after is how long the condition has to last. Shorter waits are part of a
	// normal start or provisioning, and the console prints them.
	after time.Duration
	// during limits the rule to servers in that situation. nil: always.
	during func(gs *v1alpha1.GameServer) bool
}

// problemRules are ordered by cause: of two problems with one severity the
// first is the one that explains the other.
var problemRules = []problemRule{
	{code: "node_lost", severity: severityDanger, condition: v1alpha1.ConditionNodeLost, status: metav1.ConditionTrue},
	{code: "runtime_class_missing", severity: severityDanger, condition: v1alpha1.ConditionRuntimeClassReady, status: metav1.ConditionFalse, during: processOffline},
	{code: "address_unusable", severity: severityDanger, condition: v1alpha1.ConditionExposureReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonPortOutOfRange}},
	{code: "image_pull_failed", severity: severityDanger, condition: v1alpha1.ConditionGamePodReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonImagePullFailed}, during: wantsToRun},
	{code: "agent_not_running", severity: severityDanger, condition: v1alpha1.ConditionAgentReady, status: metav1.ConditionFalse, after: 3 * time.Minute},
	{code: "address_not_working", severity: severityDanger, condition: v1alpha1.ConditionExposureReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonAllocationIPNotOnNode, v1alpha1.ReasonAddressMismatch, v1alpha1.ReasonServiceError}},
	{code: "address_not_working", severity: severityDanger, condition: v1alpha1.ConditionExposureReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonAddressPending}, after: 2 * time.Minute},
	{code: "no_room", severity: severityWarning, condition: v1alpha1.ConditionGamePodReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonUnschedulable}, after: time.Minute, during: wantsToRun},
	{code: "storage_not_ready", severity: severityWarning, condition: v1alpha1.ConditionVolumeReady, status: metav1.ConditionFalse, after: 5 * time.Minute},
	{code: "storage_not_ready", severity: severityWarning, condition: v1alpha1.ConditionGamePodReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonWaitingForVolume}, after: 5 * time.Minute, during: wantsToRun},
	{code: "start_hangs", severity: severityWarning, condition: v1alpha1.ConditionGamePodReady, status: metav1.ConditionFalse, reasons: []string{v1alpha1.ReasonStarting, v1alpha1.ReasonShimNotAttached}, after: 5 * time.Minute, during: wantsToRun},
	{code: "moving_to_address", severity: severityInfo, condition: v1alpha1.ConditionRecreatePending, status: metav1.ConditionTrue, reasons: []string{v1alpha1.ReasonSharedIPNodeMismatch, v1alpha1.ReasonSharedIPPortsOutdated}},
}

func wantsToRun(gs *v1alpha1.GameServer) bool { return gs.Spec.Power.Desired == v1alpha1.PowerRunning }

func processOffline(gs *v1alpha1.GameServer) bool {
	return gs.Status.Process.State == "" || gs.Status.Process.State == v1alpha1.ProcessOffline
}

// offlineFromOOM reports whether the server is off because it ran out of
// memory. The last exit stays in the status through later starts and stops, so
// the process must have gone offline with it: the operator records the exit
// when it tells the agent, which reports the process offline right after.
func offlineFromOOM(gs *v1alpha1.GameServer) bool {
	p := gs.Status.Process
	if p.LastExit == nil || !p.LastExit.OOMKilled || !processOffline(gs) || wantsToRun(gs) {
		return false
	}
	return p.Since == nil || p.Since.Sub(p.LastExit.At.Time) < time.Minute
}

// problemsOf returns what is wrong with a server, the most severe first. A
// suspended server has no problems: it is off on purpose, and its class may
// run no agent for it. pod is its game pod, or nil.
func problemsOf(gs *v1alpha1.GameServer, st *settings.Settings, pod *corev1.Pod, now time.Time) []problem {
	out := []problem{}
	if st.Suspended {
		return out
	}
	for _, rule := range problemRules {
		c := meta.FindStatusCondition(gs.Status.Conditions, rule.condition)
		if c == nil || c.Status != rule.status || (rule.reasons != nil && !slices.Contains(rule.reasons, c.Reason)) {
			continue
		}
		if rule.during != nil && !rule.during(gs) {
			continue
		}
		since := conditionSince(c, pod)
		if now.Sub(since.Time) < rule.after {
			continue
		}
		out = append(out, problem{Code: rule.code, Severity: rule.severity, Since: since, Message: c.Message})
	}
	if offlineFromOOM(gs) {
		out = append(out, problem{Code: "out_of_memory", Severity: severityWarning, Since: gs.Status.Process.LastExit.At})
	}
	rank := map[string]int{severityDanger: 0, severityWarning: 1, severityInfo: 2}
	slices.SortStableFunc(out, func(a, b problem) int { return cmp.Compare(rank[a.Severity], rank[b.Severity]) })
	return out
}

// conditionSince returns since when a condition has been what it is. Its
// transition time only moves with its status: GamePodReady is False from the
// moment a server stops, so a start that waits counts from its game pod.
func conditionSince(c *metav1.Condition, pod *corev1.Pod) metav1.Time {
	if c.Type == v1alpha1.ConditionGamePodReady && pod != nil && pod.CreationTimestamp.After(c.LastTransitionTime.Time) {
		return pod.CreationTimestamp
	}
	return c.LastTransitionTime
}

type serverSummary struct {
	UUID    string   `json:"uuid"`
	Name    string   `json:"name"`
	Problem *problem `json:"problem"`
	// Orphaned servers are on the cluster but not in the Panel.
	Orphaned bool `json:"orphaned"`
}

// extensionServers serves GET /api/pelican-k8s/v1/servers: the servers that
// have a problem or that the Panel no longer lists. All others are left out.
func (h *Handler) extensionServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	list, err := h.Store.List(ctx)
	if err != nil {
		h.extensionError(w, err)
		return
	}
	pods, err := h.gamePods(ctx, nil)
	if err != nil {
		h.extensionError(w, err)
		return
	}
	byUUID := map[string]*corev1.Pod{}
	for i := range pods {
		byUUID[pods[i].Labels[v1alpha1.LabelServerUUID]] = &pods[i]
	}
	now := time.Now()
	out := []serverSummary{}
	for i := range list {
		gs := &list[i]
		st, err := settings.Parse(gs.Spec.Panel.Settings)
		if err != nil {
			h.Log.Warn("extension api: unreadable settings", "uuid", gs.Spec.Panel.UUID, "error", err)
			continue
		}
		s := serverSummary{UUID: gs.Spec.Panel.UUID, Name: st.Meta.Name, Orphaned: meta.IsStatusConditionTrue(gs.Status.Conditions, v1alpha1.ConditionOrphaned)}
		if p := problemsOf(gs, st, byUUID[s.UUID], now); len(p) > 0 {
			s.Problem = &p[0]
		}
		if s.Problem != nil || s.Orphaned {
			out = append(out, s)
		}
	}
	slices.SortFunc(out, func(a, b serverSummary) int { return cmp.Compare(a.UUID, b.UUID) })
	writeJSON(w, http.StatusOK, map[string]any{"servers": out})
}

type serverDetail struct {
	UUID         string           `json:"uuid"`
	Class        string           `json:"class"`
	Phase        v1alpha1.Phase   `json:"phase"`
	Node         string           `json:"node"`
	Binding      *serverBinding   `json:"binding"`
	Problems     []problem        `json:"problems"`
	Resources    *serverResources `json:"resources"`
	Pending      []pendingChange  `json:"pending"`
	DiskShrink   string           `json:"disk_shrink_refused"`
	LastExit     *serverExit      `json:"last_exit"`
	LastSnapshot *metav1.Time     `json:"last_snapshot"`
	// SnapshotSchedule is the class's schedule, or "".
	SnapshotSchedule string            `json:"snapshot_schedule"`
	Conditions       []serverCondition `json:"conditions"`
}

// serverBinding is what ties a server to a node: its allocation address.
type serverBinding struct {
	// Kind is shared_address (all servers on the address run on the node that
	// announces it) or node_address (the address belongs to the nodes).
	Kind    string `json:"kind"`
	Address string `json:"address"`
	// Others is how many other servers on a shared address have a game pod.
	Others int `json:"others"`
	// Nodes own a node address.
	Nodes []string `json:"nodes"`
}

// serverResources is what the class makes of the server's Panel limits. A nil
// CPU limit is unlimited. The requests are reserved while the server is on.
type serverResources struct {
	MemoryLimit   int64  `json:"memory_limit_bytes"`
	MemoryRequest int64  `json:"memory_request_bytes"`
	CPULimit      *int64 `json:"cpu_limit_millicores"`
	CPURequest    int64  `json:"cpu_request_millicores"`
	Volume        int64  `json:"volume_bytes"`
}

// pendingChange is saved, but applies only once the server stops.
type pendingChange struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

type serverExit struct {
	Code      int32       `json:"code"`
	OOMKilled bool        `json:"oom_killed"`
	At        metav1.Time `json:"at"`
}

type serverCondition struct {
	Type    string                 `json:"type"`
	Status  metav1.ConditionStatus `json:"status"`
	Reason  string                 `json:"reason"`
	Message string                 `json:"message"`
	Since   metav1.Time            `json:"since"`
}

// extensionServer serves GET /api/pelican-k8s/v1/servers/{uuid}. It answers
// 404 for a server that is not on the cluster.
func (h *Handler) extensionServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uuid := r.PathValue("uuid")
	if !canonicalUUID(uuid) {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	gs, err := h.Store.Get(ctx, uuid)
	if apierrors.IsNotFound(err) {
		writeError(w, http.StatusNotFound, "server not found")
		return
	}
	if err != nil {
		h.extensionError(w, err)
		return
	}
	d, err := h.serverDetail(ctx, gs)
	if err != nil {
		h.extensionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h *Handler) serverDetail(ctx context.Context, gs *v1alpha1.GameServer) (*serverDetail, error) {
	st, err := settings.Parse(gs.Spec.Panel.Settings)
	if err != nil {
		return nil, err
	}
	pod, err := h.Store.Pod(ctx, gs.Spec.Panel.UUID)
	if err != nil {
		return nil, err
	}
	d := &serverDetail{
		UUID:       gs.Spec.Panel.UUID,
		Class:      gs.Spec.ClassName,
		Phase:      gs.Status.Phase,
		Problems:   problemsOf(gs, st, pod, time.Now()),
		Pending:    pendingChanges(gs),
		Conditions: []serverCondition{},
	}
	if pod != nil {
		d.Node = pod.Spec.NodeName
	}
	if e := gs.Status.Process.LastExit; e != nil {
		d.LastExit = &serverExit{Code: e.Code, OOMKilled: e.OOMKilled, At: e.At}
	}
	if s := gs.Status.Snapshot; s != nil {
		d.LastSnapshot = s.LastAt
	}
	for _, c := range gs.Status.Conditions {
		if c.Type == v1alpha1.ConditionDiskShrink && c.Status == metav1.ConditionTrue {
			d.DiskShrink = c.Message
		}
		d.Conditions = append(d.Conditions, serverCondition{Type: c.Type, Status: c.Status, Reason: c.Reason, Message: c.Message, Since: c.LastTransitionTime})
	}
	// Without its class the server has no resources or binding to tell; the
	// problems and conditions say what follows from that.
	cls, err := h.Store.Class(ctx, gs)
	if apierrors.IsNotFound(err) {
		return d, nil
	}
	if err != nil {
		return nil, err
	}
	d.Resources = resourcesOf(st, cls)
	d.SnapshotSchedule = cls.Spec.Storage.SnapshotSchedule
	d.Binding, err = h.bindingOf(ctx, gs, st, cls)
	return d, err
}

// pendingChanges leaves out a recreate for the shared address, which is a
// problem of its own and does not wait for the next stop.
func pendingChanges(gs *v1alpha1.GameServer) []pendingChange {
	out := []pendingChange{}
	for _, t := range []string{v1alpha1.ConditionRecreatePending, v1alpha1.ConditionResizePending} {
		c := meta.FindStatusCondition(gs.Status.Conditions, t)
		if c == nil || c.Status != metav1.ConditionTrue || c.Reason == v1alpha1.ReasonSharedIPNodeMismatch || c.Reason == v1alpha1.ReasonSharedIPPortsOutdated {
			continue
		}
		out = append(out, pendingChange{Reason: c.Reason, Message: c.Message})
	}
	return out
}

func resourcesOf(st *settings.Settings, cls *v1alpha1.GameServerClass) *serverResources {
	res := render.GameResources(st.Build, cls.Spec.Resources)
	volume := render.PVCSize(st.Build, cls.Spec.Storage)
	out := &serverResources{
		MemoryLimit:   res.Limits.Memory().Value(),
		MemoryRequest: res.Requests.Memory().Value(),
		CPURequest:    res.Requests.Cpu().MilliValue(),
		Volume:        volume.Value(),
	}
	if limit, ok := res.Limits[corev1.ResourceCPU]; ok {
		out.CPULimit = milli(limit)
	}
	return out
}

func milli(q resource.Quantity) *int64 {
	v := q.MilliValue()
	return &v
}

// bindingOf uses the operator's own rules for where an address works.
func (h *Handler) bindingOf(ctx context.Context, gs *v1alpha1.GameServer, st *settings.Settings, cls *v1alpha1.GameServerClass) (*serverBinding, error) {
	if !st.HasAllocation() {
		return nil, nil
	}
	b := &serverBinding{Address: st.Allocations.Default.IP, Nodes: []string{}}
	if shared := render.SharedIP(&render.Input{GS: gs, Class: cls, Settings: st}); shared != "" {
		pods, err := h.gamePods(ctx, client.MatchingLabels{v1alpha1.LabelSharedIP: shared})
		if err != nil {
			return nil, err
		}
		b.Kind = "shared_address"
		for i := range pods {
			if pods[i].Labels[v1alpha1.LabelServerUUID] != st.UUID {
				b.Others++
			}
		}
		return b, nil
	}
	if !render.PinsToAllocationNode(cls.Spec.Exposure) {
		return nil, nil
	}
	nodes := &corev1.NodeList{}
	if err := h.Store.Client.List(ctx, nodes); err != nil {
		return nil, err
	}
	owners, _ := render.AllocationNodes(nodes.Items, st.IPs(), cls.Spec.Exposure.Mode)
	if len(owners) == 0 {
		return nil, nil
	}
	b.Kind, b.Nodes = "node_address", owners
	return b, nil
}

// gamePods lists the game pods with the given labels (nil: all).
func (h *Handler) gamePods(ctx context.Context, labels client.MatchingLabels) ([]corev1.Pod, error) {
	match := client.MatchingLabels{v1alpha1.LabelComponent: render.ComponentGame}
	for k, v := range labels {
		match[k] = v
	}
	pods := &corev1.PodList{}
	if err := h.Store.Client.List(ctx, pods, client.InNamespace(h.Store.Namespace), match); err != nil {
		return nil, err
	}
	return pods.Items, nil
}
