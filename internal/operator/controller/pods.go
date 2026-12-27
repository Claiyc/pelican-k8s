package controller

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/agentclient"
	"github.com/Claiyc/pelican-k8s/internal/operator/names"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
	"github.com/Claiyc/pelican-k8s/internal/pki"
)

// loadPods reads the agent pod and the game pod.
func (r *GameServerReconciler) loadPods(s *scope) error {
	uuid := s.in.UUID()
	agent, err := r.getPod(s, names.AgentPod(uuid))
	if err != nil {
		return err
	}
	game, err := r.getPod(s, names.Pod(uuid))
	if err != nil {
		return err
	}
	s.agentPod, s.pod = agent, game
	s.gameAbsent = game == nil
	return nil
}

// migrateLegacy moves a server off the 1.x layout, a game pod with the agent
// as a sidecar, and reports whether the server has neither such a pod nor its
// StatefulSet any more. The rest of the reconcile waits until both are gone, so that its NetworkPolicy
// still admits the kubelet's preStop call and no agent pod opens the volume
// next to the 1.x agent. Before deleting the pod it sets the desired power
// state to what the process does, and it deletes the 1.x StatefulSet while
// keeping its pod, so the pod is not recreated and the 2.0 StatefulSet gets
// its own serviceName. The StatefulSet goes in every case, also when its pod
// is already gone or terminating.
func (r *GameServerReconciler) migrateLegacy(s *scope) (bool, error) {
	uuid := s.in.UUID()
	pod, err := r.getPod(s, names.Pod(uuid))
	if err != nil {
		return false, err
	}
	legacy := pod != nil && legacyPod(pod)
	live := legacy && pod.DeletionTimestamp.IsZero()
	if live {
		if err := r.adoptLegacyPower(s); err != nil {
			return false, err
		}
	}
	stsLeft, err := r.deleteLegacyStatefulSet(s)
	if err != nil {
		return false, err
	}
	if !legacy && !stsLeft {
		return true, nil
	}
	s.requeue = requeueFast
	if live {
		r.event(s, corev1.EventTypeNormal, "LegacyPodDeleted", "deleting pod %s of the single-pod layout", pod.Name)
		if err := r.Delete(s.ctx, pod); err != nil && !apierrors.IsNotFound(err) {
			return false, err
		}
	}
	return false, nil
}

// deleteLegacyStatefulSet deletes the server's StatefulSet if it is the 1.x
// one, told apart by its serviceName, leaves its pod to the caller, and
// reports whether the StatefulSet is still there.
func (r *GameServerReconciler) deleteLegacyStatefulSet(s *scope) (bool, error) {
	uuid := s.in.UUID()
	sts := &appsv1.StatefulSet{}
	err := r.Get(s.ctx, types.NamespacedName{Namespace: s.gs.Namespace, Name: names.StatefulSet(uuid)}, sts)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if sts.Spec.ServiceName != names.AgentService(uuid) {
		return false, nil
	}
	if !sts.DeletionTimestamp.IsZero() {
		return true, nil
	}
	err = r.Delete(s.ctx, sts, client.PropagationPolicy(metav1.DeletePropagationOrphan))
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	return err == nil, err
}

// adoptLegacyPower sets spec.power.desired from the 1.x process state, so a
// server keeps doing what the Panel shows across the upgrade. A power action
// not yet acted on (its generation unobserved) is newer and is left alone.
func (r *GameServerReconciler) adoptLegacyPower(s *scope) error {
	if s.gs.Spec.Power.Generation != s.gs.Status.Power.ObservedGeneration {
		return nil
	}
	var want v1alpha1.PowerState
	switch s.gs.Status.Process.State {
	case v1alpha1.ProcessRunning, v1alpha1.ProcessStarting:
		want = v1alpha1.PowerRunning
	case v1alpha1.ProcessOffline, v1alpha1.ProcessStopping:
		want = v1alpha1.PowerStopped
	default:
		return nil
	}
	if s.gs.Spec.Power.Desired == want {
		return nil
	}
	patch := client.MergeFromWithOptions(s.gs.DeepCopy(), client.MergeFromWithOptimisticLock{})
	s.gs.Spec.Power.Desired = want
	if err := r.Patch(s.ctx, s.gs, patch); err != nil {
		return err
	}
	r.event(s, corev1.EventTypeNormal, "LegacyPowerAdopted", "desired power state set to %s, as the 1.x process was %s", want, s.gs.Status.Process.State)
	return nil
}

func (r *GameServerReconciler) getPod(s *scope, name string) (*corev1.Pod, error) {
	pod := &corev1.Pod{}
	err := r.Get(s.ctx, types.NamespacedName{Namespace: s.gs.Namespace, Name: name}, pod)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return pod, nil
}

// legacyPod reports a pod of the single-pod layout (1.x): the agent ran as an
// init container sidecar of the game pod.
func legacyPod(pod *corev1.Pod) bool {
	for _, c := range pod.Spec.InitContainers {
		if c.Name == render.AgentContainer {
			return true
		}
	}
	return false
}

