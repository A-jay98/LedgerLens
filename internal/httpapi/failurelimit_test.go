package httpapi

import (
	"fmt"
	"testing"
	"time"
)

func TestFailureLimiterWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newFailureLimiter(func() time.Time { return now }, 3, time.Minute)
	for range 3 {
		if l.failed("a") != 0 {
			t.Fatal("blocked too early")
		}
	}
	if l.failed("a") <= 0 {
		t.Fatal("not blocked after the allowance")
	}
	if l.failed("b") != 0 {
		t.Fatal("another client was blocked")
	}
	now = now.Add(time.Minute)
	if l.failed("a") != 0 {
		t.Fatal("still blocked after the window")
	}
}

func TestFailureLimiterGroupsIPv6By64(t *testing.T) {
	l := newFailureLimiter(time.Now, 2, time.Minute)
	l.failed("2001:db8:1:2::1")
	l.failed("2001:db8:1:2:ffff::9")
	if l.failed("2001:db8:1:2:1::5") == 0 {
		t.Fatal("hosts of one /64 should share a counter")
	}
	if l.failed("2001:db8:1:3::1") != 0 {
		t.Fatal("another /64 was blocked")
	}
	l.failed("192.0.2.1")
	l.failed("192.0.2.1")
	if l.failed("192.0.2.2") != 0 {
		t.Fatal("IPv4 addresses must stay separate")
	}
}

func TestFailureLimiterFullTable(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newFailureLimiter(func() time.Time { return now }, 1, time.Minute)
	l.failed("attacker")
	if l.failed("attacker") == 0 {
		t.Fatal("attacker not blocked")
	}
	for i := range maxTrackedClients - 1 {
		l.failed(fmt.Sprintf("c%d", i))
	}
	// Full of live entries: a new client is refused, nobody's count is wiped.
	if l.failed("new") == 0 {
		t.Fatal("a new client was admitted to a full table")
	}
	if l.failed("attacker") == 0 {
		t.Fatal("the attacker's counter was wiped")
	}
	// Once entries expire, room is made.
	now = now.Add(time.Minute)
	if l.failed("new") != 0 {
		t.Fatal("expired entries were not evicted")
	}
}
