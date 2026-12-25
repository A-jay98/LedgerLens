package llm

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// CallRecord is one request to a provider with the text that went over the
// wire, for debugging in Admin → LLM. It is kept in memory only (a bounded
// ring, lost on restart) and only while llm.capture_calls is on. The API key
// is never part of it: it travels in a header that is not recorded, and any
// copy of it inside a body is replaced.
type CallRecord struct {
	ID           int64
	Time         time.Time
	Provider     string
	Model        string
	Purpose      string
	URL          string
	Status       int // HTTP status; 0 when no response arrived
	DurationMs   int
	InputTokens  int
	OutputTokens int
	Error        string // short code, empty on success
	Failure      string // transport error text, when there was no response
	Request      string
	Response     string
	// RequestCut and ResponseCut say the text was shortened to the size limit.
	RequestCut, ResponseCut bool
}

type callMeta struct {
	Time       time.Time
	Purpose    string
	Items      int
	Usage      usage
	DurationMs int
	Error      string
}

type callLog struct {
	mu    sync.Mutex
	seq   int64
	items []CallRecord // oldest first
}

func (l *callLog) record(st *settings.Store, p Provider, m callMeta, req []byte, ex exchange) {
	if !CaptureCalls.Get(st) {
		return
	}
	limit := CaptureMaxBodyKB.Get(st) << 10
	reqText, reqCut := clip(scrub(req, p.APIKey), limit)
	respText, respCut := clip(scrub(ex.Response, p.APIKey), limit)
	failure, _ := clip(scrub([]byte(ex.Failure), p.APIKey), 2<<10)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	l.items = append(l.items, CallRecord{
		ID: l.seq, Time: m.Time, Provider: p.ID, Model: p.Model, Purpose: m.Purpose,
		URL: ex.URL, Status: ex.Status, DurationMs: m.DurationMs,
		InputTokens: m.Usage.In, OutputTokens: m.Usage.Out, Error: m.Error, Failure: failure,
		Request: reqText, Response: respText, RequestCut: reqCut, ResponseCut: respCut,
	})
	if n := CaptureMaxCalls.Get(st); len(l.items) > n {
		l.items = append([]CallRecord(nil), l.items[len(l.items)-n:]...)
	}
}

// scrub removes the API key from text a provider or the network stack echoed.
func scrub(b []byte, key string) string {
	if key = strings.TrimSpace(key); len(key) >= 8 {
		b = bytes.ReplaceAll(b, []byte(key), []byte("[redacted]"))
	}
	return string(b)
}

func clip(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	return strings.ToValidUTF8(s[:limit], ""), true
}

// RecentCalls returns the kept calls, newest first. Admin only: the text
// contains merchant names from the household's transactions.
func (s *Service) RecentCalls(ctx context.Context) ([]CallRecord, bool, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, false, err
	}
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	out := make([]CallRecord, len(s.calls.items))
	for i, c := range s.calls.items {
		out[len(out)-1-i] = c
	}
	return out, CaptureCalls.Get(s.settings), nil
}

// Call returns one kept call. It is NotFound once it has been dropped or the
// service restarted.
func (s *Service) Call(ctx context.Context, id int64) (CallRecord, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return CallRecord{}, err
	}
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	for _, c := range s.calls.items {
		if c.ID == id {
			return c, nil
		}
	}
	return CallRecord{}, apperr.NotFound()
}