// sftpIdleAfter is how long after the last relayed SFTP data the agent counts
// as idle.
const sftpIdleAfter = time.Minute

// place pins the agent pod to the game pod's node while a game pod has one and
// is not going (ARCHITECTURE.md 7.7). Without a game pod the agent may run
// anywhere; the StatefulSet is OnDelete, so the change leaves a running agent
// pod alone.
func (r *GameServerReconciler) place(s *scope) {
	s.in.AgentNode = ""
	if s.pod != nil && s.pod.DeletionTimestamp.IsZero() {
		s.in.AgentNode = s.pod.Spec.NodeName
	}
}

// placeGame picks the game pod's affinity toward the agent pod: required while
// the agent has in-flight work, so the work is not broken by a move, preferred
// or none otherwise as the class says.
func (r *GameServerReconciler) placeGame(s *scope) {
	s.work = r.agentWork(s)
	switch {
	case len(s.work) > 0:
		s.in.GameAffinity = render.GameAffinityRequired
	case s.class.Spec.Scheduling.PrefersAgentNode():
		s.in.GameAffinity = render.GameAffinityPreferred
	default:
		s.in.GameAffinity = render.GameAffinityNone
	}
}

// agentWork lists the in-flight work a move of the agent pod would break. An
// agent pod without a node, or one already going, has none.
func (r *GameServerReconciler) agentWork(s *scope) []string {
	pod, gs := s.agentPod, s.gs
	if pod == nil || pod.Spec.NodeName == "" || !pod.DeletionTimestamp.IsZero() {
		return nil
	}
	var work []string
	if len(gs.Status.Backups.Live(render.AgentInstance(pod))) > 0 {
		work = append(work, "backup")
	}
	if gs.Spec.Install.Generation > gs.Status.Install.ObservedGeneration && gs.Status.Install.Result != v1alpha1.InstallFailed {
		work = append(work, "install")
	}
	if at := gs.Status.Agent.SftpActiveAt; at != nil && s.now.Sub(at.Time) < sftpIdleAfter {
		work = append(work, "sftp")
	}
	if s.agent != nil {
		act, err := s.agent.Activity(s.ctx)
		switch {
		case err != nil:
			// Unknown work is treated as work: a move is only ever delayed.
			work = append(work, "unknown")
		case act.Busy && len(act.Reasons) == 0:
			work = append(work, "agent")
		case act.Busy:
			work = append(work, act.Reasons...)
		}
	}
	return work
}

// relocate moves the agent pod to the game pod's node and replaces pending
// pods whose placement no longer applies (ARCHITECTURE.md 7.7).
func (r *GameServerReconciler) relocate(s *scope) error {
	if err := r.replaceStaleAgentRequirement(s); err != nil {
		return err
	}
	if err := r.replaceStaleSharedIPPin(s); err != nil {
		return err
	}

	// The game pod's node, unless the game pod went in this reconcile.
	node := ""
	if s.pod != nil && s.pod.DeletionTimestamp.IsZero() {
		node = s.pod.Spec.NodeName
	}
	agent := s.agentPod
	if agent == nil || !agent.DeletionTimestamp.IsZero() {
		if node == "" {
			r.setCondition(s, v1alpha1.ConditionAgentRelocating, metav1.ConditionFalse, "NoGamePod", "")
		}
		return nil
	}
	if agent.Spec.NodeName == "" {
		return r.replaceStaleAgentPin(s, node)
	}
	switch {
	case node == "":
		r.setCondition(s, v1alpha1.ConditionAgentRelocating, metav1.ConditionFalse, "NoGamePod", "")
	case agent.Spec.NodeName == node:
		r.setCondition(s, v1alpha1.ConditionAgentRelocating, metav1.ConditionFalse, "SameNode", "")
	case len(s.work) > 0:
		r.setCondition(s, v1alpha1.ConditionAgentRelocating, metav1.ConditionTrue, "WaitingForWork",
			fmt.Sprintf("the agent pod moves from %s to %s once its in-flight work ends (%s)", agent.Spec.NodeName, node, strings.Join(s.work, ", ")))
		s.requeue = requeueFast
	default:
		r.setCondition(s, v1alpha1.ConditionAgentRelocating, metav1.ConditionTrue, "Relocating",
			fmt.Sprintf("moving the agent pod from %s to %s", agent.Spec.NodeName, node))
		r.event(s, corev1.EventTypeNormal, "AgentRelocating", "deleting agent pod %s on %s to move it to the game pod's node %s", agent.Name, agent.Spec.NodeName, node)
		if err := r.deletePod(s, agent); err != nil {
			return err
		}
		s.agentPod, s.agent = nil, nil
	}
	return nil
}

