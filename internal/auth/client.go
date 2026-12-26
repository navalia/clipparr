package auth

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

// clientAddress is who sent the request. A local peer may be a reverse proxy, so the
// last X-Forwarded-For entry, the one that proxy added, is believed then.
//
// The zero address means it cannot be told.
func clientAddress(r *http.Request) netip.Addr {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	address := peer.Addr().Unmap()
	forwarded := r.Header.Values("X-Forwarded-For")
	if len(forwarded) == 0 || !isLocal(address) {
		return address
	}
	entries := strings.Split(forwarded[len(forwarded)-1], ",")
	client, err := netip.ParseAddr(strings.TrimSpace(entries[len(entries)-1]))
	if err != nil {
		return netip.Addr{}
	}
	return client.Unmap()
}

// isLocal leaves out 100.64.0.0/10, which Tailscale uses.
func isLocal(address netip.Addr) bool {
	return address.IsLoopback() || address.IsPrivate() || address.IsLinkLocalUnicast()
}

const (
	attemptLimit  = 5
	attemptWindow = 5 * time.Minute
)

// limiter slows down password guessing, per client address.
type limiter struct {
	mutex    sync.Mutex
	attempts map[netip.Addr]attempts
}

type attempts struct {
	count int
	until time.Time
}

// allow counts an attempt before the password is checked, so parallel guesses count too.
func (l *limiter) allow(client netip.Addr, now time.Time) bool {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if l.attempts == nil || len(l.attempts) >= 1000 {
		l.attempts = map[netip.Addr]attempts{}
	}
	seen := l.attempts[client]
	if now.After(seen.until) {
		seen = attempts{until: now.Add(attemptWindow)}
	}
	if seen.count >= attemptLimit {
		return false
	}
	seen.count++
	l.attempts[client] = seen
	return true
}

func (l *limiter) reset(client netip.Addr) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	delete(l.attempts, client)
}
