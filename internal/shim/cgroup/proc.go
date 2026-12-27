package cgroup

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// userHZ is the unit of the CPU times in /proc/<pid>/stat (USER_HZ), 100 on
// every architecture Linux and gVisor run on.
const userHZ = 100

// ioPair is a process's storage counters from /proc/<pid>/io.
type ioPair struct{ read, write uint64 }

// procTotals sums the processes of the container's PID namespace.
type procTotals struct {
	rss         uint64 // resident bytes
	read, write uint64 // storage bytes of /proc/<pid>/io
}

// procSample sums the processes under Proc and returns the totals and their
// CPU time in microseconds. Each process counts its own CPU time and that of
// the children it has waited for, so the time of exited processes stays in
// the sum: the shim, as PID 1, waits for the game and for orphans.
//
// Storage I/O cannot be counted that way: a reaped child's I/O moves to its
// parent's /proc/<pid>/io, and the shim's own is closed to it once it is
// non-dumpable. So each process's last counters are remembered, and those of
// a process that is gone (or whose counters fell: a new process with its PID)
// are kept in a running total, which keeps the sum from going backwards. I/O
// a process did after the last sample before it exited is not counted.
func (r *Reader) procSample() (procTotals, uint64) {
	var t procTotals
	var ticks uint64
	entries, err := os.ReadDir(r.Proc)
	if err != nil {
		return t, 0
	}
	page := uint64(os.Getpagesize()) //nolint:gosec // a page size is positive
	seen := map[string]ioPair{}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil || !e.IsDir() {
			continue
		}
		dir := filepath.Join(r.Proc, e.Name())
		ticks += cpuTicks(filepath.Join(dir, "stat"))
		t.rss += residentPages(filepath.Join(dir, "statm")) * page
		if io := readColonKeyed(filepath.Join(dir, "io")); len(io) > 0 {
			seen[e.Name()] = ioPair{io["read_bytes"], io["write_bytes"]}
		}
	}
	for pid, last := range r.ioSeen {
		if cur, ok := seen[pid]; !ok || cur.read < last.read || cur.write < last.write {
			r.ioGone.read += last.read
			r.ioGone.write += last.write
		}
	}
	r.ioSeen = seen
	t.read, t.write = r.ioGone.read, r.ioGone.write
	for _, cur := range seen {
		t.read += cur.read
		t.write += cur.write
	}
	return t, ticks * 1_000_000 / userHZ
}

// cpuTicks returns utime + stime + cutime + cstime of a /proc/<pid>/stat file.
func cpuTicks(path string) uint64 {
	b, err := os.ReadFile(path) //nolint:gosec // a /proc file under Reader.Proc
	if err != nil {
		return 0
	}
	// The command name may hold spaces and parentheses: fields start after
	// the last ')'. Counting from the state (field 3), utime is field 14.
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 15 {
		return 0
	}
	var sum uint64
	for _, v := range f[11:15] {
		n, _ := strconv.ParseUint(v, 10, 64)
		sum += n
	}
	return sum
}

// residentPages returns the resident set of a /proc/<pid>/statm file in pages.
func residentPages(path string) uint64 {
	b, err := os.ReadFile(path) //nolint:gosec // a /proc file under Reader.Proc
	if err != nil {
		return 0
	}
	f := strings.Fields(string(b))
	if len(f) < 2 {
		return 0
	}
	n, _ := strconv.ParseUint(f[1], 10, 64)
	return n
}

// readColonKeyed parses "key: value" lines (/proc/<pid>/io).
func readColonKeyed(path string) map[string]uint64 {
	out := map[string]uint64{}
	b, err := os.ReadFile(path) //nolint:gosec // a /proc file under Reader.Proc
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if n, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
			out[strings.TrimSpace(k)] = n
		}
	}
	return out
}
