package mcpserver

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestLimiter(t *testing.T) {
	now := time.Now()
	l := newLimiter(func() time.Time { return now })
	a, b := uuid.New(), uuid.New()
	for range maxWritesPerMinute {
		if !l.allow(a, true) {
			t.Fatal("refused within the limit")
		}
	}
	if l.allow(a, true) {
		t.Fatal("write over the limit allowed")
	}
	if !l.allow(a, false) || !l.allow(b, true) {
		t.Fatal("limits are per kind and per token")
	}
	now = now.Add(time.Minute)
	if !l.allow(a, true) {
		t.Fatal("window did not reset")
	}
}
