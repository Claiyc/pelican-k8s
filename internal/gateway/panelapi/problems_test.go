package panelapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/operator/names"
	"github.com/Claiyc/pelican-k8s/internal/operator/render"
	"github.com/Claiyc/pelican-k8s/internal/operator/settings"
)

var past = metav1.NewTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))

func gameServer(uuid, name string, suspended bool, conds ...metav1.Condition) *v1alpha1.GameServer {
	raw, _ := json.Marshal(map[string]any{
		"uuid": uuid, "suspended": suspended, "meta": map[string]any{"name": name},
		"build":       map[string]any{"memory_limit": 1024, "cpu_limit": 200, "disk_space": 2048},
		"allocations": map[string]any{"default": map[string]any{"ip": "10.0.0.5", "port": 30565}, "mappings": map[string]any{"10.0.0.5": []int{30565}}},
	})
	gs := &v1alpha1.GameServer{
		ObjectMeta: metav1.ObjectMeta{Name: names.ForUUID(uuid), Namespace: ns},
		Spec: v1alpha1.GameServerSpec{
			ClassName: "default", Power: v1alpha1.PowerSpec{Desired: v1alpha1.PowerRunning},
			Panel: v1alpha1.PanelSpec{UUID: uuid},
		},
		Status: v1alpha1.GameServerStatus{Phase: v1alpha1.PhaseStarting, Conditions: conds},
	}
	gs.Spec.Panel.Settings.Raw = raw
	return gs
}

func cond(t string, status metav1.ConditionStatus, reason string, since metav1.Time) metav1.Condition {
	return metav1.Condition{Type: t, Status: status, Reason: reason, Message: "about " + reason, LastTransitionTime: since}
}

func gamePod(uuid, node, sharedIP string, created metav1.Time) *corev1.Pod {
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: names.Pod(uuid), Namespace: ns, CreationTimestamp: created,
			Labels: map[string]string{v1alpha1.LabelServerUUID: uuid, v1alpha1.LabelComponent: render.ComponentGame},
		},
		Spec: corev1.PodSpec{NodeName: node},
	}
	if sharedIP != "" {
		p.Labels[v1alpha1.LabelSharedIP] = sharedIP
	}
	return p
}

