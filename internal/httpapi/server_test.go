package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

func handler(t *testing.T, checks map[string]Pinger, spa *fstest.MapFS) http.Handler {
	t.Helper()
	opts := Options{TrustedProxies: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}}
	if spa != nil {
		opts.SPA = spa
	}
	h, err := NewHandler(NewServer(Deps{Checks: checks}), opts)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealth(t *testing.T) {
	ok := handler(t, map[string]Pinger{"database": pinger{}}, nil)
	rec := do(ok, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) || rec.Header().Get("X-Request-Id") == "" {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}

	bad := handler(t, map[string]Pinger{"database": pinger{}, "schema": pinger{errors.New("behind: secret detail")}}, nil)
	rec = do(bad, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/health", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(body, `"degraded"`) || !strings.Contains(body, `"schema":"unavailable"`) {
		t.Fatalf("got %d %s", rec.Code, body)
	}
	if strings.Contains(body, "secret detail") {
		t.Fatalf("health leaked the cause: %s", body)
	}
}

func TestProblemJSON(t *testing.T) {
	h := handler(t, nil, &fstest.MapFS{"index.html": {Data: []byte("app")}})
	for name, tc := range map[string]struct {
		req    *http.Request
		status int
		code   string
	}{
		"unknown api path": {httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/nope", nil), 404, "not_found"},
		"wrong method":     {httptest.NewRequestWithContext(t.Context(), http.MethodDelete, "/api/health", nil), 405, "method_not_allowed"},
		"cross origin": func() struct {
			req    *http.Request
			status int
			code   string
		} {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/health", nil)
			r.Header.Set("Origin", "https://evil.example")
			return struct {
				req    *http.Request
				status int
				code   string
			}{r, 403, "cross_origin_request"}
		}(),
	} {
		rec := do(h, tc.req)
		if rec.Code != tc.status || rec.Header().Get("Content-Type") != "application/problem+json" || !strings.Contains(rec.Body.String(), `"code":"`+tc.code+`"`) {
			t.Errorf("%s: got %d %s %s", name, rec.Code, rec.Header().Get("Content-Type"), rec.Body)
		}
	}
}

type panicker struct{ *Server }

func (panicker) GetHealth(context.Context, GetHealthRequestObject) (GetHealthResponseObject, error) {
	panic("boom")
}

func TestPanicBecomesProblem(t *testing.T) {
	h, err := NewHandler(panicker{NewServer(Deps{})}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	rec := do(h, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"code":"internal"`) || strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestSPAFallback(t *testing.T) {
	spa := &fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "assets/a.js": {Data: []byte("x")}}
	h := handler(t, nil, spa)
	for path, want := range map[string]string{"/": "app", "/flow/2026": "app", "/assets/a.js": "x"} {
		rec := do(h, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%s: got %d %q", path, rec.Code, rec.Body)
		}
	}
	for _, path := range []string{"/api/nope", "/assets/missing.js"} {
		if rec := do(h, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d", path, rec.Code)
		}
	}
}

func TestClientIP(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12")}
	for name, tc := range map[string]struct {
		remote string
		xff    []string
		want   string
	}{
		"direct peer":                      {"203.0.113.9:1234", nil, "203.0.113.9"},
		"untrusted peer cannot spoof":      {"203.0.113.9:1234", []string{"1.2.3.4"}, "203.0.113.9"},
		"trusted proxy, one hop":           {"127.0.0.1:5555", []string{"198.51.100.7"}, "198.51.100.7"},
		"client-supplied prefix ignored":   {"127.0.0.1:5555", []string{"6.6.6.6, 198.51.100.7"}, "198.51.100.7"},
		"chain of trusted hops":            {"127.0.0.1:5555", []string{"198.51.100.7", "172.18.0.2"}, "198.51.100.7"},
		"trusted peer, no header":          {"127.0.0.1:5555", nil, "127.0.0.1"},
		"malformed header falls back":      {"127.0.0.1:5555", []string{"garbage"}, "127.0.0.1"},
		"ipv4-mapped ipv6 peer is trusted": {"[::ffff:127.0.0.1]:5555", []string{"198.51.100.7"}, "198.51.100.7"},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
		r.RemoteAddr = tc.remote
		for _, v := range tc.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := clientIP(r, trusted); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

type countingPinger struct{ n *int }

func (c countingPinger) Ping(context.Context) error { *c.n++; return nil }

func TestHealthProbesAreCached(t *testing.T) {
	var n int
	h := handler(t, map[string]Pinger{"database": countingPinger{&n}}, nil)
	for range 5 {
		if rec := do(h, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/health", nil)); rec.Code != http.StatusOK {
			t.Fatalf("got %d", rec.Code)
		}
	}
	if n != 1 {
		t.Fatalf("dependency probed %d times for 5 requests, want 1", n)
	}
}
