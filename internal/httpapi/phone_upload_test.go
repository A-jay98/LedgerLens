package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// bearerCall sends a request with exactly the given headers: no cookie unless
// the caller adds one through header "Cookie".
func (a *app) bearerCall(t *testing.T, method, path string, body []byte, headers ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	for _, h := range headers {
		req.Header.Add(h[0], h[1])
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func bearer(tok string) [2]string { return [2]string{"Authorization", "Bearer " + tok} }

// mintToken creates a capture token as the signed-in user and returns its id and secret.
func (a *app) mintToken(t *testing.T) (uuid.UUID, string) {
	t.Helper()
	rec := a.call(t, http.MethodPost, "/api/me/device-tokens", `{"name":"Phone","scopes":["capture"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint token: %d %s", rec.Code, rec.Body)
	}
	c := decode[DeviceTokenCreated](t, rec)
	return c.Token.Id, c.Secret
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func TestBearerUploadMarksShortcutAndAuditsTheToken(t *testing.T) {
	a := importsApp(t)
	tokID, secret := a.mintToken(t)

	logs := &syncBuffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	rec := a.bearerCall(t, http.MethodPost, "/api/uploads?filename=Oct.pdf", []byte("FAKE"), bearer(secret))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("bearer upload: %d %s", rec.Code, rec.Body)
	}
	if up := decode[Import](t, rec); up.Via != ImportVia("shortcut") {
		t.Fatalf("via = %q", up.Via)
	}
	var after string
	if err := a.pool.QueryRow(t.Context(),
		`SELECT after::text FROM audit_event WHERE action = 'import.upload'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after, tokID.String()) || !strings.Contains(after, "shortcut") {
		t.Fatalf("audit does not name the token: %s", after)
	}
	// Failures log and answer without echoing the secret.
	bad := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("FAKE"), bearer(secret+"x"))
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", bad.Code)
	}
	for name, s := range map[string]string{"logs": logs.String(), "response": rec.Body.String() + bad.Body.String()} {
		if strings.Contains(s, secret) || strings.Contains(s, "llt_") {
			t.Errorf("token appears in %s: %s", name, s)
		}
	}
	var n int
	if err := a.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE after::text LIKE '%llt_%' OR before::text LIKE '%llt_%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("token in audit rows: %d %v", n, err)
	}
}

func TestBearerTokenReachesOnlyTheUploadRoute(t *testing.T) {
	a := importsApp(t)
	_, secret := a.mintToken(t)
	spec, err := GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	roles, err := ParseRoles(spec)
	if err != nil {
		t.Fatal(err)
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	checked := 0
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			rs := roles[op.OperationID]
			concrete := "/api" + param.ReplaceAllString(path, uuid.NewString())
			rec := a.bearerCall(t, method, concrete, nil, bearer(secret))
			isToken := false
			public := false
			for _, r := range rs {
				isToken = isToken || r == "token_capture"
				public = public || r == "public"
			}
			switch {
			case isToken, public:
				if rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
					t.Errorf("%s %s: device token refused (%d)", method, path, rec.Code)
				}
			default:
				checked++
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s %s: status %d, want 403", method, path, rec.Code)
				}
			}
		}
	}
	if checked < 20 {
		t.Fatalf("only %d routes checked", checked)
	}
}

func TestBearerDenials(t *testing.T) {
	a := importsApp(t)
	tokID, secret := a.mintToken(t)
	revokedID, revoked := a.mintToken(t)
	if rec := a.call(t, http.MethodDelete, "/api/me/device-tokens/"+revokedID.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	for name, hdr := range map[string][][2]string{
		"revoked":         {bearer(revoked)},
		"unknown":         {bearer("llt_" + strings.Repeat("a", 43))},
		"no prefix":       {bearer("abc")},
		"empty bearer":    {{"Authorization", "Bearer "}},
		"basic scheme":    {{"Authorization", "Basic " + secret}},
		"bare token":      {{"Authorization", secret}},
		"two headers":     {bearer(secret), bearer(secret)},
		"huge":            {bearer("llt_" + strings.Repeat("a", 500))},
		"token with junk": {{"Authorization", "Bearer " + secret + " extra"}},
	} {
		rec := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("FAKE"), hdr...)
		if rec.Code != http.StatusUnauthorized || problemCode(t, rec) != CodeUnauthenticated {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A disabled user's token stops working.
	if _, err := a.pool.Exec(t.Context(), `UPDATE app_user SET status = 'disabled'`); err != nil {
		t.Fatal(err)
	}
	if rec := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("FAKE"), bearer(secret)); rec.Code != http.StatusUnauthorized {
		t.Errorf("disabled user: %d", rec.Code)
	}
	_ = tokID
	var n int
	if err := a.pool.QueryRow(t.Context(), `SELECT count(*) FROM statement_file`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a denied request stored a file: %d %v", n, err)
	}
}

func TestBearerNeverFallsBackToTheCookie(t *testing.T) {
	a := importsApp(t)
	_, secret := a.mintToken(t)
	cookie := func() [2]string {
		var parts []string
		for k, v := range a.jar {
			parts = append(parts, k+"="+v)
		}
		return [2]string{"Cookie", strings.Join(parts, "; ")}
	}
	// A valid session cookie plus a bad bearer: 401, not the session's access.
	rec := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("FAKE"), bearer("llt_nope"), cookie())
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad bearer + good cookie: %d %s", rec.Code, rec.Body)
	}
	// A valid bearer plus a valid cookie acts as the device only: a session-only route is 403.
	rec = a.bearerCall(t, http.MethodGet, "/api/me", nil, bearer(secret), cookie())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("bearer + cookie on /api/me: %d %s", rec.Code, rec.Body)
	}
	// The cookie alone still works.
	if rec := a.bearerCall(t, http.MethodGet, "/api/me", nil, cookie()); rec.Code != http.StatusOK {
		t.Fatalf("cookie alone: %d", rec.Code)
	}
	// The session cookie is not cleared by a failed bearer request.
	rec = a.bearerCall(t, http.MethodGet, "/api/me", nil, bearer("llt_nope"), cookie())
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("a bearer request touched cookies")
	}
}

