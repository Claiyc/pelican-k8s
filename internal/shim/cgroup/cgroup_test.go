package cgroup

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSample(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "cgroup.controllers", "cpu memory io")
	write(t, dir, "memory.current", "1048576\n")
	write(t, dir, "memory.max", "max\n")
	write(t, dir, "memory.stat", "anon 500000\ninactive_file 48576\n")
	write(t, dir, "cpu.stat", "usage_usec 1000000\nuser_usec 900000\n")
	write(t, dir, "io.stat", "8:0 rbytes=100 wbytes=200 rios=1 wios=2 dbytes=0 dios=0\n259:0 rbytes=5 wbytes=6\n")
	write(t, dir, "memory.events", "low 0\noom 1\noom_kill 2\n")
	write(t, dir, "netdev", `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 9999 10 0 0 0 0 0 0 9999 10 0 0 0 0 0 0
  eth0: 12345 100 0 0 0 0 0 0 67890 200 0 0 0 0 0 0
`)
	write(t, dir, "meminfo", "MemTotal:       16000000 kB\nMemFree: 1 kB\n")

	r := &Reader{Root: dir, NetDev: filepath.Join(dir, "netdev"), MemInfo: filepath.Join(dir, "meminfo")}
	if !r.Available() {
		t.Fatal("expected cgroup to be available")
	}
	started := time.Now().Add(-2 * time.Second)
	s := r.Sample(started)
	if s.MemoryBytes != 1048576-48576 {
		t.Fatalf("memory %d", s.MemoryBytes)
	}
	if s.MemoryLimitBytes != 16000000*1024 {
		t.Fatalf("limit %d", s.MemoryLimitBytes)
	}
	if s.CPUPercent != 0 {
		t.Fatalf("first sample cpu should be 0, got %v", s.CPUPercent)
	}
	if s.DiskReadBytes != 105 || s.DiskWrite != 206 {
		t.Fatalf("io %d %d", s.DiskReadBytes, s.DiskWrite)
	}
	if s.NetworkRx != 12345 || s.NetworkTx != 67890 {
		t.Fatalf("net %d %d", s.NetworkRx, s.NetworkTx)
	}
	if s.UptimeMillis < 1900 {
		t.Fatalf("uptime %d", s.UptimeMillis)
	}
	if r.OOMKills() != 2 {
		t.Fatalf("oom %d", r.OOMKills())
	}

	// Second sample: 500ms of CPU over the elapsed wall time.
	r.prevAt = time.Now().Add(-time.Second)
	write(t, dir, "cpu.stat", "usage_usec 1500000\n")
	s = r.Sample(started)
	if s.CPUPercent < 45 || s.CPUPercent > 55 {
		t.Fatalf("cpu percent %v", s.CPUPercent)
	}
	write(t, dir, "memory.max", "2147483648\n")
	if got := r.Sample(started).MemoryLimitBytes; got != 2147483648 {
		t.Fatalf("limit %d", got)
	}
}

func TestMissingFiles(t *testing.T) {
	r := &Reader{Root: t.TempDir(), NetDev: "/nonexistent", MemInfo: "/nonexistent"}
	if r.Available() {
		t.Fatal("should not be available")
	}
	s := r.Sample(time.Time{})
	if s.MemoryBytes != 0 || s.UptimeMillis != 0 || s.NetworkRx != 0 {
		t.Fatalf("expected zeros, got %+v", s)
	}
}

