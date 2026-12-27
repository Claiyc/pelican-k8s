package controller

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	nodev1 "k8s.io/api/node/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
)

// runtimeClassTimeout bounds one RuntimeClass lookup, so it cannot hold up
// the rest of a reconcile (a stop among it). A variable for tests.
var runtimeClassTimeout = 5 * time.Second

const (
	// runtimeClassFoundTTL is how long a RuntimeClass seen to exist is not
	// looked up again. A missing one is looked up on every reconcile.
	runtimeClassFoundTTL = time.Minute
)

// runtimeClassSeen remembers when each RuntimeClass was last seen to exist.
type runtimeClassSeen struct {
	mu sync.Mutex
	at map[string]time.Time
}

func (c *runtimeClassSeen) fresh(name string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	at, ok := c.at[name]
	return ok && now.Sub(at) < runtimeClassFoundTTL
}

func (c *runtimeClassSeen) found(name string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.at == nil {
		c.at = map[string]time.Time{}
	}
	c.at[name] = now
}

func (c *runtimeClassSeen) forget(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.at, name)
}

// checkRuntimeClasses reports in RuntimeClassReady whether the RuntimeClasses
// the class names exist (docs/classes.md, "Sandboxed runtimes"). Without one,
// the API server rejects every pod that names it: the StatefulSets only record
// FailedCreate events and an install Job creates no pod until its deadline.
// The reconcile goes on regardless, so a running server can still be stopped:
// the lookup reads the API server directly rather than through an informer,
// which would wait for its first sync, and is bounded by a timeout.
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
	now := r.now()
	var missing []string
	var lookupErr error
	for _, name := range wanted {
		if r.runtimeClasses.fresh(name, now) {
			continue
		}
		ctx, cancel := context.WithTimeout(s.ctx, runtimeClassTimeout)
		err := r.reader().Get(ctx, types.NamespacedName{Name: name}, &nodev1.RuntimeClass{})
		cancel()
		switch {
		case err == nil:
			r.runtimeClasses.found(name, now)
		case apierrors.IsNotFound(err):
			r.runtimeClasses.forget(name)
			missing = append(missing, fmt.Sprintf("%q", name))
		default:
			lookupErr = fmt.Errorf("look up RuntimeClass %q: %w", name, err)
		}
	}
	if len(missing) > 0 {
		msg := fmt.Sprintf("RuntimeClass %s of GameServerClass %q does not exist: the API server rejects the server's pods that name it", strings.Join(missing, ", "), s.class.Name)
		if lookupErr != nil {
			msg += "; " + lookupErr.Error()
		}
		if c := meta.FindStatusCondition(s.gs.Status.Conditions, v1alpha1.ConditionRuntimeClassReady); c == nil || c.Status != metav1.ConditionFalse {
			r.event(s, corev1.EventTypeWarning, "RuntimeClassNotFound", "%s", msg)
		}
		// There is no watch on RuntimeClasses: the regular requeue looks again.
		r.setCondition(s, v1alpha1.ConditionRuntimeClassReady, metav1.ConditionFalse, "NotFound", truncate(msg))
		return
	}
	if lookupErr != nil {
		r.setCondition(s, v1alpha1.ConditionRuntimeClassReady, metav1.ConditionUnknown, "LookupFailed", truncate(lookupErr.Error()))
		return
	}
	r.setCondition(s, v1alpha1.ConditionRuntimeClassReady, metav1.ConditionTrue, "Found", "")
}
