// Package httpserver builds the HTTP servers of the gateway and the agent
// with the timeouts Wings uses (router.NewServer), so that a client cannot
// hold a connection open without credentials by sending its request or
// reading the response slowly (docs/security.md, "Connection limits").
package httpserver

import (
	"net/http"
	"time"
)

const (
	// ReadHeaderTimeout is the time a client has to send the request
	// headers. It also bounds the TLS handshake.
	ReadHeaderTimeout = 30 * time.Second
	// IdleTimeout is the time an idle keep-alive connection is kept open.
	IdleTimeout = 2 * time.Minute
	// UnauthenticatedTimeout is the time a request has to send its body and
	// read the response until ClearDeadlines lifts the deadline.
	UnauthenticatedTimeout = 30 * time.Second
)

// New returns a server for the handler. Every request gets
// UnauthenticatedTimeout to send its body and read the response; handlers
// call ClearDeadlines once a request has authenticated, and a websocket
// upgrade clears them for the websocket.
func New(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           LimitUnauthenticated(handler, UnauthenticatedTimeout),
		ReadHeaderTimeout: ReadHeaderTimeout,
		IdleTimeout:       IdleTimeout,
	}
}

// LimitUnauthenticated sets a read and a write deadline of timeout on the
// connection before next handles the request.
func LimitUnauthenticated(next http.Handler, timeout time.Duration) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SetDeadlines(w, time.Now().Add(timeout))
		next.ServeHTTP(w, r)
	})
}

// ClearDeadlines removes the deadlines of the request's connection, so that
// an authenticated request can send and receive large bodies, stream, or wait
// for a long call.
func ClearDeadlines(w http.ResponseWriter) {
	SetDeadlines(w, time.Time{})
}

// SetDeadlines sets the read and the write deadline of the request's
// connection. A ResponseWriter that does not support deadlines (tests) is
// left alone.
func SetDeadlines(w http.ResponseWriter, t time.Time) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(t)
	_ = rc.SetWriteDeadline(t)
}
