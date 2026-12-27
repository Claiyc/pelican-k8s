// Command shim is PID 1 of every game container and the helper for the
// prepare, probe and install Job containers. See ARCHITECTURE.md section 6.4.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/Claiyc/pelican-k8s/internal/shim/cgroup"
	"github.com/Claiyc/pelican-k8s/internal/shim/prepare"
	"github.com/Claiyc/pelican-k8s/internal/shim/protocol"
	"github.com/Claiyc/pelican-k8s/internal/shim/supervisor"
	"github.com/Claiyc/pelican-k8s/internal/version"
)

func usage() {
	fmt.Fprintf(os.Stderr, `pelican-k8s shim %s

Usage:
  shim run       --agent HOST:PORT [--agent-ca PATH] [--argv-file PATH] [--dir DIR] [--tmp DIR] [--ready-file PATH] [--ready-addr ADDR] [--grace-period D] [--ring-size N] -- [argv...]
  shim ready     [--file PATH]
  shim prepare   [--bin PATH --shared DIR] [--data DIR --uuid UUID]
  shim probe     --out PATH [--passwd PATH --group PATH --name NAME --home DIR --uid N --gid N] [-- argv...]
  shim install-run --log PATH --exit PATH [--chown UID:GID --chown-path DIR] -- command args...
  shim version
`, version.Version)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	slog.SetDefault(logger)
	var err error
	switch os.Args[1] {
	case "run":
		err = runCmd(os.Args[2:], logger)
	case "ready":
		err = readyCmd(os.Args[2:])
	case "prepare":
		err = prepareCmd(os.Args[2:])
	case "probe":
		err = probeCmd(os.Args[2:])
	case "install-run":
		err = installRunCmd(os.Args[2:])
	case "version":
		fmt.Println(version.Version)
	default:
		usage()
	}
	if err != nil {
		logger.Error("shim failed", "command", os.Args[1], "error", err)
		os.Exit(1)
	}
}

func splitDashDash(args []string) (flags, rest []string) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

func runCmd(args []string, logger *slog.Logger) error {
	// The game process runs as the same UID. Non-dumpable, the shim's memory,
	// environment and file descriptors are closed to it (no ptrace, no
	// /proc/1/environ, /proc/1/mem or /proc/1/fd), so it cannot read the token.
	if err := unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0); err != nil {
		return fmt.Errorf("make the shim non-dumpable: %w", err)
	}
	token := os.Getenv(protocol.TokenEnv)
	if token == "" {
		return fmt.Errorf("%s is not set", protocol.TokenEnv)
	}
	_ = os.Unsetenv(protocol.TokenEnv)

	o, noStats := runOptions(args)
	o.Token = []byte(token)
	o.PodUID = os.Getenv("PELICAN_POD_UID")
	o.Stdout = os.Stdout
	o.Logger = logger
	if !noStats {
		cg := cgroup.New()
		if !cg.Available() {
			// gVisor, for one, gives the container no cgroup hierarchy.
			logger.Info("cgroup v2 not available, stats from /proc")
			cg.UseProc = true
		}
		o.Cgroup = cg
	}
	return supervisor.New(o).Run(context.Background())
}

// runOptions parses the flags of "shim run" and the argv after "--" into the
// supervisor options, leaving the token, pod UID, output and logger to the
// caller. It also reports --no-stats.
func runOptions(args []string) (supervisor.Options, bool) {
	flags, rest := splitDashDash(args)
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	agent := fs.String("agent", "127.0.0.1:8082", "the agent's shim address (host:port)")
	agentCA := fs.String("agent-ca", "", "CA bundle; connect to the agent over TLS and verify its certificate for the --agent host")
	readyFile := fs.String("ready-file", "/pelican/run/ready", "file present while the process is running (empty disables)")
	readyAddr := fs.String("ready-addr", "", "TCP address listened on while the process is running (empty disables)")
	gracePeriod := fs.Duration("grace-period", 660*time.Second, "the pod's termination grace period")
	argvFile := fs.String("argv-file", "/pelican/etc/argv", "JSON array with the image entrypoint, used when no argv follows --")
	dir := fs.String("dir", "/home/container", "working directory of the process")
	tmp := fs.String("tmp", "/tmp", "directory emptied before each start (empty disables)")
	ring := fs.Int("ring-size", 1<<20, "output ring buffer size in bytes")
	stats := fs.Duration("stats-interval", 2*time.Second, "resource sampling interval")
	grace := fs.Duration("kill-grace", 10*time.Second, "SIGTERM to SIGKILL grace when the shim is terminated")
	noStats := fs.Bool("no-stats", false, "disable cgroup sampling")
	_ = fs.Parse(flags)

	return supervisor.Options{Agent: *agent, AgentCA: *agentCA, ReadyFile: *readyFile, ReadyAddr: *readyAddr, GracePeriod: *gracePeriod, Argv: rest, ArgvFile: *argvFile, Dir: *dir, TmpDir: *tmp, RingSize: *ring, StatsInterval: *stats, KillGrace: *grace}, *noStats
}

