//go:build placement

package placement

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Claiyc/pelican-k8s/api/v1alpha1"
)

// The sandbox scenarios. hack/e2e-placement.sh with RUNTIME=gvisor installs
// runsc on the workers, creates the RuntimeClass "gvisor" and sets it as the
// default class's runtimeClassName (docs/classes.md, "Sandboxed runtimes").

// debugRun runs a shell script in an ephemeral container that targets the game
// container of pod, as docs/operations.md does for kubectl debug: it shares the
// game container's process namespace, runs with the game's UID and no
// capabilities, and has an environment of its own. It returns the output.
func (e *env) debugRun(t *testing.T, pod *corev1.Pod, script string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	pods := e.cs.CoreV1().Pods(serversNS)
	p, err := pods.Get(ctx, pod.Name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("check-%d", len(p.Spec.EphemeralContainers))
	uid := *p.Spec.SecurityContext.RunAsUser
	yes, no := true, false
	p.Spec.EphemeralContainers = append(p.Spec.EphemeralContainers, corev1.EphemeralContainer{
		TargetContainerName: "game",
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{
			Name: name, Image: installImage, ImagePullPolicy: corev1.PullIfNotPresent,
			Command: []string{"sh", "-c", script},
			SecurityContext: &corev1.SecurityContext{
				RunAsUser: &uid, RunAsNonRoot: &yes, AllowPrivilegeEscalation: &no,
				Capabilities:   &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
				SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
			},
		},
	})
	if _, err := pods.UpdateEphemeralContainers(ctx, pod.Name, p, metav1.UpdateOptions{}); err != nil {
		t.Fatalf("add debug container to %s: %v", pod.Name, err)
	}
	waitFor(t, 3*time.Minute, "debug container "+name+" finished", func() (bool, string) {
		cur, err := pods.Get(ctx, pod.Name, metav1.GetOptions{})
		if err != nil {
			return false, err.Error()
		}
		for _, st := range cur.Status.EphemeralContainerStatuses {
			if st.Name == name {
				if st.State.Terminated != nil {
					return true, ""
				}
				return false, fmt.Sprintf("state %+v", st.State)
			}
		}
		return false, "no status yet"
	})
	out, err := pods.GetLogs(pod.Name, &corev1.PodLogOptions{Container: name}).DoRaw(ctx)
	if err != nil {
		t.Fatalf("logs of %s/%s: %v", pod.Name, name, err)
	}
	return string(out)
}

// findProcs is a shell prelude for debugRun scripts: it sets $shim and $game
// to the PIDs of the shim and of the egg's game process (egg/game.sh) as the
// debug container sees them. A runtime may number them differently from the
// game container (gVisor shows the whole sandbox), so they are found by their
// command lines rather than by the PID the game writes.
const findProcs = `
shim= game=
for p in /proc/[0-9]*; do
  case "$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null)" in
    "/pelican/bin/shim run "*) shim=${p#/proc/} ;;
    "/bin/sh /game.sh"*) game=${p#/proc/} ;;
  esac
done
`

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
	// kubectl exec would start a process with the token in its environment.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "kubectl", "-n", serversNS, "exec", game.Name, "-c", "game", "--", "true").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "pelican-game-no-exec") {
		t.Errorf("kubectl exec into the game pod: err %v, output %q; want a denial by pelican-game-no-exec", err, out)
	}

	report := e.debugRun(t, game, findProcs+`
echo "shim=$shim"
if [ -n "$shim" ]; then
  if cat "/proc/$shim/environ" >/dev/null 2>&1; then echo "shim-environ=readable"; else echo "shim-environ=denied"; fi
fi
if [ -z "$game" ]; then
  echo "game-process=invisible"
elif ! env=$(tr '\0' '\n' < "/proc/$game/environ"); then
  echo "game-environ=unreadable"
elif echo "$env" | grep -q '^PELICAN_SHIM_TOKEN='; then
  echo "game-token=present"
else
  echo "game-token=absent"
fi
if env | grep -q '^PELICAN_SHIM_TOKEN='; then echo "debug-token=present"; else echo "debug-token=absent"; fi`)
	t.Logf("runtime %s:\n%s", e.runtime, report)
	if !strings.Contains(report, "debug-token=absent") {
		t.Error("the debug container's environment holds the shim token")
	}
	if strings.Contains(report, "shim=\n") && strings.Contains(report, "game-process=invisible") {
		// The runtime gave the ephemeral container no view of the game
		// container's processes: nothing more to check from here.
		if e.runtime == "runc" {
			t.Fatal("the debug container does not see the game container's processes")
		}
		t.Logf("%s: the debug container does not share the game container's process namespace", e.runtime)
		return
	}
	for _, want := range []string{"shim-environ=denied", "game-token=absent"} {
		if !strings.Contains(report, want) {
			t.Errorf("want %s", want)
		}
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
	e.requireInstallRuntimeClass(t, s.uuid)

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
	e.requireSandboxKernel(t, game)
	// The egg's done line, read from the console the gateway relays.
	c.waitOutput("Server ready", false)

	t.Logf("cgroup files seen by the game process:\n%s", e.debugRun(t, game, findProcs+cgroupReport))
	// Give the shim a few stats samples before reading what Wings reports.
	time.Sleep(15 * time.Second)
	s.requireMemoryReported()

	s.power("stop")
	s.waitGamePodGone()
	if got := s.lines("/stops"); got != 1 {
		t.Fatalf("stops %d", got)
	}
}