// replaceStaleAgentRequirement replaces a pending game pod that requires its
// agent's node although it no longer has to join the agent pod.
func (r *GameServerReconciler) replaceStaleAgentRequirement(s *scope) error {
	game := s.pod
	if game == nil || !game.DeletionTimestamp.IsZero() || game.Spec.NodeName != "" ||
		!requiresAgentNode(game) || s.in.GameAffinity == render.GameAffinityRequired {
		return nil
	}
	r.event(s, corev1.EventTypeNormal, "Replace", "replacing pending game pod %s: it no longer has to join its agent pod", game.Name)
	if err := r.deletePod(s, game); err != nil {
		return err
	}
	s.pod = nil
	return nil
}

// replaceStaleAgentPin replaces a pending agent pod that is bound to another
// node than the game pod's, or to none while it should follow the game pod. A
// pending agent pod holds no work.
func (r *GameServerReconciler) replaceStaleAgentPin(s *scope, node string) error {
	agent := s.agentPod
	if pinnedNode(agent) != node {
		r.event(s, corev1.EventTypeNormal, "Replace", "replacing pending agent pod %s: its node affinity is out of date", agent.Name)
		if err := r.deletePod(s, agent); err != nil {
			return err
		}
		s.agentPod, s.agent = nil, nil
	}
	if node == "" {
		r.setCondition(s, v1alpha1.ConditionAgentRelocating, metav1.ConditionFalse, "NoGamePod", "")
	}
	return nil
}

func (r *GameServerReconciler) deletePod(s *scope, pod *corev1.Pod) error {
	if err := r.Delete(s.ctx, pod); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	s.requeue = requeueFast
	return nil
}

// requiresAgentNode reports a pod with a required pod affinity toward its
// agent pod. A shared-IP term (toward other game pods) does not count.
func requiresAgentNode(pod *corev1.Pod) bool {
	a := pod.Spec.Affinity
	if a == nil || a.PodAffinity == nil {
		return false
	}
	for _, t := range a.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution {
		if t.LabelSelector != nil && t.LabelSelector.MatchLabels[v1alpha1.LabelComponent] == render.ComponentAgent {
			return true
		}
	}
	return false
}

// pinnedNode returns the node a pod's required node affinity names, if it
// names exactly one by name.
func pinnedNode(pod *corev1.Pod) string {
	a := pod.Spec.Affinity
	if a == nil || a.NodeAffinity == nil || a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		return ""
	}
	for _, t := range a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms {
		for _, m := range t.MatchFields {
			if m.Key == "metadata.name" && m.Operator == corev1.NodeSelectorOpIn && len(m.Values) == 1 {
				return m.Values[0]
			}
		}
	}
	return ""
}

// ensureAgentStatefulSet applies the agent StatefulSet: one replica from the
// creation of the GameServer to its deletion, none for a suspended server
// whose class scales it to zero once its game pod is gone.
func (r *GameServerReconciler) ensureAgentStatefulSet(s *scope) error {
	agent := render.AgentStatefulSet(s.in)
	if s.settings.Suspended && s.class.Spec.SuspendScalesToZero && s.pod == nil {
		agent.Spec.Replicas = new(int32)
	}
	if err := r.applyStatefulSet(s, agent); err != nil {
		return err
	}
	s.gs.Status.Agent.TemplateHash = agent.Spec.Template.Annotations[render.AnnotationTemplateHash]
	return nil
}

// ensureGameStatefulSet applies the game StatefulSet (ARCHITECTURE.md 7.6
// "Workloads"). Its template is rendered from the current spec and class on
// every reconcile, so a new game pod always gets the current image, limits,
// ports and placement.
func (r *GameServerReconciler) ensureGameStatefulSet(s *scope) error {
	game := render.GameStatefulSet(s.in)
	replicas, err := r.gameReplicas(s)
	if err != nil {
		return err
	}
	game.Spec.Replicas = &replicas
	if err := r.applyStatefulSet(s, game); err != nil {
		return err
	}
	s.gs.Status.TemplateHash = game.Spec.Template.Annotations[render.AnnotationTemplateHash]
	s.gs.Status.PodImage = s.in.Image
	return nil
}

// gameReplicas is 1 while the server should run, and after that until its
// process is offline: a game pod goes only once nothing runs in it.
func (r *GameServerReconciler) gameReplicas(s *scope) (int32, error) {
	if s.gs.Spec.Power.Desired == v1alpha1.PowerRunning && !s.settings.Suspended {
		return 1, nil
	}
	if s.pod == nil {
		return 0, nil
	}
	if !s.pod.DeletionTimestamp.IsZero() {
		// Already going; scaling down only keeps the StatefulSet from
		// recreating it.
		return 0, nil
	}
	if killPending(s.gs) {
		// A kill takes the pod with it (killGamePod); it is not recreated.
		return 0, nil
	}
	if s.transportChanged {
		// The agent cannot be asked; the shim stops the process when the pod
		// goes (ARCHITECTURE.md 12.6).
		return 0, nil
	}
	if s.agent == nil {
		// Without the agent nothing tells whether the process still runs.
		return 1, nil
	}
	if !gameContainerStarted(s.pod) {
		return 0, nil
	}
	st, err := r.serverState(s)
	if err != nil {
		return 0, err
	}
	if st.State != v1alpha1.ProcessOffline {
		return 1, nil
	}
	return 0, nil
}

