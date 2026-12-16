// Package httpservertest records the connection deadlines handlers set
// through http.ResponseController.
package httpservertest

import (
	"net/http/httptest"
	"sync"
	"time"
)

// Recorder is an httptest.ResponseRecorder that records the deadlines set on
// it.
type Recorder struct {
	*httptest.ResponseRecorder
	mu            sync.Mutex
	read, written []time.Time
}

// NewRecorder returns an empty Recorder.
func NewRecorder() *Recorder { return &Recorder{ResponseRecorder: httptest.NewRecorder()} }

// SetReadDeadline records t.
func (r *Recorder) SetReadDeadline(t time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.read = append(r.read, t)
	return nil
}

// SetWriteDeadline records t.
func (r *Recorder) SetWriteDeadline(t time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.written = append(r.written, t)
	return nil
}

// Deadlines returns the last read and write deadline set and whether both
// were set at all.
func (r *Recorder) Deadlines() (read, write time.Time, set bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.read) == 0 || len(r.written) == 0 {
		return time.Time{}, time.Time{}, false
	}
	return r.read[len(r.read)-1], r.written[len(r.written)-1], true
}

// Cleared reports whether the last deadlines set removed both deadlines.
func (r *Recorder) Cleared() bool {
	read, write, set := r.Deadlines()
	return set && read.IsZero() && write.IsZero()
}
