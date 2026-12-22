package httpapi

import (
	"testing"
	"time"
)

func TestFailureLimiterWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newFailureLimiter(func() time.Time { return now }, 3, time.Minute)
	for range 3 {
		if l.blocked("a") != 0 {
			t.Fatal("blocked too early")
		}
		l.fail("a")
	}
	if l.blocked("a") <= 0 {
		t.Fatal("not blocked after max failures")
	}
	if l.blocked("b") != 0 {
		t.Fatal("another client was blocked")
	}
	now = now.Add(time.Minute)
	if l.blocked("a") != 0 {
		t.Fatal("still blocked after the window")
	}
}
