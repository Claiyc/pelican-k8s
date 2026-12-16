package v1alpha1

import (
	"os"
	"strings"
	"testing"
)

func TestCheckServerDirMount(t *testing.T) {
	// 255 characters but 509 bytes: the CRD's maxLength counts characters.
	unicode255 := "/" + strings.Repeat("é", 254)
	for _, p := range []string{"/data", "/config", "/opt/game/saves", "/pelicanx", "/tmpdata", "/home/other", "/...", unicode255} {
		if err := CheckServerDirMount(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	for _, p := range []string{
		"", "data", "/", "/data/", "//data", "/data/../etc", "/data/.", "/" + strings.Repeat("a", 255), "/" + strings.Repeat("é", 255),
		"/home", "/home/container", "/home/container/world", "/pelican", "/pelican/bin", "/etc", "/etc/game",
		"/tmp", "/tmp/x", "/proc", "/sys/fs", "/dev/shm",
	} {
		if CheckServerDirMount(p) == nil {
			t.Errorf("%q accepted", p)
		}
	}
}

// The CRD rule repeats ServerDirMountReserved: keep them in step.
func TestServerDirMountCRDRule(t *testing.T) {
	raw, err := os.ReadFile("../../charts/pelican-k8s/crds/pelican-k8s.io_gameserverclasses.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// controller-gen folds long rules: compare without whitespace.
	crd := strings.Join(strings.Fields(string(raw)), "")
	list := "['" + strings.Join(ServerDirMountReserved, "','") + "']"
	if !strings.Contains(crd, list+".all(r,") {
		t.Fatalf("the serverDirMounts rule does not list %s", list)
	}
}
