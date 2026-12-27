package panelapi

import (
	"cmp"
	"net/http"
	"slices"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
)

type topology struct {
	Nodes   []topologyNode   `json:"nodes"`
	Servers []topologyServer `json:"servers"`
}

type topologyNode struct {
	Name string `json:"name"`
	// Ready is the node's Ready condition; Schedulable is false on a cordoned node.
	Ready       bool `json:"ready"`
	Schedulable bool `json:"schedulable"`
	// MemoryBytes is what the node has for pods, those of other workloads included.
	MemoryBytes int64 `json:"memory_bytes"`
}

type topologyServer struct {
	UUID string `json:"uuid"`
	// Name is the server's name when the gateway last synced it. The Panel may
	// no longer list the server.
	Name string `json:"name"`
	// State is offline, starting, running or stopping.
	State string `json:"state"`
	// Agent and Game are null while the server has no such pod.
	Agent *topologyPod `json:"agent"`
	Game  *topologyPod `json:"game"`
}

type topologyPod struct {
	// Node is empty until the scheduler has placed the pod.
	Node string `json:"node"`
	// Ready, Reason and Message are the GameServer's AgentReady or GamePodReady condition.
	Ready   bool   `json:"ready"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	// MemoryBytes is what the pod reserves on its node.
	MemoryBytes int64 `json:"memory_bytes"`
}

// extensionTopology serves GET /api/pelican-k8s/v1/topology: the Kubernetes
// nodes and on which of them each server's agent pod and game pod run.
func (h *Handler) extensionTopology(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	nodes := &corev1.NodeList{}
	if err := h.Store.Client.List(ctx, nodes); err != nil {
		h.extensionError(w, err)
		return
	}
	servers, err := h.Store.List(ctx)
	if err != nil {
		h.extensionError(w, err)
		return
	}
	pods := &corev1.PodList{}
	if err := h.Store.Client.List(ctx, pods, client.InNamespace(h.Store.Namespace), client.HasLabels{v1alpha1.LabelServerUUID, v1alpha1.LabelComponent}); err != nil {
		h.extensionError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, newTopology(nodes.Items, servers, pods.Items))
}

// newTopology joins the three lists. Nodes are ordered by name and servers by
// UUID, so that the same cluster always gives the same answer.
func newTopology(nodes []corev1.Node, servers []v1alpha1.GameServer, pods []corev1.Pod) topology {
	t := topology{Nodes: make([]topologyNode, 0, len(nodes)), Servers: make([]topologyServer, 0, len(servers))}
	for i := range nodes {
		n := &nodes[i]
		t.Nodes = append(t.Nodes, topologyNode{
			Name:        n.Name,
			Ready:       nodeReady(n),
			Schedulable: !n.Spec.Unschedulable,
			MemoryBytes: n.Status.Allocatable.Memory().Value(),
		})
	}
	type key struct{ uuid, component string }
	byServer := make(map[key]*corev1.Pod, len(pods))
	for i := range pods {
		l := pods[i].Labels
		byServer[key{l[v1alpha1.LabelServerUUID], l[v1alpha1.LabelComponent]}] = &pods[i]
	}
	for i := range servers {
		gs := &servers[i]
		uuid := gs.Spec.Panel.UUID
		t.Servers = append(t.Servers, topologyServer{
			UUID:  uuid,
			Name:  gs.Annotations[v1alpha1.AnnotationPanelName],
			State: cmp.Or(gs.Status.Process.State, v1alpha1.ProcessOffline),
			Agent: newTopologyPod(byServer[key{uuid, render.ComponentAgent}], gs.Status.Conditions, v1alpha1.ConditionAgentReady),
			Game:  newTopologyPod(byServer[key{uuid, render.ComponentGame}], gs.Status.Conditions, v1alpha1.ConditionGamePodReady),
		})
	}
	slices.SortFunc(t.Nodes, func(a, b topologyNode) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortFunc(t.Servers, func(a, b topologyServer) int { return cmp.Compare(a.UUID, b.UUID) })
	return t
}

func newTopologyPod(pod *corev1.Pod, conditions []metav1.Condition, ready string) *topologyPod {
	if pod == nil {
		return nil
	}
	p := &topologyPod{Node: pod.Spec.NodeName}
	for i := range pod.Spec.Containers {
		p.MemoryBytes += pod.Spec.Containers[i].Resources.Requests.Memory().Value()
	}
	if c := meta.FindStatusCondition(conditions, ready); c != nil {
		p.Ready = c.Status == metav1.ConditionTrue
		p.Reason = c.Reason
		p.Message = c.Message
	}
	return p
}