// requireInstallRuntimeClass checks that the server's install Jobs carry the
// gvisor RuntimeClass.
func (e *env) requireInstallRuntimeClass(t *testing.T, uuid string) {
	t.Helper()
	jobs := &batchv1.JobList{}
	if err := e.c.List(context.Background(), jobs, client.InNamespace(serversNS), client.MatchingLabels{v1alpha1.LabelServerUUID: uuid}); err != nil {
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
}

// requireSandboxKernel checks that the game pod does not run on the node's
// kernel. The debug container runs in the pod's sandbox, on the same kernel as
// the game; under gVisor that is the sentry, which reports its own release.
func (e *env) requireSandboxKernel(t *testing.T, game *corev1.Pod) {
	t.Helper()
	node := &corev1.Node{}
	if err := e.c.Get(context.Background(), client.ObjectKey{Name: game.Spec.NodeName}, node); err != nil {
		t.Fatal(err)
	}
	kernel := e.debugRun(t, game, `uname -r; cat /proc/version; dmesg 2>&1 | head -n 3`)
	t.Logf("node kernel %s; inside the game pod:\n%s", node.Status.NodeInfo.KernelVersion, kernel)
	if release, _, _ := strings.Cut(kernel, "\n"); strings.TrimSpace(release) == node.Status.NodeInfo.KernelVersion {
		t.Fatalf("the game pod runs on the node's kernel %s, not in a sandbox", release)
	}
}

// requireMemoryReported checks that Wings reports the game's memory. gVisor
// gives the container no cgroup, so the shim samples /proc.
func (s *server) requireMemoryReported() {
	s.t.Helper()
	code, out := s.e.do(s.t, http.MethodGet, s.e.gateway, "/api/servers/"+s.uuid, "", nil)
	if code != http.StatusOK {
		s.t.Fatalf("server details: %d %s", code, truncate(out, 500))
	}
	s.t.Logf("server details with utilization: %s", truncate(out, 2000))
	var details struct {
		Utilization struct {
			MemoryBytes      uint64 `json:"memory_bytes"`
			MemoryLimitBytes uint64 `json:"memory_limit_bytes"`
		} `json:"utilization"`
	}
	if err := json.Unmarshal([]byte(out), &details); err != nil {
		s.t.Fatal(err)
	}
	if details.Utilization.MemoryBytes == 0 || details.Utilization.MemoryLimitBytes == 0 {
		s.t.Errorf("Wings reports memory %d of %d bytes under gVisor", details.Utilization.MemoryBytes, details.Utilization.MemoryLimitBytes)
	}
}

// setMemoryLimit changes the server's memory limit in the fake Panel and syncs
// it, as the Panel does when an admin edits the server's build.
func (s *server) setMemoryLimit(mib int) {
	s.t.Helper()
	s.fake.Settings["build"].(map[string]any)["memory_limit"] = mib
	body, _ := json.Marshal(s.fake)
	if code, out := s.e.do(s.t, http.MethodPut, s.e.panel, "/_fake/servers/"+s.uuid, "application/json", strings.NewReader(string(body))); code != http.StatusNoContent {
		s.t.Fatalf("update the server in the fake Panel: %d %s", code, out)
	}
	if code, out := s.e.do(s.t, http.MethodPost, s.e.gateway, "/api/servers/"+s.uuid+"/sync", "", nil); code != http.StatusNoContent {
		s.t.Fatalf("sync: %d %s", code, out)
	}
}

// gameMemory returns the game container's memory limit in the pod spec and
// the one the kubelet reports as applied (status resources).
func gameMemory(p *corev1.Pod) (spec, applied string) {
	for _, c := range p.Spec.Containers {
		if c.Name == "game" {
			spec = c.Resources.Limits.Memory().String()
		}
	}
	for _, cs := range p.Status.ContainerStatuses {
		if cs.Name == "game" && cs.Resources != nil {
			applied = cs.Resources.Limits.Memory().String()
		}
	}
	return spec, applied
}

// A raised memory limit reaches the running game container. Under runc the
// kubelet resizes it in place. Under gVisor it either does too, or reports the
// resize as failed, and the operator gives the server a new game pod with the
// new limit once its process is offline (ResizePending reason ResizeError).
// Either way the game must then be able to use memory above the old limit.
// Under gVisor, MemTotal in the sandbox keeps its size from boot, so the test
// also shows that the old limit held before the resize: there a failed
// allocation only fails, while under runc it would OOM-kill the container.
func TestResizeInPlace(t *testing.T) {
	e := load(t)
	s := e.newServer(t, serverOpts{})
	s.waitAgent()
	c := e.console(t, s.uuid)
	c.auth()
	c.waitFor("auth success")
	s.power("start")
	game := s.waitRunning()
	before, _ := gameMemory(game)
	// 180 MiB is above the old limit (128 MiB and overhead) and below the new
	// one (256 MiB and overhead).
	if e.runtime == "gvisor" {
		t.Logf("before: limit %s, inside the sandbox %s", before, e.memTotal(t, game))
		c.send("send command", "alloc 180")
		if got := c.waitOutput("alloc 180 ", false); !strings.Contains(got, "failed") {
			t.Fatalf("the game used 180 MiB under a %s limit: %q", before, got)
		}
	}

	s.setMemoryLimit(256)
	outcome := s.waitResize(game, before)
	t.Logf("runtime %s: resize %s", e.runtime, outcome)
	if outcome != "in place" {
		if e.runtime == "runc" {
			t.Fatal("runc resizes in place")
		}
		s.recreateForResize(before)
		c = e.console(t, s.uuid)
		c.auth()
		c.waitFor("auth success")
	}
	if e.runtime == "gvisor" {
		t.Logf("after: inside the sandbox %s", e.memTotal(t, s.gamePod()))
	}
	c.send("send command", "alloc 180")
	got := c.waitOutput("alloc 180 ", false)
	t.Logf("runtime %s: %q", e.runtime, got)
	if !strings.Contains(got, "ok") {
		t.Fatalf("the game cannot use the raised limit: %q", got)
	}
}

// memTotal returns MemTotal as the pod's sandbox reports it.
func (e *env) memTotal(t *testing.T, p *corev1.Pod) string {
	t.Helper()
	return strings.TrimSpace(e.debugRun(t, p, `grep MemTotal /proc/meminfo`))
}

// waitResize waits until the raised limit is applied to the running game pod
// ("in place") or the kubelet reports the resize as failed.
func (s *server) waitResize(game *corev1.Pod, before string) string {
	s.t.Helper()
	var outcome string
	waitFor(s.t, 3*time.Minute, "the new limit applied or the resize failed", func() (bool, string) {
		p := s.gamePod()
		if p == nil || p.UID != game.UID {
			return false, "the game pod changed"
		}
		spec, applied := gameMemory(p)
		if spec != before && applied == spec {
			outcome = "in place"
			return true, ""
		}
		if c := s.condition(v1alpha1.ConditionResizePending); c != nil && c.Reason == "ResizeError" {
			outcome = "failed: " + c.Message
			return true, ""
		}
		return false, fmt.Sprintf("spec %s, applied %s (was %s)", spec, applied, before)
	})
	return outcome
}

// recreateForResize checks that a failed resize asked for a new game pod, and
// that the pod created after a stop and start carries the new limit.
func (s *server) recreateForResize(before string) {
	s.t.Helper()
	if c := s.condition(v1alpha1.ConditionRecreatePending); c == nil || c.Status != metav1.ConditionTrue {
		s.t.Fatalf("a failed resize must ask for a new game pod: RecreatePending %+v", c)
	}
	s.power("stop")
	s.waitGamePodGone()
	s.power("start")
	if spec, _ := gameMemory(s.waitRunning()); spec == before {
		s.t.Fatalf("the new game pod still has the old limit %s", spec)
	}
}

// A rough comparison of the runtimes on the CI runner, logged and not asserted:
// storage throughput on the server volume, a syscall-heavy loop (one syscall
// per byte), and a loop of shell arithmetic that makes no syscalls. Compare
// the lines of the runc and the gVisor job; kind on a shared VM is noisy, so
// only large differences mean something.
func TestRuntimePerformance(t *testing.T) {
	e := load(t)
	s := e.newServer(t, serverOpts{})
	s.waitAgent()
	s.power("start")
	game := s.waitRunning()
	report := e.debugRun(t, game, findProcs+`
d=/proc/$game/root/home/container
[ -d "$d" ] || { echo "the game's volume is not visible"; exit 0; }
# Milliseconds of uptime, from /proc/uptime in hundredths of a second.
# A leading zero in the fraction would make it octal.
now() { read -r up _ < /proc/uptime; f=${up#*.}; echo $(( ${up%.*} * 1000 + ${f#0} * 10 )); }
t() { label=$1; shift; s=$(now); "$@" >/dev/null 2>&1; e=$(now); echo "$label: $(( e - s )) ms"; }
t "write 128 MiB to the volume, fsync" dd if=/dev/zero of="$d/perf" bs=1M count=128 conv=fsync
t "read 128 MiB from the volume" dd if="$d/perf" of=/dev/null bs=1M
t "create and remove 1000 files" sh -c 'mkdir -p "$0/files" && i=0; while [ $i -lt 1000 ]; do : > "$0/files/$i"; i=$((i+1)); done; rm -r "$0/files"' "$d"
rm -f "$d/perf"
t "200000 one-byte reads and writes" dd if=/dev/zero of=/dev/null bs=1 count=200000
t "300000 shell additions" sh -c 'i=0; while [ $i -lt 300000 ]; do i=$((i+1)); done'`)
	t.Logf("runtime %s:\n%s", e.runtime, report)
}

// cgroupReport lists the cgroup v2 files the shim samples, as the game process
// sees them (through /proc/<pid>/root), after findProcs.
const cgroupReport = `
root=
if [ -n "$game" ] && [ -d "/proc/$game/root/sys/fs/cgroup" ]; then root=/proc/$game/root; else echo "(the game's root is not visible; the debug container's own view)"; fi
cd "$root/sys/fs/cgroup" 2>/dev/null || { echo "no /sys/fs/cgroup"; exit 0; }
for f in cgroup.controllers memory.current memory.peak memory.max memory.events memory.stat cpu.stat io.stat; do
  if [ -r "$f" ]; then echo "== $f"; head -n 8 "$f"; else echo "== $f: missing"; fi
done`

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
	t.Logf("Wings: %q", c.waitOutput("Exit code:", true))
	t.Logf("Wings: %q", c.waitOutput("Out of memory:", true))
	gs := s.gs()
	if le := gs.Status.Process.LastExit; le != nil {
		t.Logf("GameServer lastExit: code %d, oomKilled %v", le.Code, le.OOMKilled)
	} else {
		t.Log("GameServer lastExit: none (the game container did not terminate)")
	}
	if p := s.gamePod(); p != nil {
		t.Logf("cgroup files after the kill:\n%s", e.debugRun(t, p, findProcs+cgroupReport))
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
		lines, err := c.readOutput()
		if err != nil {
			msg := fmt.Sprintf("waiting for console output %q: %v; last lines: %q", substr, err, seen)
			if !soft {
				c.t.Fatal(msg)
			}
			c.t.Log(msg)
			return ""
		}
		for _, l := range lines {
			if strings.Contains(l, substr) {
				return l
			}
		}
		seen = append(seen, lines...)
		if len(seen) > 10 {
			seen = seen[len(seen)-10:]
		}
	}
}

// readOutput reads one console frame and returns its lines when it is
// "console output", none otherwise.
func (c *console) readOutput() ([]string, error) {
	var m struct {
		Event string   `json:"event"`
		Args  []string `json:"args"`
	}
	if err := c.c.ReadJSON(&m); err != nil {
		return nil, err
	}
	if m.Event != "console output" {
		return nil, nil
	}
	return m.Args, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