func (r *GameServerReconciler) applyStatefulSet(s *scope, desired *appsv1.StatefulSet) error {
	existing := &appsv1.StatefulSet{}
	err := r.Get(s.ctx, client.ObjectKeyFromObject(desired), existing)
	if apierrors.IsNotFound(err) {
		if err := controllerutil.SetControllerReference(s.gs, desired, r.Scheme()); err != nil {
			return err
		}
		if err := client.IgnoreAlreadyExists(r.Create(s.ctx, desired)); err != nil {
			return err
		}
		s.requeue = requeueFast
		return nil
	}
	if err != nil {
		return err
	}
	if render.Hash(existing.Spec.Template) == render.Hash(desired.Spec.Template) && ptrEq(existing.Spec.Replicas, desired.Spec.Replicas) {
		return nil
	}
	patch := client.MergeFrom(existing.DeepCopy())
	existing.Spec.Template = desired.Spec.Template
	existing.Spec.Replicas = desired.Spec.Replicas
	existing.Labels = desired.Labels
	return r.Patch(s.ctx, existing, patch)
}

func ptrEq(a, b *int32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// reconcilePods handles both pods: agent readiness, node loss, in-place
// resize, exit relay and recreates (ARCHITECTURE.md 7.6 "Resources").
func (r *GameServerReconciler) reconcilePods(s *scope) error {
	gs := s.gs
	agentPod, game := s.agentPod, s.pod
	restart := gs.Spec.Power.RestartRequest > gs.Status.Power.ObservedRestartRequest
	agentOutdated := agentPod != nil && agentPod.Annotations[render.AnnotationTemplateHash] != gs.Status.Agent.TemplateHash
	gameOutdated := game != nil && game.Annotations[render.AnnotationTemplateHash] != gs.Status.TemplateHash

	lost := false
	if err := r.reconcileAgentPod(s, &lost); err != nil {
		return err
	}
	r.placeGame(s)
	if err := r.placeSharedIP(s); err != nil {
		return err
	}
	if err := r.ensureGameStatefulSet(s); err != nil {
		return err
	}
	resizeRecreate := false
	if err := r.reconcileGamePod(s, &lost, &resizeRecreate); err != nil {
		return err
	}
	if lost {
		r.setCondition(s, v1alpha1.ConditionNodeLost, metav1.ConditionTrue, "NodeNotReady", "a pod is terminating on a NotReady node")
	} else {
		r.setCondition(s, v1alpha1.ConditionNodeLost, metav1.ConditionFalse, "NodeReady", "")
	}

	switch {
	case s.transportChanged:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, reasonTransportChanged, "the tls setting changed; a running process is stopped and both pods are recreated")
		return r.replaceForTransport(s)
	case restart:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, "RestartRequested", "restart requested; the pods are recreated once the process is offline and the agent has no in-flight work")
	case s.sharedIPElsewhere != "":
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, v1alpha1.ReasonSharedIPNodeMismatch,
			fmt.Sprintf("the other servers on this LoadBalancer address run on %s, where it is announced; the server is stopped and its game pod recreated there", s.sharedIPElsewhere))
		if err := r.stopToRecreate(s, "SharedIPMove", fmt.Sprintf("its game pod moves to %s, where the other servers on its address run", s.sharedIPElsewhere)); err != nil {
			return err
		}
	case s.sharedIPPortsStale:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, v1alpha1.ReasonSharedIPPortsOutdated,
			"the game pod predates the named ports its shared LoadBalancer Service targets and receives no traffic; the server is stopped and its game pod recreated")
		if err := r.stopToRecreate(s, "SharedIPPorts", "its game pod predates the named ports its shared address targets"); err != nil {
			return err
		}
	// After the shared-address cases: those stop the process themselves, and
	// the game pod they recreate carries the new resources too.
	case resizeRecreate:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, "ResizeNeedsRecreate", "resources cannot be applied in place; the game pod is recreated once the process is offline")
	case gameOutdated:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, "TemplateChanged", "game pod template changed; the game pod is recreated once the process is offline")
	case agentOutdated:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, "AgentTemplateChanged", "agent pod template changed; the agent pod is recreated once the process is offline and the agent has no in-flight work")
	default:
		r.setCondition(s, v1alpha1.ConditionRecreatePending, metav1.ConditionFalse, "UpToDate", "")
		return r.relocate(s)
	}
	if err := r.recreate(s, restart, agentOutdated, gameOutdated || resizeRecreate || s.sharedIPElsewhere != "" || s.sharedIPPortsStale); err != nil {
		return err
	}
	return r.relocate(s)
}

