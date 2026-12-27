package panelapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
	"github.com/Claiyc/pelican-k8s/internal/gateway/config"
	"github.com/Claiyc/pelican-k8s/internal/gateway/store"
)

const infoPath = "/api/pelican-k8s/v1/info"

// extensionHandler has the given cluster objects and fails every list or get
// of a kind named in broken.
func extensionHandler(t *testing.T, broken string, objs ...client.Object) *Handler {
	t.Helper()
	scheme := runtime.NewScheme()
	_ = clientgoscheme.AddToScheme(scheme)
	_ = v1alpha1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).WithInterceptorFuncs(interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			_, nodes := list.(*corev1.NodeList)
			_, pods := list.(*corev1.PodList)
			_, servers := list.(*v1alpha1.GameServerList)
			if nodes && broken == "nodes" || pods && broken == "pods" || servers && broken == "servers" {
				return errors.New("secret detail")
			}
			return c.List(ctx, list, opts...)
		},
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if _, ok := obj.(*v1alpha1.GameServerClass); ok && broken == "class" {
				return errors.New("secret detail")
			}
			return c.Get(ctx, key, obj, opts...)
		},
	}).Build()
	return &Handler{
		Cfg:   &config.Config{NodeToken: nodeToken, NodePortRange: config.PortRange{From: 30000, To: 32767}},
		Store: store.New(c, ns, "default"),
		Log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func readyNode(name string, ready corev1.ConditionStatus) *corev1.Node {
	return &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Status:     corev1.NodeStatus{Conditions: []corev1.NodeCondition{{Type: corev1.NodeReady, Status: ready}}},
	}
}

func class(mode v1alpha1.ExposureMode, ips ...string) *v1alpha1.GameServerClass {
	return &v1alpha1.GameServerClass{
		ObjectMeta: metav1.ObjectMeta{Name: "default"},
		Spec:       v1alpha1.GameServerClassSpec{Exposure: v1alpha1.ExposureSpec{Mode: mode, ExternalIPs: ips}},
	}
}

func getInfo(t *testing.T, h *Handler, token string) (int, string) {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, infoPath, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.Routes().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestExtensionInfo(t *testing.T) {
	h := extensionHandler(t, "", class(v1alpha1.ExposureNodePort),
		readyNode("a", corev1.ConditionTrue), readyNode("b", corev1.ConditionUnknown), &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "c"}})
	code, body := getInfo(t, h, nodeToken)
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	// The plugin's own checks run against this file.
	raw, err := os.ReadFile("../../../panel-plugin/tests/info.json")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := decodeMap(t, body), decodeMap(t, string(raw)); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestExtensionInfoDefaultClass(t *testing.T) {
	for name, tc := range map[string]struct {
		objs  []client.Object
		found bool
		mode  v1alpha1.ExposureMode
	}{
		"mode unset is LoadBalancer": {[]client.Object{class("")}, true, v1alpha1.ExposureLoadBalancer},
		"class missing":              {nil, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			code, body := getInfo(t, extensionHandler(t, "", tc.objs...), nodeToken)
			var got extensionInfo
			if err := json.Unmarshal([]byte(body), &got); err != nil || code != http.StatusOK {
				t.Fatalf("%d %s: %v", code, body, err)
			}
			if got.DefaultClass != (extensionClass{Name: "default", Found: tc.found, ExposureMode: tc.mode}) {
				t.Fatalf("got %+v", got.DefaultClass)
			}
		})
	}
}

func TestExtensionInfoAddressSource(t *testing.T) {
	pools := fakePools{"192.0.2.10"}
	for want, h := range map[string]*Handler{
		addressesFromGateway: ipsHandler(t, []string{"203.0.113.5"}, []string{"203.0.113.6"}, pools),
		addressesFromClass:   ipsHandler(t, nil, []string{"203.0.113.6"}, pools),
		addressesFromMetalLB: ipsHandler(t, nil, nil, pools),
		addressesFromNodes:   ipsHandler(t, nil, nil, fakePools{}),
	} {
		h.Cfg.NodeToken = nodeToken
		_, body := getInfo(t, h, nodeToken)
		if got := decodeMap(t, body)["address_source"]; got != want {
			t.Errorf("got %v, want %s", got, want)
		}
	}
}

func TestExtensionInfoNeedsTheNodeToken(t *testing.T) {
	h := extensionHandler(t, "", class(""))
	if code, _ := getInfo(t, h, ""); code != http.StatusUnauthorized {
		t.Errorf("no token: %d", code)
	}
	if code, _ := getInfo(t, h, "wrong"); code != http.StatusForbidden {
		t.Errorf("wrong token: %d", code)
	}
}

// A cluster the gateway cannot read is an error, not a node without problems,
// and its cause stays in the log.
func TestExtensionInfoClusterErrors(t *testing.T) {
	for _, broken := range []string{"nodes", "class"} {
		code, body := getInfo(t, extensionHandler(t, broken, class("")), nodeToken)
		if code != http.StatusInternalServerError || strings.Contains(body, "secret detail") {
			t.Errorf("%s: %d %s", broken, code, body)
		}
	}
}
