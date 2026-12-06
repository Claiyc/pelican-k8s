package controller

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	nodev1 "k8s.io/api/node/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
)

// checkRuntimeClasses reports in RuntimeClassReady whether the RuntimeClasses
// the class names exist (docs/classes.md, "Sandboxed runtimes"). Without one,
// the API server rejects every pod that names it: the StatefulSets only record
// FailedCreate events and an install Job creates no pod until its deadline.
// The reconcile goes on regardless, so a running server can still be stopped.
func (r *GameServerReconciler) checkRuntimeClasses(s *scope) {
	var wanted []string
	for _, n := range []*string{render.RuntimeClass(s.class.Spec), render.AgentRuntimeClass(s.class.Spec)} {
		if n != nil && (len(wanted) == 0 || wanted[0] != *n) {
			wanted = append(wanted, *n)
		}
	}
	if len(wanted) == 0 {
		meta.RemoveStatusCondition(&s.gs.Status.Conditions, v1alpha1.ConditionRuntimeClassReady)
		return
	}
	var missing []string
	for _, name := range wanted {
		err := r.Get(s.ctx, types.NamespacedName{Name: name}, &nodev1.RuntimeClass{})
		switch {
		case apierrors.IsNotFound(err):
			missing = append(missing, fmt.Sprintf("%q", name))
		case err != nil:
			r.setCondition(s, v1alpha1.ConditionRuntimeClassReady, metav1.ConditionUnknown, "LookupFailed", truncate(err.Error()))
			return
		}
	}
	if len(missing) == 0 {
		r.setCondition(s, v1alpha1.ConditionRuntimeClassReady, metav1.ConditionTrue, "Found", "")
		return
	}
	msg := fmt.Sprintf("RuntimeClass %s of GameServerClass %q does not exist: the API server rejects the server's pods that name it", strings.Join(missing, ", "), s.class.Name)
	if c := meta.FindStatusCondition(s.gs.Status.Conditions, v1alpha1.ConditionRuntimeClassReady); c == nil || c.Status != metav1.ConditionFalse {
		r.event(s, corev1.EventTypeWarning, "RuntimeClassNotFound", "%s", msg)
	}
	// There is no watch on RuntimeClasses: the regular requeue looks again.
	r.setCondition(s, v1alpha1.ConditionRuntimeClassReady, metav1.ConditionFalse, "NotFound", msg)
}