// reconcileAgentPod tracks the agent pod and connects to its agent once ready.
func (r *GameServerReconciler) reconcileAgentPod(s *scope, lost *bool) error {
	pod := s.agentPod
	if pod == nil {
		r.setCondition(s, v1alpha1.ConditionAgentReady, metav1.ConditionFalse, "NoPod", "agent pod does not exist yet")
		s.gs.Status.Agent.PodUID = ""
		s.requeue = requeueFast
		return nil
	}
	if pod.Spec.NodeName != "" {
		s.gs.Status.Agent.Node = pod.Spec.NodeName
	}
	if !pod.DeletionTimestamp.IsZero() {
		r.setCondition(s, v1alpha1.ConditionAgentReady, metav1.ConditionFalse, "Terminating", "agent pod is terminating")
		return r.fence(s, pod, lost)
	}
	if render.PodTLS(pod, s.in.UUID()) != r.tls() {
		s.transportChanged = true
		r.setCondition(s, v1alpha1.ConditionAgentReady, metav1.ConditionFalse, reasonTransportChanged, "the agent pod was created for the other tls setting and is being replaced")
		s.requeue = requeueFast
		return nil
	}
	ready, ip := agentReady(pod)
	if !ready {
		r.setCondition(s, v1alpha1.ConditionAgentReady, metav1.ConditionFalse, "Starting", "agent container is not ready")
		s.requeue = requeueFast
		return nil
	}
	token, err := r.agentToken(s)
	if err != nil {
		return err
	}
	s.agent = r.newAgent(r.agentBase(ip, s.in.UUID(), s.gs.Namespace), token)
	r.setCondition(s, v1alpha1.ConditionAgentReady, metav1.ConditionTrue, "Ready", "")
	return nil
}

// reconcileGamePod tracks the game pod: GamePodReady, node loss, in-place
// resize and the relay of game container terminations.
func (r *GameServerReconciler) reconcileGamePod(s *scope, lost, resizeRecreate *bool) error {
	pod := s.pod
	if pod == nil {
		if s.gs.Spec.Power.Desired == v1alpha1.PowerRunning && !s.settings.Suspended {
			r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, "NoPod", "game pod does not exist yet")
			r.announceStart(s)
			s.requeue = requeueFast
		} else {
			r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, "NotRequested", "the server is stopped")
		}
		return nil
	}
	if pod.Spec.NodeName != "" {
		s.gs.Status.Game.Node = pod.Spec.NodeName
	}
	if !pod.DeletionTimestamp.IsZero() {
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, "Terminating", "game pod is terminating")
		return r.fence(s, pod, lost)
	}
	if err := r.labelSharedIP(s, pod); err != nil {
		return err
	}
	// Always run the resize phase: it owns the ResizePending condition and the
	// in-place resize, whether or not a recreate is already pending.
	*resizeRecreate = r.reconcileResize(s, pod)

	switch {
	case unschedulable(pod) != "":
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, v1alpha1.ReasonUnschedulable, truncate(unschedulable(pod)))
		s.requeue = requeueFast
	case waitingForVolume(pod):
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, v1alpha1.ReasonWaitingForVolume, "waiting for the volume to attach and mount on "+pod.Spec.NodeName)
		s.requeue = requeueFast
	case s.agent == nil:
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, "AgentNotReady", "waiting for the agent")
	case imagePullFailure(pod) != "":
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, v1alpha1.ReasonImagePullFailed, truncate(imagePullFailure(pod)))
		s.requeue = requeueFast
	case !gameContainerRunning(pod):
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, v1alpha1.ReasonStarting, "game container is not running yet")
		s.requeue = requeueFast
	default:
		if err := r.checkShim(s, pod); err != nil {
			return err
		}
	}
	if s.agent == nil {
		return nil
	}
	r.announceStart(s)
	return r.relayTermination(s, pod)
}

// checkShim asks the agent for the shim of the running game container and sets
// GamePodReady once it is attached.
func (r *GameServerReconciler) checkShim(s *scope, pod *corev1.Pod) error {
	shim, err := s.agent.Shim(s.ctx)
	if err != nil {
		return fmt.Errorf("shim status: %w", err)
	}
	s.shim = shim
	if shim.Attached && shim.PodUID == string(pod.UID) {
		r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionTrue, "Ready", "")
		return nil
	}
	r.setCondition(s, v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, v1alpha1.ReasonShimNotAttached, "waiting for the shim to connect to the agent")
	s.requeue = requeueFast
	return nil
}