// readyCmd succeeds while the readiness file exists, that is while the agent
// reports the process running. The game container's readiness probe dials
// --ready-addr instead: an exec probe would carry the shim token.
func readyCmd(args []string) error {
	fs := flag.NewFlagSet("ready", flag.ExitOnError)
	file := fs.String("file", "/pelican/run/ready", "readiness file")
	_ = fs.Parse(args)
	if _, err := os.Stat(*file); err != nil {
		return fmt.Errorf("not ready: %w", err)
	}
	return nil
}

func prepareCmd(args []string) error {
	fs := flag.NewFlagSet("prepare", flag.ExitOnError)
	bin := fs.String("bin", "", "destination for the shim binary (empty skips the copy)")
	shared := fs.String("shared", "", "the game pod's /pelican emptyDir (empty skips it)")
	data := fs.String("data", "", "PVC root to lay out (empty skips it)")
	uuid := fs.String("uuid", os.Getenv("PELICAN_SERVER_UUID"), "server uuid")
	_ = fs.Parse(args)
	return prepare.Layout{Bin: *bin, Shared: *shared, Data: *data, UUID: *uuid}.Run()
}

func probeCmd(args []string) error {
	flags, rest := splitDashDash(args)
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	out := fs.String("out", "/pelican/etc/argv", "argv output file")
	passwd := fs.String("passwd", "", "generated passwd file (empty skips)")
	group := fs.String("group", "", "generated group file (empty skips)")
	name := fs.String("name", "container", "user name")
	home := fs.String("home", "/home/container", "home directory")
	uid := fs.Int("uid", os.Getuid(), "uid")
	gid := fs.Int("gid", os.Getgid(), "gid")
	root := fs.String("root", "/", "filesystem root to inspect")
	_ = fs.Parse(flags)
	return prepare.Probe{Root: *root, ArgvOut: *out, PasswdOut: *passwd, GroupOut: *group, Name: *name, Home: *home, UID: *uid, GID: *gid, Argv: rest}.Run()
}

func installRunCmd(args []string) error {
	flags, rest := splitDashDash(args)
	fs := flag.NewFlagSet("install-run", flag.ExitOnError)
	logf := fs.String("log", "/pelican/install/output.log", "output log file")
	exitf := fs.String("exit", "/pelican/install/exit-code", "exit code file")
	chown := fs.String("chown", "", "UID:GID to chown the server directory to after the script")
	chownPath := fs.String("chown-path", "/mnt/server", "directory to chown")
	dir := fs.String("dir", "/", "working directory")
	_ = fs.Parse(flags)
	r := prepare.InstallRun{Argv: rest, LogFile: *logf, ExitFile: *exitf, Dir: *dir, Stdout: os.Stdout}
	if *chown != "" {
		u, g, ok := strings.Cut(*chown, ":")
		if !ok {
			return fmt.Errorf("invalid --chown %q", *chown)
		}
		var err error
		if r.UID, err = strconv.Atoi(u); err != nil {
			return err
		}
		if r.GID, err = strconv.Atoi(g); err != nil {
			return err
		}
		r.ChownPath = *chownPath
	}
	code, err := r.Run(context.Background())
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "install script exited with code %d\n", code)
	return nil
}