func TestFailedBearersAreRateLimitedButValidTokensNever(t *testing.T) {
	a := importsApp(t)
	_, secret := a.mintToken(t)
	_, other := a.mintToken(t)
	for i := range maxBearerFailures {
		if rec := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("x"), bearer("llt_bad")); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
	}
	rec := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("x"), bearer("llt_bad"))
	if rec.Code != http.StatusTooManyRequests || problemCode(t, rec) != CodeRateLimited || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("invalid token over the allowance: %d %s", rec.Code, rec.Body)
	}
	// Valid tokens still work while the IP is over its limit, and are never counted.
	for _, tok := range []string{secret, other} {
		if rec := a.bearerCall(t, http.MethodPost, "/api/uploads", []byte("FAKE"+tok[:8]), bearer(tok)); rec.Code != http.StatusAccepted {
			t.Fatalf("valid token while over the limit: %d %s", rec.Code, rec.Body)
		}
	}
	// Cookie callers are not affected.
	if rec := a.call(t, http.MethodGet, "/api/me", ""); rec.Code != http.StatusOK {
		t.Fatalf("session caller limited: %d", rec.Code)
	}
}

func TestOnlyUploadStatementOptsIntoTokenCapture(t *testing.T) {
	spec, err := GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	roles, err := ParseRoles(spec)
	if err != nil {
		t.Fatal(err)
	}
	var ops []string
	for id, rs := range roles {
		if slices.Contains(rs, "token_capture") {
			ops = append(ops, id)
		}
	}
	if !slices.Equal(ops, []string{"UploadStatement"}) {
		t.Fatalf("operations listing token_capture = %v; adding one needs a security review and an update here", ops)
	}
}

// TestBearerTokenPathVariants: odd methods and spellings of paths never give a device token a 2xx
// beyond the upload itself and public routes.
func TestBearerTokenPathVariants(t *testing.T) {
	a := importsApp(t)
	_, secret := a.mintToken(t)
	paths := []string{
		"/", "/index.html", "/assets/x.js", "/statements", "/api", "/api/", "/api/me", "/api/me/",
		"/api/uploads/", "/api/uploads//", "//api/uploads", "/api//uploads", "/api/./uploads",
		"/api/%75ploads", "/API/uploads", "/api/uploads;x=1", "/api/uploads%2f", "/api/admin", "/api/admin/",
	}
	for _, p := range paths {
		for _, m := range []string{"GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE", "TRACE"} {
			req := httptest.NewRequestWithContext(t.Context(), m, "http://x"+p, bytes.NewReader([]byte("FAKE")))
			req.RequestURI = p
			req.Header.Set("Content-Type", "application/octet-stream")
			req.Header.Set("Authorization", "Bearer "+secret)
			rec := httptest.NewRecorder()
			a.h.ServeHTTP(rec, req)
			if rec.Code < 300 && p != "/" && p != "/index.html" && p != "/statements" && p != "/assets/x.js" {
				t.Errorf("%s %s -> %d", m, p, rec.Code)
			}
			if rec.Code < 300 && strings.HasPrefix(p, "/api") && rec.Header().Get("Content-Type") != "application/json" {
				// static fallbacks are fine; anything under /api answering 2xx must be the upload's JSON
				t.Errorf("%s %s -> %d %s", m, p, rec.Code, rec.Header().Get("Content-Type"))
			}
		}
	}
}
