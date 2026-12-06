//go:build placement

package placement

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
)

// The sandbox scenarios. hack/e2e-placement.sh with RUNTIME=gvisor installs
// runsc on the workers, creates the RuntimeClass "gvisor" and sets it as the
// default class's runtimeClassName (docs/classes.md, "Sandboxed runtimes").

// gameExec runs a shell script in the game container of pod, as kubelet's
// exec does: with the container's user, capabilities and environment, so
// with the same UID as the game process and nothing more.
func gameExec(t *testing.T, pod, script string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "kubectl", "-n", serversNS, "exec", pod, "-c", "game", "--", "sh", "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("exec in %s: %v\n%s", pod, err, out)
	}
	return string(out)
}

// requireGVisor skips a scenario that only means something under gVisor.
func requireGVisor(t *testing.T, e *env) {
	t.Helper()
	if e.runtime != "gvisor" {
		t.Skipf("runtime %s; the scenario needs RUNTIME=gvisor", e.runtime)
	}
}

// The game process cannot read the shim token (ARCHITECTURE.md 6.4): the shim,
// the only process that holds it, is non-dumpable, so a process of the game's
// UID cannot read its environment, and the game process's own environment has
// no token. Runs under every runtime.
func TestShimTokenHidden(t *testing.T) {
	e := load(t)
	s := e.newServer(t, serverOpts{})
	s.waitAgent()
	s.power("start")
	game := s.waitRunning()
	pid := strings.TrimSpace(s.readFile("/pid"))
	if pid == "" {
		t.Fatal("the game wrote no PID")
	}
	out := gameExec(t, game.Name, `
shim=
for p in /proc/[0-9]*; do
  case "$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null)" in
    "/pelican/bin/shim run "*) shim=${p#/proc/} ;;
  esac
done
echo "shim=$shim"
if [ -n "$shim" ]; then
  if cat "/proc/$shim/environ" >/dev/null 2>&1; then echo "shim-environ=readable"; else echo "shim-environ=denied"; fi
fi
if ! env=$(tr '\0' '\n' < /proc/`+pid+`/environ); then
  echo "game-environ=unreadable"
elif echo "$env" | grep -q '^PELICAN_SHIM_TOKEN='; then
  echo "game-token=present"
else
  echo "game-token=absent"
fi`)
	t.Logf("runtime %s:\n%s", e.runtime, out)
	for _, want := range []string{"shim-environ=denied", "game-token=absent"} {
		if !strings.Contains(out, want) {
			t.Errorf("want %s", want)
		}
	}
	if strings.Contains(out, "shim=\n") {
		t.Error("no shim process found in the game container")
	}
}

// Under gVisor the install Job, the agent pod and the game pod carry the
// RuntimeClass, the game runs on gVisor's kernel and the server goes through
// install, start, console and stop. The cgroup files the shim samples and the
// stats Wings reports are logged: they show what gVisor's cgroupfs provides.
func TestSandboxRuntime(t *testing.T) {
	e := load(t)
	requireGVisor(t, e)
	s := e.newServer(t, serverOpts{})

	jobs := &batchv1.JobList{}
	if err := e.c.List(context.Background(), jobs, client.InNamespace(serversNS), client.MatchingLabels{v1alpha1.LabelServerUUID: s.uuid}); err != nil {
		t.Fatal(err)
	}
	if len(jobs.Items) == 0 {
		t.Fatal("no install Job left to inspect")
	}
	for _, j := range jobs.Items {
		if rc := j.Spec.Template.Spec.RuntimeClassName; rc == nil || *rc != "gvisor" {
			t.Errorf("install Job %s: runtimeClassName %v", j.Name, rc)
		}
	}

	agent := s.waitAgent()
	c := e.console(t, s.uuid)
	c.auth()
	c.waitFor("auth success")
	s.power("start")
	game := s.waitRunning()
	for _, p := range []*corev1.Pod{agent, game} {
		if rc := p.Spec.RuntimeClassName; rc == nil || *rc != "gvisor" {
			t.Errorf("pod %s: runtimeClassName %v", p.Name, rc)
		}
	}
	// gVisor's kernel log starts with "Starting gVisor...".
	if out := gameExec(t, game.Name, "dmesg"); !strings.Contains(out, "gVisor") {
		t.Fatalf("the game container does not run on gVisor; dmesg:\n%s", out)
	}
	// The egg's done line, read from the console the gateway relays.
	c.waitOutput("Server ready", false)

	t.Logf("cgroup files in the game container:\n%s", gameExec(t, game.Name, `
cd /sys/fs/cgroup 2>/dev/null || { echo "no /sys/fs/cgroup"; exit 0; }
for f in cgroup.controllers memory.current memory.max memory.stat memory.events cpu.stat io.stat; do
  if [ -r "$f" ]; then echo "== $f"; head -n 8 "$f"; else echo "== $f: missing"; fi
done`))
	// Give the shim a few stats samples before reading what Wings reports.
	time.Sleep(15 * time.Second)
	if code, out := e.do(t, http.MethodGet, e.gateway, "/api/servers/"+s.uuid, "", nil); code == http.StatusOK {
		t.Logf("server details with utilization: %s", truncate(out, 2000))
	} else {
		t.Logf("server details: %d %s", code, truncate(out, 500))
	}

	s.power("stop")
	s.waitGamePodGone()
	if got := s.lines("/stops"); got != 1 {
		t.Fatalf("stops %d", got)
	}
}

// A game that runs out of memory under gVisor. The outcome is logged, not
// asserted: whether the shim, the pod status and Wings report the OOM kill is
// what this scenario finds out (pull request #202).
func TestSandboxOOM(t *testing.T) {
	e := load(t)
	requireGVisor(t, e)
	s := e.newServer(t, serverOpts{oom: true, crashDetection: true})
	s.waitAgent()
	c := e.console(t, s.uuid)
	c.auth()
	c.waitFor("auth success")
	s.power("start")
	// Wings' crash handler prints the exit code and the OOM flag.
	line := c.waitOutput("Out of memory:", true)
	t.Logf("Wings: %q", line)
	gs := s.gs()
	if le := gs.Status.Process.LastExit; le != nil {
		t.Logf("GameServer lastExit: code %d, oomKilled %v", le.Code, le.OOMKilled)
	} else {
		t.Log("GameServer lastExit: none (the game container did not terminate)")
	}
	if p := s.gamePod(); p != nil {
		for _, cs := range p.Status.ContainerStatuses {
			if term := cs.LastTerminationState.Terminated; term != nil {
				t.Logf("container %s: restarts %d, last termination %s (code %d)", cs.Name, cs.RestartCount, term.Reason, term.ExitCode)
			}
		}
	}
}

// waitOutput reads console frames until a "console output" line contains
// substr, and returns it. With soft, a timeout is logged and returns "".
func (c *console) waitOutput(substr string, soft bool) string {
	c.t.Helper()
	_ = c.c.SetReadDeadline(time.Now().Add(4 * time.Minute))
	var seen []string
	for {
		var m struct {
			Event string   `json:"event"`
			Args  []string `json:"args"`
		}
		if err := c.c.ReadJSON(&m); err != nil {
			msg := fmt.Sprintf("waiting for console output %q: %v; last lines: %q", substr, err, seen)
			if soft {
				c.t.Log(msg)
				return ""
			}
			c.t.Fatal(msg)
		}
		if m.Event != "console output" {
			continue
		}
		for _, a := range m.Args {
			if strings.Contains(a, substr) {
				return a
			}
			seen = append(seen, a)
			if len(seen) > 10 {
				seen = seen[1:]
			}
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
