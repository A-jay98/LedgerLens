package mcpserver

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// Per-token limits: a leaked or runaway token can't flood the household's
// data or audit trail. Counted in a fixed one-minute window.
const (
	maxRequestsPerMinute = 120
	maxWritesPerMinute   = 20
)

type window struct {
	start         time.Time
	requests, wrs int
}

type limiter struct {
	mu  sync.Mutex
	now func() time.Time
	by  map[uuid.UUID]*window
}

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, by: map[uuid.UUID]*window{}}
}

// allow counts one request (and one write if write) for the token and reports
// whether it is within the limits.
func (l *limiter) allow(token uuid.UUID, write bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w := l.by[token]
	if w == nil || now.Sub(w.start) >= time.Minute {
		if len(l.by) > 1000 { // forget idle tokens
			for k, v := range l.by {
				if now.Sub(v.start) >= time.Minute {
					delete(l.by, k)
				}
			}
		}
		w = &window{start: now}
		l.by[token] = w
	}
	if write {
		if w.wrs >= maxWritesPerMinute {
			return false
		}
		w.wrs++
		return true
	}
	if w.requests >= maxRequestsPerMinute {
		return false
	}
	w.requests++
	return true
}
