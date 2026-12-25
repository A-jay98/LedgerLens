package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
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
	reqText, reqCut := prepare(req, p.APIKey, limit)
	respText, respCut := prepare(ex.Response, p.APIKey, limit)
	failure, _ := prepare([]byte(ex.Failure), p.APIKey, 2<<10)
	failure = scrubURLs(failure)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	l.items = append(l.items, CallRecord{
		ID: l.seq, Time: m.Time, Provider: p.ID, Model: p.Model, Purpose: m.Purpose,
		URL: bareURL(ex.URL), Status: ex.Status, DurationMs: m.DurationMs,
		InputTokens: m.Usage.In, OutputTokens: m.Usage.Out, Error: m.Error, Failure: failure,
		Request: reqText, Response: respText, RequestCut: reqCut, ResponseCut: respCut,
	})
	l.trim(CaptureMaxCalls.Get(st))
}

// trim keeps the newest n records. The caller holds the lock.
func (l *callLog) trim(n int) {
	if len(l.items) > n {
		l.items = l.items[len(l.items)-n:]
	}
}

// prepare turns a body into the text that is kept: cut to the limit first (so
// a 1 MiB response does not stay in memory), the API key replaced, and copied
// so the result does not pin the original buffer. It cuts a little past the
// limit before scrubbing so a key straddling the limit is still found.
func prepare(b []byte, key string, limit int) (string, bool) {
	cut := len(b) > limit
	if m := limit + len(key) + 16; len(b) > m {
		b = b[:m]
	}
	text := scrub(b, key)
	if len(text) > limit {
		text = strings.ToValidUTF8(text[:limit], "")
	}
	return strings.Clone(text), cut
}

// scrub replaces the API key, as sent and as JSON- or URL-escaped, in text a
// provider or the network stack echoed. Keys under 4 characters are not real
// keys and are left alone so the text stays readable.
func scrub(b []byte, key string) string {
	key = strings.TrimSpace(key)
	if len(key) < 4 {
		return string(b)
	}
	forms := []string{key, url.QueryEscape(key), url.PathEscape(key)}
	if j, err := json.Marshal(key); err == nil {
		forms = append(forms, string(j[1:len(j)-1]))
	}
	for _, f := range forms {
		b = bytes.ReplaceAll(b, []byte(f), []byte("[redacted]"))
	}
	return string(b)
}

// bareURL drops credentials and the query from a provider URL.
func bareURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}

// scrubURLs removes userinfo and query strings from URLs quoted in an
// error text.
func scrubURLs(s string) string {
	return urlInText.ReplaceAllStringFunc(s, bareURL)
}

var urlInText = regexp.MustCompile(`https?://[^\s"']+`)

// RecentCalls returns the kept calls (cut to llm.capture_max_calls), newest first. Admin only: the text
// contains merchant names from the household's transactions.
func (s *Service) RecentCalls(ctx context.Context) ([]CallRecord, bool, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, false, err
	}
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	s.calls.trim(CaptureMaxCalls.Get(s.settings))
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
