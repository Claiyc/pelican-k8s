package controller

import (
	"context"
	"errors"
	"strings"
	"testing"

	nodev1 "k8s.io/api/node/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/names"
)

func runtimeClassCondition(h *harness) *metav1.Condition {
	return meta.FindStatusCondition(h.gs().Status.Conditions, v1alpha1.ConditionRuntimeClassReady)
}

// A class without a RuntimeClass carries no RuntimeClassReady condition.
func TestRuntimeClassConditionAbsentWithoutRuntimeClass(t *testing.T) {
	h := newHarness(t, newGS(), newClass())
	h.reconcile(2)
	if c := runtimeClassCondition(h); c != nil {
		t.Fatalf("condition %+v without a runtimeClassName", c)
	}
}

// A missing RuntimeClass is reported once as an event and kept in the
// condition; the reconcile goes on and looks again until it exists.
func TestRuntimeClassMissingThenCreated(t *testing.T) {
	cls := newClass()
	cls.Spec.RuntimeClassName = "gvisor"
	agent := "kata"
	cls.Spec.AgentRuntimeClassName = &agent
	h := newHarness(t, newGS(), cls, &nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "kata"}, Handler: "kata"})
	h.reconcile(1) // adds the finalizer
	res, err := h.r.Reconcile(context.Background(), h.request())
	if err != nil {
		t.Fatalf("a missing RuntimeClass must not fail the reconcile: %v", err)
	}
	if res.RequeueAfter == 0 {
		t.Fatal("a missing RuntimeClass must be looked up again")
	}
	c := runtimeClassCondition(h)
	if c == nil || c.Status != metav1.ConditionFalse || c.Reason != "NotFound" || !strings.Contains(c.Message, `"gvisor"`) || strings.Contains(c.Message, "kata") {
		t.Fatalf("condition %+v", c)
	}
	h.reconcile(1)
	if n := countEvents(h, "RuntimeClassNotFound"); n != 1 {
		t.Fatalf("%d RuntimeClassNotFound events, want one per transition", n)
	}

	if err := h.c.Create(context.Background(), &nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "gvisor"}, Handler: "runsc"}); err != nil {
		t.Fatal(err)
	}
	h.reconcile(1)
	if c := runtimeClassCondition(h); c == nil || c.Status != metav1.ConditionTrue || c.Reason != "Found" {
		t.Fatalf("condition after the RuntimeClass was created %+v", c)
	}
}

// An empty agentRuntimeClassName puts agent pods on the node's default
// runtime, so only runtimeClassName is looked up.
func TestRuntimeClassAgentOnDefaultRuntime(t *testing.T) {
	cls := newClass()
	cls.Spec.RuntimeClassName = "gvisor"
	empty := ""
	cls.Spec.AgentRuntimeClassName = &empty
	h := newHarness(t, newGS(), cls, &nodev1.RuntimeClass{ObjectMeta: metav1.ObjectMeta{Name: "gvisor"}, Handler: "runsc"})
	h.reconcile(2)
	if c := runtimeClassCondition(h); c == nil || c.Status != metav1.ConditionTrue {
		t.Fatalf("condition %+v", c)
	}
}

// A lookup that fails for another reason (RBAC, API errors) leaves the
// condition Unknown instead of claiming the RuntimeClass is missing.
func TestRuntimeClassLookupFailure(t *testing.T) {
	cls := newClass()
	cls.Spec.RuntimeClassName = "gvisor"
	h := newHarnessWith(t, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if _, ok := obj.(*nodev1.RuntimeClass); ok {
			return errors.New("forbidden")
		}
		return c.Get(ctx, key, obj, opts...)
	}}, newGS(), cls)
	h.reconcile(2)
	if c := runtimeClassCondition(h); c == nil || c.Status != metav1.ConditionUnknown || c.Reason != "LookupFailed" {
		t.Fatalf("condition %+v", c)
	}
}

func (h *harness) request() ctrl.Request {
	return ctrl.Request{NamespacedName: types.NamespacedName{Namespace: ns, Name: names.ForUUID(uuid)}}
}

// countEvents drains the fake recorder and counts the events with reason.
func countEvents(h *harness, reason string) int {
	rec := h.r.Recorder.(*record.FakeRecorder)
	n := 0
	for {
		select {
		case e := <-rec.Events:
			if strings.Contains(e, " "+reason+" ") {
				n++
			}
		default:
			return n
		}
	}
}
