package sftprelay

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestPendingConns(t *testing.T) {
	var p pendingConns
	for i := range 2 {
		if !p.acquire("a", 3, 2) {
			t.Fatalf("connection %d from a refused", i+1)
		}
	}
	if p.acquire("a", 3, 2) {
		t.Fatal("third from a accepted over the per-address limit")
	}
	if !p.acquire("b", 3, 2) {
		t.Fatal("b refused")
	}
	if p.acquire("c", 3, 2) {
		t.Fatal("c accepted over the total limit")
	}
	p.release("a")
	if !p.acquire("c", 3, 2) {
		t.Fatal("c refused after a slot was released")
	}
	p.release("a")
	p.release("b")
	p.release("c")
	if p.total != 0 || len(p.byKey) != 0 {
		t.Fatalf("not empty after releasing everything: %d %v", p.total, p.byKey)
	}
}

func TestConnectionKey(t *testing.T) {
	for addr, want := range map[string]string{
		"203.0.113.7:51000":            "203.0.113.7",
		"[::ffff:203.0.113.7]:51000":   "203.0.113.7",
		"[2001:db8:1:2:3:4:5:6]:51000": "2001:db8:1:2::/64",
		"[2001:db8:1:2:ff::1%eth0]:1":  "2001:db8:1:2::/64",
		"not-an-address":               "not-an-address",
		"[fe80::1%eth0]:22":            "fe80::/64",
	} {
		if got := connectionKey(fakeAddr(addr)); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
}

type fakeAddr string

func (a fakeAddr) Network() string { return "tcp" }
func (a fakeAddr) String() string  { return string(a) }

func TestAcceptBackoff(t *testing.T) {
	var d time.Duration
	var got []time.Duration
	for range 10 {
		d = acceptBackoff(d)
		got = append(got, d)
	}
	if got[0] != 5*time.Millisecond || got[1] != 10*time.Millisecond || got[9] != time.Second {
		t.Fatalf("backoff %v", got)
	}
}

func TestEveryMinute(t *testing.T) {
	var e everyMinute
	now := time.Now()
	if !e.allow(now) || e.allow(now.Add(59*time.Second)) || !e.allow(now.Add(61*time.Second)) {
		t.Fatal("not once a minute")
	}
}

// serveRelay runs the relay's accept loop on a local listener, with password
// logins that check passwd under the handshake's context.
func serveRelay(t *testing.T, r *Relay, passwd func(ctx context.Context) error) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	hostKey := mustSigner(t)
	conf := func(hctx context.Context) *ssh.ServerConfig {
		c := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			if passwd != nil {
				return nil, passwd(hctx)
			}
			return nil, errors.New("no")
		}}
		c.AddHostKey(hostKey)
		return c
	}
	done := make(chan struct{})
	go func() { _ = r.serve(ctx, ln, conf); close(done) }()
	t.Cleanup(func() { ln.Close(); <-done })
	return ln.Addr().String()
}

// silent opens a connection that never speaks.
func silent(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// closedWithin returns what the relay sent on c and whether it closed c
// within wait.
func closedWithin(c net.Conn, wait time.Duration) (sent []byte, closed bool) {
	_ = c.SetReadDeadline(time.Now().Add(wait))
	sent, err := io.ReadAll(c)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return sent, false
	}
	return sent, true
}

// A client that never completes the SSH handshake is disconnected.
func TestHandshakeTimeout(t *testing.T) {
	addr := serveRelay(t, &Relay{HandshakeTimeout: 300 * time.Millisecond, Log: slog.Default()}, nil)
	start := time.Now()
	sent, closed := closedWithin(silent(t, addr), 5*time.Second)
	if !closed {
		t.Fatal("silent connection still open")
	}
	if d := time.Since(start); d < 250*time.Millisecond || d > 3*time.Second {
		t.Fatalf("closed after %v", d)
	}
	if len(sent) == 0 {
		t.Fatal("the relay never sent its SSH banner")
	}
}

// Connections over the per-address limit are closed at once, before the SSH
// banner; a slot frees when a pending connection ends.
func TestPendingLimitPerIP(t *testing.T) {
	addr := serveRelay(t, &Relay{HandshakeTimeout: time.Minute, MaxPendingPerIP: 2, Log: slog.Default()}, nil)
	first, second := silent(t, addr), silent(t, addr)
	for _, c := range []net.Conn{first, second} {
		// The banner shows the relay accepted it.
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err != nil {
			t.Fatalf("pending connection within the limit: %v", err)
		}
	}
	if sent, closed := closedWithin(silent(t, addr), 5*time.Second); !closed || len(sent) != 0 {
		t.Fatalf("third connection: closed=%v sent=%q", closed, sent)
	}
	first.Close()
	// The slot is free once the relay noticed the close.
	deadline := time.Now().Add(5 * time.Second)
	for {
		c := silent(t, addr)
		_ = c.SetReadDeadline(time.Now().Add(time.Second))
		if n, _ := c.Read(make([]byte, 1)); n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no slot after a pending connection closed")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestPendingLimitTotal(t *testing.T) {
	addr := serveRelay(t, &Relay{HandshakeTimeout: time.Minute, MaxPending: 1, MaxPendingPerIP: 5, Log: slog.Default()}, nil)
	c := silent(t, addr)
	_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if _, closed := closedWithin(silent(t, addr), 5*time.Second); !closed {
		t.Fatal("connection over the total limit kept open")
	}
}

// failingListener fails every Accept until it is closed.
type failingListener struct {
	net.Listener
	calls  atomic.Int32
	closed chan struct{}
}

func (l *failingListener) Accept() (net.Conn, error) {
	l.calls.Add(1)
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	default:
		return nil, errors.New("accept4: too many open files")
	}
}

// A failing Accept, as when the process is out of file descriptors, is
// retried with a backoff instead of in a tight loop.
func TestAcceptErrorsBackOff(t *testing.T) {
	l := &failingListener{closed: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r := &Relay{Log: slog.New(slog.DiscardHandler)}
	go func() {
		_ = r.serve(ctx, l, func(context.Context) *ssh.ServerConfig { return &ssh.ServerConfig{} })
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	<-done
	// 5+10+20+40+80 ms: about six calls in 200ms, not thousands.
	if n := l.calls.Load(); n > 10 {
		t.Fatalf("%d Accept calls in 200ms", n)
	}
}

// A login still waiting for the Panel when the handshake deadline passes is
// cancelled with it, so its pending slot is not held longer.
func TestAuthenticationEndsWithTheHandshake(t *testing.T) {
	ended := make(chan time.Duration, 1)
	addr := serveRelay(t, &Relay{HandshakeTimeout: 300 * time.Millisecond, Log: slog.Default()}, func(ctx context.Context) error {
		start := time.Now()
		<-ctx.Done() // the Panel never answers
		ended <- time.Since(start)
		return ctx.Err()
	})
	go func() {
		c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "u.12345678", Auth: []ssh.AuthMethod{ssh.Password("x")}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second}) //nolint:gosec // test server
		if err == nil {
			_ = c.Close()
		}
	}()
	select {
	case d := <-ended:
		// Without the handshake bound the Panel call runs to its own 15s
		// timeout; the slack past 300ms is for waking up after the deadline
		// on a busy runner, which made an exact 300ms bound flaky.
		if d > 300*time.Millisecond+time.Second {
			t.Fatalf("authentication ran %v past a 300ms handshake", d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("authentication outlived the handshake deadline")
	}
}
