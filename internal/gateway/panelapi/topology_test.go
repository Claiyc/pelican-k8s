package panelapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/names"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
)

// brokenListHandler fails every list of the given kind.
func brokenListHandler(t *testing.T, broken client.ObjectList) *Handler {
	t.Helper()
	h := extensionHandler(t, "")
	h.Store.Client = interceptor.NewClient(h.Store.Client.(client.WithWatch), interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if reflect.TypeOf(list) == reflect.TypeOf(broken) {
				return errors.New("secret detail")
			}
			return c.List(ctx, list, opts...)
		},
	})
	return h
}

func getTopology(h *Handler, token string) (int, string) {
	r := httptest.NewRequest(http.MethodGet, "/api/pelican-k8s/v1/topology", nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func topologyNodeObj(name string, ready corev1.ConditionStatus, memory string) *corev1.Node {
	n := readyNode(name, ready)
	if memory != "" {
		n.Status.Allocatable = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(memory)}
	}
	return n
}

func topologyServerObj(uuid, name, state string, conditions ...metav1.Condition) *v1alpha1.GameServer {
	gs := &v1alpha1.GameServer{ObjectMeta: metav1.ObjectMeta{Name: names.ForUUID(uuid), Namespace: ns}}
	if name != "" {
		gs.Annotations = map[string]string{v1alpha1.AnnotationPanelName: name}
	}
	gs.Spec.Panel.UUID = uuid
	gs.Status.Process.State = state
	gs.Status.Conditions = conditions
	return gs
}

func topologyPodObj(name, uuid, component, node string, memory ...string) *corev1.Pod {
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: map[string]string{v1alpha1.LabelServerUUID: uuid, v1alpha1.LabelComponent: component}},
		Spec:       corev1.PodSpec{NodeName: node},
	}
	for _, m := range memory {
		p.Spec.Containers = append(p.Spec.Containers, corev1.Container{
			Resources: corev1.ResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(m)}},
		})
	}
	return p
}

func TestExtensionTopology(t *testing.T) {
	const (
		one   = "11111111-1111-4111-8111-111111111111"
		two   = "22222222-2222-4222-8222-222222222222"
		three = "33333333-3333-4333-8333-333333333333"
		four  = "44444444-4444-4444-8444-444444444444"
	)
	agentReady := metav1.Condition{Type: v1alpha1.ConditionAgentReady, Status: metav1.ConditionTrue, Reason: "Ready"}
	gameReady := metav1.Condition{Type: v1alpha1.ConditionGamePodReady, Status: metav1.ConditionTrue, Reason: "Ready"}
	noRoom := metav1.Condition{Type: v1alpha1.ConditionGamePodReady, Status: metav1.ConditionFalse, Reason: "Unschedulable", Message: "0/3 nodes are available"}
	cordoned := topologyNodeObj("node-b", corev1.ConditionTrue, "16Gi")
	cordoned.Spec.Unschedulable = true
	elsewhere := topologyPodObj("elsewhere", one, render.ComponentGame, "node-c", "1Gi")
	elsewhere.Namespace = "other"

	h := extensionHandler(t, "",
		topologyNodeObj("node-c", corev1.ConditionUnknown, ""), topologyNodeObj("node-a", corev1.ConditionTrue, "32Gi"), cordoned,
		topologyServerObj(four, "", ""),
		topologyServerObj(two, "waiting", v1alpha1.ProcessOffline, agentReady, noRoom),
		topologyServerObj(one, "survival", v1alpha1.ProcessRunning, agentReady, gameReady),
		topologyServerObj(three, "stopped", v1alpha1.ProcessOffline),
		topologyPodObj("one-agent", one, render.ComponentAgent, "node-b", "128Mi"),
		topologyPodObj("one-game", one, render.ComponentGame, "node-a", "3Gi", "1Gi"),
		topologyPodObj("two-agent", two, render.ComponentAgent, "node-a", "128Mi"),
		topologyPodObj("two-game", two, render.ComponentGame, "", "64Gi"),
		topologyPodObj("three-agent", three, render.ComponentAgent, "node-a"),
		// Neither an install Job's pod, nor a pod of another namespace, nor one
		// whose server is gone belongs in the answer.
		topologyPodObj("three-install", three, "install", "node-a", "1Gi"),
		topologyPodObj("gone-agent", "55555555-5555-4555-8555-555555555555", render.ComponentAgent, "node-a"),
		elsewhere,
	)
	code, body := getTopology(h, nodeToken)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	// The plugin's own checks run against this file.
	raw, err := os.ReadFile("../../../panel-plugin/tests/topology.json")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := decodeMap(t, body), decodeMap(t, string(raw)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

// The viewer iterates over both lists, so they are never null.
func TestExtensionTopologyOfAnEmptyCluster(t *testing.T) {
	code, body := getTopology(extensionHandler(t, ""), nodeToken)
	if code != http.StatusOK || strings.TrimSpace(body) != `{"nodes":[],"servers":[]}` {
		t.Fatalf("%d %s", code, body)
	}
}

func TestExtensionTopologyNeedsTheNodeToken(t *testing.T) {
	if code, _ := getTopology(extensionHandler(t, ""), ""); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
}

func TestExtensionTopologyClusterErrors(t *testing.T) {
	for _, broken := range []client.ObjectList{&corev1.NodeList{}, &v1alpha1.GameServerList{}, &corev1.PodList{}} {
		code, body := getTopology(brokenListHandler(t, broken), nodeToken)
		if code != http.StatusInternalServerError || strings.Contains(body, "secret detail") {
			t.Errorf("%T: %d %s", broken, code, body)
		}
	}
}