// announceStart tells the console what a start is waiting for while the game
// pod is not up yet: until the shim runs the process the agent has nothing to
// print and the Panel shows the server as offline. Each step is printed once,
// when GamePodReady moves to it. An agent that cannot be told is skipped; the
// condition carries the same text.
func (r *GameServerReconciler) announceStart(s *scope) {
	if s.agent == nil || s.gs.Spec.Power.Desired != v1alpha1.PowerRunning || s.settings.Suspended {
		return
	}
	cur := meta.FindStatusCondition(s.gs.Status.Conditions, v1alpha1.ConditionGamePodReady)
	if cur == nil || cur.Status == metav1.ConditionTrue {
		return
	}
	if s.orig != nil {
		if old := meta.FindStatusCondition(s.orig.Status.Conditions, v1alpha1.ConditionGamePodReady); old != nil && old.Reason == cur.Reason {
			return
		}
	}
	var msg string
	switch cur.Reason {
	case "NoPod":
		msg = "Creating the game pod..."
	case v1alpha1.ReasonUnschedulable:
		msg = "The game pod cannot be scheduled yet: " + cur.Message
	case v1alpha1.ReasonWaitingForVolume:
		msg = "Waiting for the volume to attach and mount..."
	case v1alpha1.ReasonStarting:
		// A pod kubelet has not taken up yet also reads Starting; its volume
		// comes first and has its own line.
		if s.pod == nil || !sandboxReady(s.pod) {
			return
		}
		msg = "Pulling the image and starting the game container..."
	case v1alpha1.ReasonImagePullFailed:
		msg = "The image cannot be pulled, trying again: " + cur.Message
	default:
		return
	}
	_ = s.agent.Notice(s.ctx, msg)
}

// labelSharedIP keeps the game pod's shared-IP label in step with the
// exposure Service's selector (ARCHITECTURE.md 9.3). The label changes in
// place, so a pod from before a class or allocation change keeps its traffic
// until it is recreated.
func (r *GameServerReconciler) labelSharedIP(s *scope, pod *corev1.Pod) error {
	want := render.SharedIP(s.in)
	if pod.Labels[v1alpha1.LabelSharedIP] == want {
		return nil
	}
	patch := client.MergeFrom(pod.DeepCopy())
	if want == "" {
		delete(pod.Labels, v1alpha1.LabelSharedIP)
	} else {
		if pod.Labels == nil {
			pod.Labels = map[string]string{}
		}
		pod.Labels[v1alpha1.LabelSharedIP] = want
	}
	return client.IgnoreNotFound(r.Patch(s.ctx, pod, patch))
}

// fence force-deletes a pod that is terminating on a node that has been
// NotReady for longer than the class allows.
func (r *GameServerReconciler) fence(s *scope, pod *corev1.Pod, lost *bool) error {
	s.requeue = requeueFast
	fd := s.class.Spec.Failover.ForceDeleteAfter
	if fd == nil || fd.Duration <= 0 || pod.Spec.NodeName == "" {
		return nil
	}
	node := &corev1.Node{}
	if err := r.Get(s.ctx, types.NamespacedName{Name: pod.Spec.NodeName}, node); err != nil {
		return client.IgnoreNotFound(err)
	}
	if nodeReady(node) {
		return nil
	}
	*lost = true
	if s.now.Sub(pod.DeletionTimestamp.Time) <= fd.Duration {
		return nil
	}
	r.event(s, corev1.EventTypeWarning, "ForceDelete", "force-deleting pod %s stuck on NotReady node %s", pod.Name, pod.Spec.NodeName)
	grace := int64(0)
	if err := r.Delete(s.ctx, pod, &client.DeleteOptions{GracePeriodSeconds: &grace}); err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return nil
}

// recreate applies a pending recreate. A pod is deleted once the process is
// offline, the agent pod only once the agent also has no in-flight work
// (section 7.7); a pod that cannot hold the process (a game pod whose
// container never started, an agent pod that never became ready) is replaced
// at once. A restart request is acknowledged once both pods are gone.
func (r *GameServerReconciler) recreate(s *scope, restart, agent, game bool) error {
	offline := false
	if s.agent != nil {
		st, err := r.serverState(s)
		if err != nil {
			return err
		}
		offline = st.State == v1alpha1.ProcessOffline
	}
	gameDone, agentDone := s.pod == nil || !s.pod.DeletionTimestamp.IsZero(), s.agentPod == nil || !s.agentPod.DeletionTimestamp.IsZero()
	if (game || restart) && !gameDone && (offline || !gameContainerStarted(s.pod)) {
		if err := r.deleteForRecreate(s, s.pod, "game"); err != nil {
			return err
		}
		s.pod, gameDone = nil, true
	}
	if (agent || restart) && !agentDone {
		ready, _ := agentReady(s.agentPod)
		switch {
		case offline && len(s.work) > 0:
			s.requeue = requeueFast
		case offline || (!ready && !restart):
			if err := r.deleteForRecreate(s, s.agentPod, "agent"); err != nil {
				return err
			}
			s.agentPod, s.agent, agentDone = nil, nil, true
		}
	}
	if restart && gameDone && agentDone {
		s.gs.Status.Power.ObservedRestartRequest = s.gs.Spec.Power.RestartRequest
	}
	return nil
}

// reasonTransportChanged marks pods rendered for the other tls setting.
const reasonTransportChanged = "TransportChanged"

