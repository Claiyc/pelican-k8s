package controller

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
)

// placeSharedIP places a game pod that shares its LoadBalancer address under
// externalTrafficPolicy Local (ARCHITECTURE.md 9.3). The address is announced
// from one node and only pods there receive traffic, so all game pods on it
// gather on one node. It sets In.SharedIPNode, the node of the other pods,
// which a new game pod is pinned to, and s.sharedIPElsewhere when the
// server's running game pod is off the node they gather on (relabelled in
// place, or placed before the others). Without other pods, a game pod that has
// to join its busy agent is pinned to the agent's node instead of requiring the
// agent by pod affinity: the scheduler lets the first pod of a group through
// only if it matches all its own required terms. It sets s.sharedIPPortsStale when the
// game pod declares none of the named ports the Service targets.
func (r *GameServerReconciler) placeSharedIP(s *scope) error {
	s.in.SharedIPNode, s.sharedIPElsewhere, s.sharedIPPortsStale = "", "", false
	shared := render.SharedIP(s.in)
	if shared == "" {
		return nil
	}
	s.sharedIPPortsStale = s.pod != nil && s.pod.DeletionTimestamp.IsZero() && !render.DeclaresGamePort(s.in, s.pod)
	pods := &corev1.PodList{}
	if err := r.List(s.ctx, pods, client.InNamespace(s.gs.Namespace),
		client.MatchingLabels{v1alpha1.LabelSharedIP: shared, v1alpha1.LabelComponent: render.ComponentGame}); err != nil {
		return err
	}
	all, ready, err := r.onReadyNodes(s, pods.Items)
	if err != nil {
		return err
	}
	var others []corev1.Pod
	for _, p := range all {
		if p.Labels[v1alpha1.LabelServerUUID] != s.in.UUID() {
			others = append(others, p)
		}
	}
	s.in.SharedIPNode = gatherNode(others)
	if s.in.SharedIPNode == "" && s.in.GameAffinity == render.GameAffinityRequired {
		s.in.SharedIPNode, s.in.GameAffinity = s.agentPod.Spec.NodeName, render.GameAffinityNone
	}
	if pod := s.pod; pod != nil && ready[pod.Spec.NodeName] && pod.DeletionTimestamp.IsZero() {
		if n := gatherNode(all); n != "" && n != pod.Spec.NodeName {
			s.sharedIPElsewhere = n
		}
	}
	return nil
}

// onReadyNodes keeps the pods on Ready nodes and reports the readiness of
// each node it looked up. Pods on a NotReady node do not count: the address
// moves to a node with ready endpoints, and the pods there must not follow
// the lost ones.
func (r *GameServerReconciler) onReadyNodes(s *scope, pods []corev1.Pod) ([]corev1.Pod, map[string]bool, error) {
	ready := map[string]bool{}
	var out []corev1.Pod
	for _, p := range pods {
		n := p.Spec.NodeName
		if n == "" {
			continue
		}
		if _, ok := ready[n]; !ok {
			node := &corev1.Node{}
			err := r.Get(s.ctx, types.NamespacedName{Name: n}, node)
			if err != nil && !apierrors.IsNotFound(err) {
				return nil, nil, err
			}
			ready[n] = err == nil && nodeReady(node)
		}
		if ready[n] {
			out = append(out, p)
		}
	}
	return out, ready, nil
}

// gatherNode picks the node that runs most of the given pods, a tie going to
// the node of the oldest pod. Every server on an address computes the same
// node, so only the pods elsewhere move.
func gatherNode(pods []corev1.Pod) string {
	count := map[string]int{}
	oldest := map[string]*corev1.Pod{}
	for i := range pods {
		p := &pods[i]
		n := p.Spec.NodeName
		if n == "" || !p.DeletionTimestamp.IsZero() {
			continue
		}
		count[n]++
		if o := oldest[n]; o == nil || olderPod(p, o) {
			oldest[n] = p
		}
	}
	best := ""
	for n, c := range count {
		if best == "" || c > count[best] || c == count[best] && olderPod(oldest[n], oldest[best]) {
			best = n
		}
	}
	return best
}

func olderPod(a, b *corev1.Pod) bool {
	if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
		return a.CreationTimestamp.Before(&b.CreationTimestamp)
	}
	return a.Name < b.Name
}

// stopToRecreate stops a running process so a game pod that receives no
// traffic through its shared address can be recreated, on the node of the
// other pods sharing it and with the ports its Service targets; the fresh-pod
// rule starts it again. The pod gets no traffic as it is, so the restart costs
// the players little.
func (r *GameServerReconciler) stopToRecreate(s *scope, event, note string) error {
	if s.agent == nil {
		return nil
	}
	st, err := r.serverState(s)
	if err != nil {
		return err
	}
	s.requeue = requeueFast
	if st.State != v1alpha1.ProcessRunning && st.State != v1alpha1.ProcessStarting {
		return nil
	}
	r.event(s, corev1.EventTypeNormal, event, "stopping the server: %s", note)
	if err := r.power(s, "stop"); err != nil {
		return fmt.Errorf("stop to recreate: %w", err)
	}
	return nil
}

// replaceStaleSharedIPPin replaces a pending game pod pinned to a node the
// other servers on its address have left, so the new one follows them, or to
// its agent's node once the agent's work has ended or others are on the address.
func (r *GameServerReconciler) replaceStaleSharedIPPin(s *scope) error {
	game := s.pod
	if game == nil || !game.DeletionTimestamp.IsZero() || game.Spec.NodeName != "" ||
		render.SharedIP(s.in) == "" || pinnedNode(game) == s.in.SharedIPNode {
		return nil
	}
	r.event(s, corev1.EventTypeNormal, "Replace", "replacing pending game pod %s: its node affinity is out of date", game.Name)
	if err := r.deletePod(s, game); err != nil {
		return err
	}
	s.pod = nil
	return nil
}