func TestProblems(t *testing.T) {
	now := past.Add(time.Hour)
	ago := func(d time.Duration) metav1.Time { return metav1.NewTime(now.Add(-d)) }
	f, tr := metav1.ConditionFalse, metav1.ConditionTrue
	pending := func(reason string, d time.Duration) metav1.Condition {
		return cond(v1alpha1.ConditionGamePodReady, f, reason, ago(d))
	}
	for name, tc := range map[string]struct {
		conds  []metav1.Condition
		mutate func(gs *v1alpha1.GameServer)
		pod    *corev1.Pod
		want   []string
	}{
		"healthy": {conds: []metav1.Condition{
			cond(v1alpha1.ConditionAgentReady, tr, "Ready", ago(time.Hour)), cond(v1alpha1.ConditionGamePodReady, tr, "Ready", ago(time.Hour)),
			cond(v1alpha1.ConditionExposureReady, tr, "Ready", ago(time.Hour)), cond(v1alpha1.ConditionNodeLost, f, "NodeReady", ago(time.Hour)),
		}},
		"no room":                         {conds: []metav1.Condition{pending("Unschedulable", time.Minute)}, want: []string{"no_room"}},
		"no room, just now":               {conds: []metav1.Condition{pending("Unschedulable", 59*time.Second)}},
		"start counts from the game pod":  {conds: []metav1.Condition{pending("Starting", time.Hour)}, pod: gamePod(uuid, "n", "", ago(time.Minute))},
		"start hangs":                     {conds: []metav1.Condition{pending("Starting", time.Hour)}, pod: gamePod(uuid, "n", "", ago(6*time.Minute)), want: []string{"start_hangs"}},
		"shim lost while running":         {conds: []metav1.Condition{pending("ShimNotAttached", time.Minute)}, pod: gamePod(uuid, "n", "", ago(time.Hour))},
		"image at once":                   {conds: []metav1.Condition{pending("ImagePullFailed", 0)}, want: []string{"image_pull_failed"}},
		"stopped server waits for no pod": {conds: []metav1.Condition{pending("Unschedulable", time.Hour)}, mutate: func(gs *v1alpha1.GameServer) { gs.Spec.Power.Desired = v1alpha1.PowerStopped }},
		"not requested":                   {conds: []metav1.Condition{pending("NotRequested", time.Hour)}},
		"volume":                          {conds: []metav1.Condition{cond(v1alpha1.ConditionVolumeReady, f, "Pending", ago(5*time.Minute))}, want: []string{"storage_not_ready"}},
		"volume attaching":                {conds: []metav1.Condition{pending("WaitingForVolume", 5*time.Minute)}, want: []string{"storage_not_ready"}},
		"agent restarting":                {conds: []metav1.Condition{cond(v1alpha1.ConditionAgentReady, f, "Starting", ago(2*time.Minute))}},
		"agent down":                      {conds: []metav1.Condition{cond(v1alpha1.ConditionAgentReady, f, "Error", ago(3*time.Minute))}, want: []string{"agent_not_running"}},
		"port":                            {conds: []metav1.Condition{cond(v1alpha1.ConditionExposureReady, f, "PortOutOfRange", ago(0))}, want: []string{"address_unusable"}},
		"address on no node":              {conds: []metav1.Condition{cond(v1alpha1.ConditionExposureReady, f, "AllocationIPNotOnNode", ago(0))}, want: []string{"address_not_working"}},
		"address provisioning":            {conds: []metav1.Condition{cond(v1alpha1.ConditionExposureReady, f, "Pending", ago(time.Minute))}},
		"address never comes":             {conds: []metav1.Condition{cond(v1alpha1.ConditionExposureReady, f, "Pending", ago(2*time.Minute))}, want: []string{"address_not_working"}},
		"upgrade pending":                 {conds: []metav1.Condition{cond(v1alpha1.ConditionRecreatePending, tr, "TemplateChanged", ago(time.Hour)), cond(v1alpha1.ConditionResizePending, tr, "Deferred", ago(time.Hour))}},
		"moving":                          {conds: []metav1.Condition{cond(v1alpha1.ConditionRecreatePending, tr, "SharedIPNodeMismatch", ago(0))}, want: []string{"moving_to_address"}},
		"runtime class missing":           {conds: []metav1.Condition{cond(v1alpha1.ConditionRuntimeClassReady, f, "NotFound", ago(0))}, want: []string{"runtime_class_missing"}},
		"runtime class removed under a running server": {
			conds:  []metav1.Condition{cond(v1alpha1.ConditionRuntimeClassReady, f, "NotFound", ago(0))},
			mutate: func(gs *v1alpha1.GameServer) { gs.Status.Process.State = v1alpha1.ProcessRunning },
		},
		"out of memory": {mutate: func(gs *v1alpha1.GameServer) {
			gs.Spec.Power.Desired = v1alpha1.PowerStopped
			gs.Status.Process = v1alpha1.ProcessStatus{State: "offline", LastExit: &v1alpha1.ExitStatus{Code: 137, OOMKilled: true, At: ago(time.Hour)}}
		}, want: []string{"out_of_memory"}},
		"out of memory, reported offline right after": {mutate: func(gs *v1alpha1.GameServer) {
			offline := ago(time.Hour - 2*time.Second)
			gs.Spec.Power.Desired = v1alpha1.PowerStopped
			gs.Status.Process = v1alpha1.ProcessStatus{State: "offline", Since: &offline, LastExit: &v1alpha1.ExitStatus{Code: 137, OOMKilled: true, At: ago(time.Hour)}}
		}, want: []string{"out_of_memory"}},
		"out of memory, then a start and a normal stop": {mutate: func(gs *v1alpha1.GameServer) {
			offline := ago(time.Minute)
			gs.Spec.Power.Desired = v1alpha1.PowerStopped
			gs.Status.Process = v1alpha1.ProcessStatus{State: "offline", Since: &offline, LastExit: &v1alpha1.ExitStatus{Code: 137, OOMKilled: true, At: ago(time.Hour)}}
		}},
		"out of memory, started again": {mutate: func(gs *v1alpha1.GameServer) {
			gs.Status.Process = v1alpha1.ProcessStatus{State: "offline", LastExit: &v1alpha1.ExitStatus{Code: 137, OOMKilled: true, At: ago(time.Hour)}}
		}},
		"severity, then cause": {conds: []metav1.Condition{
			cond(v1alpha1.ConditionRecreatePending, tr, "SharedIPNodeMismatch", ago(time.Hour)), pending("Unschedulable", time.Hour),
			cond(v1alpha1.ConditionAgentReady, f, "Terminating", ago(time.Hour)), cond(v1alpha1.ConditionNodeLost, tr, "NodeNotReady", ago(time.Minute)),
		}, want: []string{"node_lost", "agent_not_running", "no_room", "moving_to_address"}},
	} {
		t.Run(name, func(t *testing.T) {
			gs := gameServer(uuid, "game", false, tc.conds...)
			if tc.mutate != nil {
				tc.mutate(gs)
			}
			var got []string
			for _, p := range problemsOf(gs, &settings.Settings{}, tc.pod, now) {
				got = append(got, p.Code)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if p := problemsOf(gs, &settings.Settings{Suspended: true}, tc.pod, now); len(p) != 0 {
				t.Fatalf("a suspended server has %v", p)
			}
		})
	}
}

func get(h *Handler, path, token string) (int, string) {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// sameAsPluginFixture compares an answer with the file the plugin's own checks
// run against.
func sameAsPluginFixture(t *testing.T, body, file string) {
	t.Helper()
	raw, err := os.ReadFile("../../../panel-plugin/tests/" + file)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := decodeMap(t, body), decodeMap(t, string(raw)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %s\nwant %s", body, raw)
	}
}

func TestExtensionServers(t *testing.T) {
	orphan := gameServer("00000002-5e6f-4a7b-8c9d-0e1f2a3b4c5d", "left over", true, cond(v1alpha1.ConditionOrphaned, metav1.ConditionTrue, "NotOnPanel", past))
	broken := gameServer("00000003-5e6f-4a7b-8c9d-0e1f2a3b4c5d", "broken", false)
	broken.Spec.Panel.Settings.Raw = []byte(`"x"`)
	h := extensionHandler(t, "", class(""),
		gameServer(uuid, "game", false, cond(v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, "ImagePullFailed", past), cond(v1alpha1.ConditionVolumeReady, metav1.ConditionFalse, "Pending", past)),
		gameServer(otherUUID, "healthy", false), orphan, broken)
	code, body := get(h, extensionPrefix+"/servers", nodeToken)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	sameAsPluginFixture(t, body, "servers.json")

	if _, body := get(extensionHandler(t, "", class("")), extensionPrefix+"/servers", nodeToken); strings.TrimSpace(body) != `{"servers":[]}` {
		t.Fatalf("no servers: %s", body)
	}
}

func TestExtensionServer(t *testing.T) {
	cls := class(v1alpha1.ExposureLoadBalancer)
	cls.Spec.Exposure.LoadBalancer.Provider = v1alpha1.LoadBalancerMetalLB
	cls.Spec.Storage.SnapshotSchedule = "0 4 * * *"
	gs := gameServer(uuid, "game", false,
		cond(v1alpha1.ConditionGamePodReady, metav1.ConditionFalse, "ImagePullFailed", past),
		cond(v1alpha1.ConditionRecreatePending, metav1.ConditionTrue, "TemplateChanged", past),
		cond(v1alpha1.ConditionDiskShrink, metav1.ConditionTrue, "ShrinkRefused", past))
	gs.Status.Process.LastExit = &v1alpha1.ExitStatus{Code: 137, OOMKilled: true, At: past}
	gs.Status.Snapshot = &v1alpha1.SnapshotStatus{LastAt: &past}
	h := extensionHandler(t, "", cls, gs, gamePod(uuid, "node-a", "10.0.0.5", past), gamePod(otherUUID, "node-a", "10.0.0.5", past))
	code, body := get(h, extensionPrefix+"/servers/"+uuid, nodeToken)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	sameAsPluginFixture(t, body, "server.json")
}

func TestExtensionServerBinding(t *testing.T) {
	node := func(name, ip string) *corev1.Node {
		return &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}, Status: corev1.NodeStatus{Addresses: []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: ip}}}}
	}
	nodes := []client.Object{node("a", "10.0.0.4"), node("b", "10.0.0.5")}
	for name, tc := range map[string]struct {
		mode v1alpha1.ExposureMode
		objs []client.Object
		want string
	}{
		"load balancer without sharing": {v1alpha1.ExposureLoadBalancer, nodes, "null"},
		"address of a node":             {v1alpha1.ExposureNodePort, nodes, `{"address":"10.0.0.5","kind":"node_address","nodes":["b"],"others":0}`},
		"address of no node":            {v1alpha1.ExposureHostPort, []client.Object{node("a", "10.0.0.4"), node("c", "10.0.0.6")}, "null"},
	} {
		t.Run(name, func(t *testing.T) {
			h := extensionHandler(t, "", append([]client.Object{class(tc.mode), gameServer(uuid, "game", false)}, tc.objs...)...)
			_, body := get(h, extensionPrefix+"/servers/"+uuid, nodeToken)
			got, _ := json.Marshal(decodeMap(t, body)["binding"])
			if string(got) != tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestExtensionServerErrors(t *testing.T) {
	unlimited := gameServer(uuid, "game", false)
	h := extensionHandler(t, "", unlimited)
	for path, want := range map[string]int{
		"/servers/" + otherUUID: http.StatusNotFound,
		"/servers/nonsense":     http.StatusNotFound,
		"/servers/" + uuid:      http.StatusOK, // its class is missing
	} {
		if code, body := get(h, extensionPrefix+path, nodeToken); code != want {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
	if _, body := get(h, extensionPrefix+"/servers/"+uuid, nodeToken); decodeMap(t, body)["resources"] != nil {
		t.Errorf("resources without a class: %s", body)
	}
	for _, path := range []string{"/servers", "/servers/" + uuid} {
		if code, _ := get(h, extensionPrefix+path, "wrong"); code != http.StatusForbidden {
			t.Errorf("%s with a wrong token: %d", path, code)
		}
	}
}

// A cluster that cannot be read is an error, not a server without problems.
func TestExtensionServersUnreadable(t *testing.T) {
	sharing := class(v1alpha1.ExposureLoadBalancer)
	sharing.Spec.Exposure.LoadBalancer.Provider = v1alpha1.LoadBalancerMetalLB
	for _, tc := range []struct {
		broken, path string
		cls          *v1alpha1.GameServerClass
	}{
		{"servers", "/servers", sharing},
		{"pods", "/servers", sharing},
		{"class", "/servers/" + uuid, sharing},
		{"pods", "/servers/" + uuid, sharing},
		{"nodes", "/servers/" + uuid, class(v1alpha1.ExposureNodePort)},
	} {
		h := extensionHandler(t, tc.broken, tc.cls, gameServer(uuid, "game", false))
		if code, body := get(h, extensionPrefix+tc.path, nodeToken); code != http.StatusInternalServerError || strings.Contains(body, "secret detail") {
			t.Errorf("%s with unreadable %s: %d %s", tc.path, tc.broken, code, body)
		}
	}
}