// replaceForTransport replaces the pods of a server whose agent pod was
// rendered for the other tls setting (ARCHITECTURE.md 12.6). Neither the
// operator nor the gateway can call such an agent, so nothing tells whether
// the process is offline or the agent has work, and waiting for either would
// wait forever. The game pod goes first: its shim stops the process on
// SIGTERM while the agent it is connected to is still there. The agent pod
// follows once no game pod of the old setting is left.
func (r *GameServerReconciler) replaceForTransport(s *scope) error {
	uuid := s.in.UUID()
	if game := s.pod; game != nil && render.PodTLS(game, uuid) != r.tls() {
		if game.DeletionTimestamp.IsZero() {
			r.event(s, corev1.EventTypeNormal, "Recreate", "deleting the game pod: the tls setting changed")
			if err := r.deletePod(s, game); err != nil {
				return err
			}
		}
		s.requeue = requeueFast
		return nil
	}
	r.event(s, corev1.EventTypeNormal, "Recreate", "deleting the agent pod: the tls setting changed")
	if err := r.deletePod(s, s.agentPod); err != nil {
		return err
	}
	s.agentPod, s.agent = nil, nil
	return nil
}

// settleProcess records the process as offline for a server without a game
// pod. The gateway writes status.process from what the agent posts, and an
// agent that started without a game pod has nothing to post, so a state from
// before its predecessor went would stay.
func (r *GameServerReconciler) settleProcess(s *scope) {
	p := &s.gs.Status.Process
	if !s.gameAbsent || p.State == "" || p.State == v1alpha1.ProcessOffline {
		return
	}
	p.State, p.Since = v1alpha1.ProcessOffline, &s.now
}

func (r *GameServerReconciler) deleteForRecreate(s *scope, pod *corev1.Pod, kind string) error {
	r.event(s, corev1.EventTypeNormal, "Recreate", "deleting the %s pod to apply the new template", kind)
	return r.deletePod(s, pod)
}

// serverState returns the agent's process state, asking once per reconcile.
func (r *GameServerReconciler) serverState(s *scope) (*agentclient.State, error) {
	if s.state != nil {
		return s.state, nil
	}
	st, err := s.agent.GetServer(s.ctx, s.in.UUID())
	if err != nil {
		return nil, err
	}
	s.state = st
	return st, nil
}

// limitsRemoved names the container limits the pod carries and the desired
// resources drop. The API server rejects removing a limit through the resize
// subresource, so such a change is only applied by recreating the pod.
func limitsRemoved(want, have corev1.ResourceRequirements) []string {
	var out []string
	for _, name := range []corev1.ResourceName{corev1.ResourceCPU, corev1.ResourceMemory} {
		if _, ok := have.Limits[name]; !ok {
			continue
		}
		if _, ok := want.Limits[name]; !ok {
			out = append(out, string(name))
		}
	}
	return out
}

// reconcileResize applies an in-place resource change to the game container and
// reports whether the change can only land on a fresh pod.
func (r *GameServerReconciler) reconcileResize(s *scope, pod *corev1.Pod) (recreate bool) {
	i := render.GameContainerIndex(&pod.Spec)
	if i < 0 {
		return false
	}
	want := render.GameResources(s.settings.Build, s.class.Spec.Resources)
	have := pod.Spec.Containers[i].Resources
	if resourcesEqual(want, have) {
		// The kubelet tried and failed, for example because the runtime
		// cannot update a running container's resources: retrying in place
		// would not help, so the change lands on a fresh pod.
		if msg, failed := resizeFailed(pod); failed {
			r.setCondition(s, v1alpha1.ConditionResizePending, metav1.ConditionTrue, "ResizeError",
				truncate("the kubelet could not resize the game container in place ("+msg+"); a new game pod applies it once the process is offline"))
			return true
		}
		if deferred := resizeDeferred(pod); deferred != "" {
			r.setCondition(s, v1alpha1.ConditionResizePending, metav1.ConditionTrue, deferred, "in-place resize is pending; it is applied at the next pod recreate")
		} else {
			r.setCondition(s, v1alpha1.ConditionResizePending, metav1.ConditionFalse, "Applied", "")
		}
		return false
	}
	// Kubernetes refuses to remove a container limit in place, so a
	// Panel change to "unlimited" can only land on a fresh pod.
	// Attempting the resize would fail on every reconcile forever.
	if removed := limitsRemoved(want, have); len(removed) > 0 {
		r.setCondition(s, v1alpha1.ConditionResizePending, metav1.ConditionTrue, "RecreateRequired",
			fmt.Sprintf("removing the %s limit needs a new game pod; it is applied once the process is offline", strings.Join(removed, " and ")))
		return true
	}
	resized := pod.DeepCopy()
	resized.Spec.Containers[i].Resources = want
	if err := r.SubResource("resize").Update(s.ctx, resized); err != nil {
		r.setCondition(s, v1alpha1.ConditionResizePending, metav1.ConditionTrue, "ResizeFailed", truncate(err.Error()))
	} else {
		r.event(s, corev1.EventTypeNormal, "Resized", "applied in-place resource change")
		r.setCondition(s, v1alpha1.ConditionResizePending, metav1.ConditionFalse, "Applied", "")
	}
	return false
}

