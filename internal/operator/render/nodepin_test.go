package render

import (
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
)

func node(name string, addrs ...corev1.NodeAddress) corev1.Node {
	return corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}, Status: corev1.NodeStatus{Addresses: addrs}}
}

func internalIP(ip string) corev1.NodeAddress {
	return corev1.NodeAddress{Type: corev1.NodeInternalIP, Address: ip}
}

func externalIP(ip string) corev1.NodeAddress {
	return corev1.NodeAddress{Type: corev1.NodeExternalIP, Address: ip}
}

func TestAllocationNodes(t *testing.T) {
	a := node("a", internalIP("10.0.0.1"), externalIP("203.0.113.1"), corev1.NodeAddress{Type: corev1.NodeHostName, Address: "198.51.100.9"})
	b := node("b", internalIP("10.0.0.2"), externalIP("203.0.113.2"), internalIP("2001:db8::2"))
	c := node("c", internalIP("10.0.0.3"), externalIP("203.0.113.2"))
	cluster := []corev1.Node{c, b, a}
	for _, tc := range []struct {
		name    string
		nodes   []corev1.Node
		ips     []string
		want    []string
		problem bool
	}{
		{name: "internal IP", nodes: cluster, ips: []string{"10.0.0.1"}, want: []string{"a"}},
		{name: "external IP", nodes: cluster, ips: []string{"203.0.113.1"}, want: []string{"a"}},
		{name: "shared address, sorted", nodes: cluster, ips: []string{"203.0.113.2"}, want: []string{"b", "c"}},
		{name: "every allocation IP", nodes: cluster, ips: []string{"10.0.0.2", "203.0.113.2"}, want: []string{"b"}},
		{name: "IPv6 normalised", nodes: cluster, ips: []string{"2001:DB8:0::2"}, want: []string{"b"}},
		{name: "unspecified and loopback name no node", nodes: cluster, ips: []string{"0.0.0.0", "127.0.0.1"}},
		{name: "hostname addresses do not count", nodes: cluster, ips: []string{"198.51.100.9"}, problem: true},
		{name: "IPs on different nodes", nodes: cluster, ips: []string{"10.0.0.1", "10.0.0.2"}, problem: true},
		{name: "unknown IP", nodes: cluster, ips: []string{"192.0.2.10"}, problem: true},
		{name: "single node needs no pin", nodes: []corev1.Node{a}, ips: []string{"192.0.2.10"}},
		{name: "no nodes", ips: []string{"192.0.2.10"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, problem := AllocationNodes(tc.nodes, tc.ips, v1alpha1.ExposureNodePort)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("nodes %v, want %v", got, tc.want)
			}
			if (problem != "") != tc.problem {
				t.Fatalf("problem %q, want problem=%v", problem, tc.problem)
			}
		})
	}
	_, problem := AllocationNodes(cluster, []string{"192.0.2.10"}, v1alpha1.ExposureHostPort)
	if !strings.Contains(problem, "192.0.2.10") || strings.Contains(problem, "externalTrafficPolicy") {
		t.Fatalf("HostPort message %q", problem)
	}
}

func TestPinsToAllocationNode(t *testing.T) {
	for _, tc := range []struct {
		ex   v1alpha1.ExposureSpec
		want bool
	}{
		{v1alpha1.ExposureSpec{Mode: v1alpha1.ExposureNodePort}, true},
		{v1alpha1.ExposureSpec{Mode: v1alpha1.ExposureNodePort, ExternalTrafficPolicy: corev1.ServiceExternalTrafficPolicyLocal}, true},
		{v1alpha1.ExposureSpec{Mode: v1alpha1.ExposureNodePort, ExternalTrafficPolicy: corev1.ServiceExternalTrafficPolicyCluster}, false},
		{v1alpha1.ExposureSpec{Mode: v1alpha1.ExposureHostPort, ExternalTrafficPolicy: corev1.ServiceExternalTrafficPolicyCluster}, true},
		{v1alpha1.ExposureSpec{Mode: v1alpha1.ExposureLoadBalancer}, false},
	} {
		if got := PinsToAllocationNode(tc.ex); got != tc.want {
			t.Fatalf("%+v: %v, want %v", tc.ex, got, tc.want)
		}
	}
}
