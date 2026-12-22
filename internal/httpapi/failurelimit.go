package httpapi

import (
	"net/netip"
	"sync"
	"time"
)

// maxTrackedClients bounds the limiter's memory.
const maxTrackedClients = 10000

// failureLimiter counts failed bearer attempts per client in a fixed window,
// in memory. It only ever sees attempts whose token was invalid: a valid
// token is authenticated first and never counted or blocked.
type failureLimiter struct {
	now    func() time.Time
	limit  int
	window time.Duration

	mu      sync.Mutex
	clients map[string]failureWindow
}

type failureWindow struct {
	start time.Time
	n     int
}

func newFailureLimiter(now func() time.Time, limit int, window time.Duration) *failureLimiter {
	return &failureLimiter{now: now, limit: limit, window: window, clients: map[string]failureWindow{}}
}

// limiterKey groups an IPv6 client by its /64, which one host controls; IPv4
// and unparsable values are used as they are.
func limiterKey(client string) string {
	addr, err := netip.ParseAddr(client)
	if err != nil || addr.Is4() || addr.Is4In6() {
		return client
	}
	p, err := addr.Prefix(64)
	if err != nil {
		return client
	}
	return p.String()
}

// failed records an invalid attempt. It returns how long the client must
// wait (> 0) when it is over its allowance, or when the table is full of live
// entries and this client is new, in which case the attempt is not recorded.
func (l *failureLimiter) failed(client string) time.Duration {
	key := limiterKey(client)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.clients[key]
	if ok && now.Sub(w.start) >= l.window {
		delete(l.clients, key)
		ok = false
	}
	if !ok {
		if len(l.clients) >= maxTrackedClients {
			l.evictExpired(now)
			if len(l.clients) >= maxTrackedClients {
				return l.window // full: refuse, never wipe other clients' counts
			}
		}
		w = failureWindow{start: now}
	}
	if w.n >= l.limit {
		return w.start.Add(l.window).Sub(now)
	}
	w.n++
	l.clients[key] = w
	return 0
}

func (l *failureLimiter) evictExpired(now time.Time) {
	for k, w := range l.clients {
		if now.Sub(w.start) >= l.window {
			delete(l.clients, k)
		}
	}
}