// writeProc creates a fake /proc process entry.
func writeProc(t *testing.T, root, pid, stat, statm, io string) {
	t.Helper()
	dir := filepath.Join(root, pid)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"stat": stat, "statm": statm, "io": io} {
		if content == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// statLine builds a /proc/<pid>/stat line with the given CPU times in ticks.
func statLine(pid, comm string, utime, stime, cutime, cstime int) string {
	return fmt.Sprintf("%s (%s) S 0 1 1 0 -1 4194560 100 0 0 0 %d %d %d %d 20 0 1 0 100 1000000 250 18446744073709551615\n", pid, comm, utime, stime, cutime, cstime)
}

// Without a cgroup (gVisor) the sample sums the container's processes:
// resident memory, CPU time including waited-for children, and storage I/O.
func TestSampleFromProc(t *testing.T) {
	root := t.TempDir()
	proc := filepath.Join(root, "proc")
	writeProc(t, proc, "1", statLine("1", "shim", 10, 5, 100, 50), "5000 1000 100 1 0 900 0\n", "rchar: 1\nread_bytes: 4096\nwrite_bytes: 8192\n")
	// A command name with a space and a parenthesis, as games have.
	writeProc(t, proc, "42", statLine("42", "my game) x", 200, 100, 0, 0), "90000 25000 300 1 0 20000 0\n", "read_bytes: 1000\nwrite_bytes: 0\n")
	writeProc(t, proc, "self", "", "", "") // not a PID
	if err := os.WriteFile(filepath.Join(root, "meminfo"), []byte("MemTotal:  1048576 kB\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &Reader{Root: filepath.Join(root, "nocgroup"), NetDev: filepath.Join(root, "missing"), MemInfo: filepath.Join(root, "meminfo"), Proc: proc, UseProc: true}
	if r.Available() {
		t.Fatal("no cgroup hierarchy at Root")
	}
	st := r.Sample(time.Time{})
	page := uint64(os.Getpagesize())
	if st.MemoryBytes != 26000*page || st.MemoryLimitBytes != 1<<30 || st.DiskReadBytes != 5096 || st.DiskWrite != 8192 {
		t.Fatalf("sample %+v", st)
	}
	if r.prevCPUUsec != (165+300)*1_000_000/userHZ {
		t.Fatalf("CPU %d µs", r.prevCPUUsec)
	}
	if r.OOMKills() != 0 {
		t.Fatal("no OOM counter without a cgroup")
	}
	// One second later the game has used another 50 ticks (0.5 s): 50 %.
	writeProc(t, proc, "42", statLine("42", "my game) x", 230, 120, 0, 0), "90000 25000 300 1 0 20000 0\n", "")
	r.prevAt = r.prevAt.Add(-time.Second)
	if st := r.Sample(time.Time{}); st.CPUPercent < 45 || st.CPUPercent > 55 {
		t.Fatalf("CPU %.1f %%, want about 50", st.CPUPercent)
	}
}

func TestCPUTicksMalformed(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"noparen": "1 shim S 0", "short": "1 (shim) S 0 1"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := cpuTicks(p); got != 0 {
			t.Errorf("%s: %d ticks", name, got)
		}
	}
	if cpuTicks(filepath.Join(dir, "missing")) != 0 || residentPages(filepath.Join(dir, "missing")) != 0 {
		t.Error("missing files read as zero")
	}
	empty := &Reader{Proc: filepath.Join(dir, "absent"), UseProc: true}
	if tot, usec := empty.procSample(); tot != (procTotals{}) || usec != 0 {
		t.Errorf("absent /proc: %+v %d", tot, usec)
	}
}

// Storage I/O does not go backwards when a process exits (its I/O moves to a
// parent whose counters the shim cannot read) or when its PID is reused.
func TestProcIOKeepsExitedProcesses(t *testing.T) {
	proc := filepath.Join(t.TempDir(), "proc")
	stat := statLine("1", "shim", 0, 0, 0, 0)
	writeProc(t, proc, "1", stat, "1 1 0 0 0 0 0\n", "")
	writeProc(t, proc, "42", statLine("42", "game", 0, 0, 0, 0), "1 1 0 0 0 0 0\n", "read_bytes: 1000\nwrite_bytes: 300\n")
	r := &Reader{Proc: proc, UseProc: true}
	if tot, _ := r.procSample(); tot.read != 1000 || tot.write != 300 {
		t.Fatalf("first sample %+v", tot)
	}
	if err := os.RemoveAll(filepath.Join(proc, "42")); err != nil {
		t.Fatal(err)
	}
	writeProc(t, proc, "43", statLine("43", "game", 0, 0, 0, 0), "1 1 0 0 0 0 0\n", "read_bytes: 500\nwrite_bytes: 0\n")
	if tot, _ := r.procSample(); tot.read != 1500 || tot.write != 300 {
		t.Fatalf("after the game restarted: %+v, want 1500/300", tot)
	}
	// PID 43 reused by a new process with smaller counters.
	writeProc(t, proc, "43", statLine("43", "game", 0, 0, 0, 0), "1 1 0 0 0 0 0\n", "read_bytes: 20\nwrite_bytes: 0\n")
	if tot, _ := r.procSample(); tot.read != 1520 || tot.write != 300 {
		t.Fatalf("after a PID was reused: %+v, want 1520/300", tot)
	}
}
