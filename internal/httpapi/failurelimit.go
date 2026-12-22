package httpapi

import (
	"sync"
	"time"
)

// maxTrackedClients bounds the limiter's memory; past it the table is reset.
const maxTrackedClients = 10000

// failureLimiter counts failed bearer attempts per client in a fixed window,
// in memory. Once a client has used its allowance, it is blocked until the
// window ends, whether or not its next token is valid.
type failureLimiter struct {
	now    func() time.Time
	max    int
	window time.Duration

	mu      sync.Mutex
	clients map[string]failureWindow
}

type failureWindow struct {
	start time.Time
	n     int
}

func newFailureLimiter(now func() time.Time, limit int, window time.Duration) *failureLimiter {
	return &failureLimiter{now: now, max: limit, window: window, clients: map[string]failureWindow{}}
}

// blocked returns how long the client must wait, or 0.
func (l *failureLimiter) blocked(client string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.clients[client]
	if !ok {
		return 0
	}
	now := l.now()
	if now.Sub(w.start) >= l.window {
		delete(l.clients, client)
		return 0
	}
	if w.n >= l.max {
		return w.start.Add(l.window).Sub(now)
	}
	return 0
}

// fail records one failed attempt.
func (l *failureLimiter) fail(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w := l.clients[client]
	if w.start.IsZero() || now.Sub(w.start) >= l.window {
		if len(l.clients) >= maxTrackedClients {
			clear(l.clients)
		}
		w = failureWindow{start: now}
	}
	w.n++
	l.clients[client] = w
}
