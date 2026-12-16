package httpserver

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Claiyc/pelican-k8s/internal/httpserver/httpservertest"
)

func TestNew(t *testing.T) {
	s := New(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout != ReadHeaderTimeout || s.IdleTimeout != IdleTimeout || s.Handler == nil {
		t.Fatalf("server %+v", s)
	}
	rec := httpservertest.NewRecorder()
	s.Handler.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	read, write, set := rec.Deadlines()
	if !set || time.Until(read) <= 0 || time.Until(read) > UnauthenticatedTimeout || !read.Equal(write) {
		t.Fatalf("deadlines %v %v %v", read, write, set)
	}
	ClearDeadlines(rec)
	if !rec.Cleared() {
		t.Fatal("deadlines not cleared")
	}
}

// serve runs handler behind LimitUnauthenticated with a short timeout.
func serve(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewUnstartedServer(LimitUnauthenticated(handler, 300*time.Millisecond))
	srv.Config.ReadHeaderTimeout = time.Second
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

// dripBody sends a request whose body arrives one byte every 100ms, and
// returns the status line, or "" when the server closed the connection first.
func dripBody(t *testing.T, addr string, n int) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: "+itoa(n)+"\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	go func() {
		for range n {
			if _, err := c.Write([]byte("a")); err != nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	line, _ := bufio.NewReader(c).ReadString('\n')
	return strings.TrimSpace(line)
}

func itoa(n int) string { return strconv.Itoa(n) }

// A request that never authenticates cannot hold the connection by sending
// its body slowly, even when the handler does not read it.
func TestSlowBodyIsCut(t *testing.T) {
	addr := serve(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	start := time.Now()
	_, _ = io.WriteString(c, "POST / HTTP/1.1\r\nHost: x\r\nContent-Length: 100000\r\n\r\n")
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	go func() {
		for {
			if _, err := c.Write([]byte("a")); err != nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	// The 404 arrives, then the server stops waiting for the rest of the body.
	if _, err := io.ReadAll(c); err != nil {
		t.Fatalf("read: %v", err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("connection held for %v", d)
	}
}

func TestSlowBodyBeforeAuthentication(t *testing.T) {
	readErr := make(chan error, 1)
	addr := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		readErr <- err
		if err != nil {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// The handler returns at the deadline, so whether net/http's default
	// answer still beats the write deadline is a race: only the read is
	// certain to fail.
	if got := dripBody(t, addr, 10); got == "HTTP/1.1 204 No Content" {
		t.Fatal("a 1s body beat the 300ms deadline")
	}
	select {
	case err := <-readErr:
		if err == nil {
			t.Fatal("the slow body was read to the end")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the handler never finished reading")
	}
}

func TestClearDeadlinesAfterAuthentication(t *testing.T) {
	addr := serve(t, func(w http.ResponseWriter, r *http.Request) {
		ClearDeadlines(w)
		if _, err := io.ReadAll(r.Body); err != nil {
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if got := dripBody(t, addr, 10); got != "HTTP/1.1 204 No Content" {
		t.Fatalf("authenticated slow body: %q", got)
	}
}
