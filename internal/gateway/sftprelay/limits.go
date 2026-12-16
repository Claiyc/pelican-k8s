package sftprelay

import (
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Defaults for the connections that have not finished the SSH handshake,
// authentication included. They are Wings' SFTP server defaults.
const (
	DefaultHandshakeTimeout = 2 * time.Minute
	DefaultMaxPending       = 128
	DefaultMaxPendingPerIP  = 16
)

// pendingConns counts the connections in the handshake, in total and per
// client address.
type pendingConns struct {
	mu    sync.Mutex
	total int
	byKey map[string]int
}

// acquire counts a connection from key unless that would exceed total
// connections in all or perKey for the key.
func (p *pendingConns) acquire(key string, total, perKey int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.total >= total || p.byKey[key] >= perKey {
		return false
	}
	if p.byKey == nil {
		p.byKey = map[string]int{}
	}
	p.total++
	p.byKey[key]++
	return true
}

// release uncounts a connection that acquire counted.
func (p *pendingConns) release(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.total--
	if p.byKey[key] <= 1 {
		delete(p.byKey, key)
	} else {
		p.byKey[key]--
	}
}

// connectionKey is the address a connection is counted under: the client IP,
// or its /64 for IPv6, where one client usually holds the whole prefix.
func connectionKey(addr net.Addr) string {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	ip = ip.Unmap().WithZone("")
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// acceptBackoff returns how long to wait after a failed Accept: it fails at
// once while the process is out of file descriptors, so retrying at once
// would only spin.
func acceptBackoff(prev time.Duration) time.Duration {
	if prev == 0 {
		return 5 * time.Millisecond
	}
	return min(2*prev, time.Second)
}

// everyMinute lets through at most one call a minute, for logs an attacker
// could otherwise flood.
type everyMinute struct{ last atomic.Int64 }

func (e *everyMinute) allow(now time.Time) bool {
	last := e.last.Load()
	if last != 0 && now.UnixNano()-last < int64(time.Minute) {
		return false
	}
	return e.last.CompareAndSwap(last, now.UnixNano())
}