// relayTermination relays a game container termination (e.g. OOM) to the agent.
func (r *GameServerReconciler) relayTermination(s *scope, pod *corev1.Pod) error {
	key, code, oom := lastTermination(pod)
	if key == "" || s.gs.Status.Agent.RelayedExit == key {
		return nil
	}
	if err := s.agent.ExitState(s.ctx, code, oom); err != nil {
		return fmt.Errorf("relay exit state: %w", err)
	}
	s.gs.Status.Agent.RelayedExit = key
	s.gs.Status.Process.LastExit = &v1alpha1.ExitStatus{Code: code, OOMKilled: oom, At: s.now}
	r.event(s, corev1.EventTypeWarning, "GameContainerTerminated", "game container terminated (code %d, oomKilled=%v); relayed to the agent", code, oom)
	return nil
}

func (r *GameServerReconciler) newAgent(base, token string) AgentAPI {
	if r.NewAgent != nil {
		return r.NewAgent(base, token)
	}
	return agentclient.New(base, token, r.AgentTransport)
}

// agentBase returns the base URL of the agent at pod address ip: plain HTTP
// to the address, or HTTPS to a name its certificate carries.
func (r *GameServerReconciler) agentBase(ip, uuid, namespace string) string {
	if r.tls() {
		return (&url.URL{Scheme: "https", Host: net.JoinHostPort(pki.AgentHost(ip, uuid, namespace), strconv.Itoa(render.AgentPort))}).String()
	}
	return render.AgentURL(ip)
}

func (r *GameServerReconciler) agentToken(s *scope) (string, error) {
	sec := &corev1.Secret{}
	if err := r.Get(s.ctx, types.NamespacedName{Namespace: s.gs.Namespace, Name: names.AgentSecret(s.in.UUID())}, sec); err != nil {
		return "", err
	}
	return string(sec.Data["token"]), nil
}

// agentReady reports whether the agent container of the agent pod is ready,
// and the pod address.
func agentReady(pod *corev1.Pod) (bool, string) {
	if pod.Status.PodIP == "" || pod.Status.Phase != corev1.PodRunning {
		return false, ""
	}
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name == render.AgentContainer {
			started := cs.Started != nil && *cs.Started
			return started && cs.Ready, pod.Status.PodIP
		}
	}
	return false, ""
}

// unschedulable returns the scheduler's message for a pod it cannot place.
func unschedulable(pod *corev1.Pod) string {
	if pod.Spec.NodeName != "" {
		return ""
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse && c.Reason == corev1.PodReasonUnschedulable {
			if c.Message != "" {
				return c.Message
			}
			return c.Reason
		}
	}
	return ""
}

// waitingForVolume reports a scheduled pod whose sandbox kubelet has not
// created yet: kubelet attaches and mounts the volumes first, so this is a
// volume still attached to another node, or slow to mount.
func waitingForVolume(pod *corev1.Pod) bool {
	if pod.Spec.NodeName == "" {
		return false
	}
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReadyToStartContainers {
			return c.Status == corev1.ConditionFalse
		}
	}
	return false
}

// sandboxReady reports a pod whose sandbox kubelet created: its volumes are
// mounted and its containers are next. A kubelet that does not report the
// condition (its feature gate is off) shows it by the first container status.
func sandboxReady(pod *corev1.Pod) bool {
	for _, c := range pod.Status.Conditions {
		if c.Type == corev1.PodReadyToStartContainers {
			return c.Status == corev1.ConditionTrue
		}
	}
	return len(pod.Status.InitContainerStatuses)+len(pod.Status.ContainerStatuses) > 0
}

// imagePullFailure returns which image of a pod kubelet cannot get and why. The
// init containers count too: one of them runs the egg's image before the game
// container does.
func imagePullFailure(pod *corev1.Pod) string {
	for _, cs := range slices.Concat(pod.Status.InitContainerStatuses, pod.Status.ContainerStatuses) {
		w := cs.State.Waiting
		if w == nil {
			continue
		}
		switch w.Reason {
		case "ErrImagePull", "ImagePullBackOff", "InvalidImageName", "ErrImageNeverPull", "ImageInspectError", "RegistryUnavailable", "SignatureValidationFailed":
		default:
			continue
		}
		// Between two attempts the message is `Back-off pulling image "x":
		// ErrImagePull: <cause>`. Only the cause is kept, so that the condition
		// does not change with every attempt.
		cause := w.Message
		if _, after, ok := strings.Cut(cause, "ErrImagePull: "); ok {
			cause = after
		}
		if cause == "" {
			cause = w.Reason
		}
		return cs.Image + ": " + cause
	}
	return ""
}

// gameContainerRunning reports whether the game container runs now.
func gameContainerRunning(pod *corev1.Pod) bool {
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name == render.GameContainer {
			return cs.State.Running != nil
		}
	}
	return false
}
