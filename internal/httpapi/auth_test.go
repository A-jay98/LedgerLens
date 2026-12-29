package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/a-jay98/ledgerlens/internal/admin"
	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/categorise"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/insights"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/links"
	"github.com/a-jay98/ledgerlens/internal/llm"
	"github.com/a-jay98/ledgerlens/internal/mcpserver"
	"github.com/a-jay98/ledgerlens/internal/orders"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
	"github.com/a-jay98/ledgerlens/internal/recurring"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

type fakeIDP struct {
	id identity.Identity
}

func (f *fakeIDP) ID() string { return "oidc:https://id.test" }
func (f *fakeIDP) AuthURL(_ context.Context, r identity.AuthRequest) (string, error) {
	return "https://id.test/authorize?state=" + url.QueryEscape(r.State), nil
}

func (f *fakeIDP) Exchange(_ context.Context, ex identity.Exchange) (identity.Identity, error) {
	if ex.Code != "good" {
		return identity.Identity{}, errors.New("bad code")
	}
	id := f.id
	id.Provider = f.ID()
	return id, nil
}

func (f *fakeIDP) LogoutURL(context.Context, string) (string, error) {
	return "https://id.test/logout", nil
}

// testOpts adjusts the services newApp builds.
type testOpts struct {
	// Imports edits the imports service config (a fake parser and extractor).
	Imports func(*imports.Config)
}

type app struct {
	st      *settings.Store
	pool    *pgxpool.Pool
	jobs    *jobs.Client
	blobs   blob.Store
	imports *imports.Service
	orders  *orders.Service
	h       http.Handler
	idp     *fakeIDP
	now     time.Time
	jar     map[string]string
}

func newApp(t *testing.T, opts ...func(*testOpts)) *app {
	t.Helper()
	var o testOpts
	for _, f := range opts {
		f(&o)
	}
	pool := testdb.New(t)
	key := []byte("0123456789abcdef0123456789abcdef")
	st, err := settings.NewStore(pool, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	a := &app{pool: pool, idp: &fakeIDP{}, now: time.Now(), jar: map[string]string{}}
	pub := &url.URL{Scheme: "https", Host: "ledgerlens.test"}
	ids, err := identity.New(identity.Config{
		Pool: pool, Settings: st, Provider: a.idp, SecretKey: key, PublicURL: pub, Now: func() time.Time { return a.now },
		OnHouseholdCreated: ledger.EnsureDefaults,
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.jobs, err = jobs.New(jobs.Deps{
		Pool: pool, Settings: st, Queues: pipeline.Queues(),
		Workers: []func(*river.Workers) error{imports.NewRunner().Workers(), pipeline.NewRunner().Workers(), orders.NewReceiptRunner().Workers()},
	}); err != nil {
		t.Fatal(err)
	}
	if a.blobs, err = blob.NewFS(t.TempDir(), key); err != nil {
		t.Fatal(err)
	}
	adm := admin.New(admin.Config{Pool: pool, Settings: st, Jobs: a.jobs, DataDir: t.TempDir(), Now: func() time.Time { return a.now }})
	deps := testDeps(pool, st, a.jobs, a.blobs, ids, adm, o, a)
	mcpSvc := mcpserver.New(mcpserver.Config{
		Pool: pool, Settings: st, PublicURL: pub,
		Ledger: deps.Ledger, Insights: deps.Insights, Recurring: deps.Recurring, Orders: deps.Orders, Links: deps.Links,
	})
	deps.MCP = mcpSvc
	a.st = st
	a.h, err = NewHandler(NewServer(deps), Options{
		PublicURL: pub, Session: SessionLoader(ids), Authorizer: IdentityAuthorizer{}, MCP: mcpSvc.Handler(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// call sends a request carrying the cookie jar and applies Set-Cookie answers.
func (a *app) call(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", "https://ledgerlens.test")
	}
	for k, v := range a.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.MaxAge < 0 || c.Value == "" {
			delete(a.jar, c.Name)
		} else {
			a.jar[c.Name] = c.Value
		}
	}
	return rec
}

func problemCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("not a problem: %s", rec.Body)
	}
	return p.Code
}

// signIn runs the redirect dance as the identity currently in a.idp.
func (a *app) signIn(t *testing.T, next string) *httptest.ResponseRecorder {
	t.Helper()
	rec := a.call(t, http.MethodGet, "/api/auth/login?next="+url.QueryEscape(next), "")
	if rec.Code != http.StatusFound {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	loc, _ := url.Parse(rec.Header().Get("Location"))
	if loc.Host != "id.test" {
		t.Fatalf("login redirected to %s", loc)
	}
	return a.call(t, http.MethodGet, "/api/auth/callback?code=good&state="+url.QueryEscape(loc.Query().Get("state")), "")
}

var alexID = identity.Identity{Subject: "alex", Email: "alex@example.test", Name: "Alex", Groups: []string{"ledgerlens_users", "ledgerlens_admins"}}

func TestAnonymousIsRefused(t *testing.T) {
	a := newApp(t)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/me"},
		{"GET", "/api/household"},
		{"GET", "/api/admin/users"},
		{"GET", "/api/admin/overview"},
		{"GET", "/api/admin/logs"},
		{"GET", "/api/admin/access"},
		{"GET", "/api/admin/audit"},
		{"GET", "/api/admin/jobs"},
		{"POST", "/api/admin/jobs/1/retry"},
		{"GET", "/api/admin/settings"},
		{"PUT", "/api/admin/settings/log.level"},
		{"DELETE", "/api/admin/users/00000000-0000-0000-0000-000000000001/sessions"},
		{"GET", "/api/me/device-tokens"},
		{"POST", "/api/auth/logout"},
	} {
		rec := a.call(t, tc.method, tc.path, "")
		if rec.Code != http.StatusUnauthorized || problemCode(t, rec) != CodeUnauthenticated {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
	if rec := a.call(t, "GET", "/api/health", ""); rec.Code != http.StatusOK && rec.Code != http.StatusServiceUnavailable {
		t.Errorf("health is public: %d", rec.Code)
	}
}

func TestSignInEndToEnd(t *testing.T) {
	a := newApp(t)
	a.idp.id = alexID
	rec := a.signIn(t, "/flow?month=2026-11")
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/flow?month=2026-11" {
		t.Fatalf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	var sess *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "__Host-ledgerlens_session" {
			sess = c
		}
	}
	if sess == nil || !sess.HttpOnly || !sess.Secure || sess.Path != "/" || sess.Domain != "" || sess.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", sess)
	}
	if _, left := a.jar["__Host-ledgerlens_login"]; left {
		t.Fatal("login cookie not cleared")
	}

	rec = a.call(t, "GET", "/api/me", "")
	var me Me
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || rec.Code != 200 || me.DisplayName != "Alex" || !me.IsAdmin || me.Onboarding != OnboardingCreateHousehold || me.Household != nil {
		t.Fatalf("me: %d %s", rec.Code, rec.Body)
	}
	// Not in a household yet: the user routes are closed, the admin ones open.
	if rec := a.call(t, "GET", "/api/household", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("household before setup: %d", rec.Code)
	}
	if rec := a.call(t, "POST", "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, "POST", "/api/household", `{"name":"Again"}`); rec.Code != http.StatusConflict || problemCode(t, rec) != "household_exists" {
		t.Fatalf("second household: %d %s", rec.Code, rec.Body)
	}
	rec = a.call(t, "PATCH", "/api/me", `{"theme":"dark","displayName":"Anand"}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"theme":"dark"`) || !strings.Contains(rec.Body.String(), `"onboarding":"none"`) {
		t.Fatalf("patch me: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, "PATCH", "/api/me", `{"theme":"neon"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad theme: %d", rec.Code)
	}
	if rec := a.call(t, "PATCH", "/api/me", `{"isAdmin":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field accepted: %d", rec.Code)
	}

	rec = a.call(t, "POST", "/api/me/device-tokens", `{"name":"Shortcut","scopes":["capture"]}`)
	var created DeviceTokenCreated
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != 201 || !strings.HasPrefix(created.Secret, "llt_") {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body)
	}
	rec = a.call(t, "GET", "/api/me/device-tokens", "")
	if strings.Contains(rec.Body.String(), created.Secret) || !strings.Contains(rec.Body.String(), "Shortcut") {
		t.Fatalf("list tokens: %s", rec.Body)
	}
	if rec := a.call(t, "DELETE", "/api/me/device-tokens/"+created.Token.Id.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if rec := a.call(t, "GET", "/api/admin/users", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "Anand") {
		t.Fatalf("admin users: %d %s", rec.Code, rec.Body)
	}

	// An admin whose group check is stale must re-confirm; ordinary routes still work.
	a.now = a.now.Add(13 * time.Hour)
	rec = a.call(t, "GET", "/api/admin/users", "")
	if rec.Code != http.StatusUnauthorized || problemCode(t, rec) != CodeReauthRequired {
		t.Fatalf("stale admin: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, "GET", "/api/me", ""); rec.Code != 200 {
		t.Fatalf("me after 13h: %d", rec.Code)
	}
	if rec := a.signIn(t, "/admin"); rec.Header().Get("Location") != "/admin" {
		t.Fatalf("re-confirm: %s", rec.Header().Get("Location"))
	}
	if rec := a.call(t, "GET", "/api/admin/users", ""); rec.Code != 200 {
		t.Fatalf("admin after re-confirm: %d", rec.Code)
	}

	rec = a.call(t, "POST", "/api/auth/logout", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "https://id.test/logout") {
		t.Fatalf("logout: %d %s", rec.Code, rec.Body)
	}
	if _, ok := a.jar["__Host-ledgerlens_session"]; ok {
		t.Fatal("session cookie survived logout")
	}
	if rec := a.call(t, "GET", "/api/me", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout: %d", rec.Code)
	}
}

func TestLoginNextCannotLeaveTheSite(t *testing.T) {
	for _, next := range []string{"https://evil.example/", "//evil.example", "/\\evil.example", "javascript:alert(1)"} {
		a := newApp(t)
		a.idp.id = alexID
		rec := a.signIn(t, next)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
			t.Errorf("next=%q landed on %q", next, rec.Header().Get("Location"))
		}
	}
}

func TestCallbackFailuresRedirectToLogin(t *testing.T) {
	a := newApp(t)
	a.idp.id = alexID
	for _, tc := range []struct{ path, code string }{
		{"/api/auth/callback?code=good&state=nope", "ceremony_expired"},
		{"/api/auth/callback", "ceremony_expired"},
		{"/api/auth/callback?error=access_denied&error_description=%3Cscript%3E", "access_denied"},
	} {
		rec := a.call(t, "GET", tc.path, "")
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login?error="+tc.code {
			t.Errorf("%s -> %d %s", tc.path, rec.Code, rec.Header().Get("Location"))
		}
	}
	// A callback from a browser that didn't start the login (no cookie).
	rec := a.call(t, "GET", "/api/auth/login", "")
	loc, _ := url.Parse(rec.Header().Get("Location"))
	delete(a.jar, "__Host-ledgerlens_login")
	rec = a.call(t, "GET", "/api/auth/callback?code=good&state="+url.QueryEscape(loc.Query().Get("state")), "")
	if rec.Header().Get("Location") != "/login?error=ceremony_expired" {
		t.Fatalf("login CSRF: %s", rec.Header().Get("Location"))
	}
	// Someone outside the groups.
	a.idp.id = identity.Identity{Subject: "x", Groups: []string{"other"}}
	if rec := a.signIn(t, "/"); rec.Header().Get("Location") != "/login?error=not_authorized" {
		t.Fatalf("outsider: %s", rec.Header().Get("Location"))
	}
	if rec := a.call(t, "GET", "/api/me", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("outsider has a session: %d", rec.Code)
	}
}

func TestCrossOriginMutationRefused(t *testing.T) {
	a := newApp(t)
	a.idp.id = alexID
	a.signIn(t, "/")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/auth/logout", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.AddCookie(&http.Cookie{Name: "__Host-ledgerlens_session", Value: a.jar["__Host-ledgerlens_session"]})
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin logout: %d", rec.Code)
	}
}

func TestEveryOperationDeclaresRoles(t *testing.T) {
	spec, err := GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	roles, err := ParseRoles(spec)
	if err != nil {
		t.Fatal(err)
	}
	if len(roles) == 0 {
		t.Fatal("no operations")
	}
	// Anything not public must not be reachable anonymously.
	for id, rs := range roles {
		if !slices.Contains(rs, RolePublic) && identity.Allow(nil, rs) == nil {
			t.Errorf("%s allows anonymous callers via %v", id, rs)
		}
	}
}

func TestParseRolesRejectsMissingAndUnknown(t *testing.T) {
	doc := func(ext string) *openapi3.T {
		src := `{"openapi":"3.0.3","info":{"title":"t","version":"1"},"paths":{"/x":{"get":{"operationId":"x",` + ext + `"responses":{"200":{"description":"ok"}}}}}}`
		spec, err := openapi3.NewLoader().LoadFromData([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		return spec
	}
	for name, ext := range map[string]string{
		"missing": ``, "empty": `"x-roles":[],`, "unknown": `"x-roles":["root"],`, "wrong type": `"x-roles":"public",`,
	} {
		if _, err := ParseRoles(doc(ext)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := ParseRoles(doc(`"x-roles":["public","admin"],`)); err != nil {
		t.Fatal(err)
	}
}

// testDeps builds the same service set app.Serve wires, over the test pool.
func testDeps(pool *pgxpool.Pool, st *settings.Store, jc *jobs.Client, blobs blob.Store, ids *identity.Service, adm *admin.Service, o testOpts, a *app) Deps {
	importsCfg := imports.Config{Pool: pool, Settings: st, Jobs: jc, Blobs: blobs}
	if o.Imports != nil {
		o.Imports(&importsCfg)
	}
	a.imports = imports.New(importsCfg)
	a.orders = orders.New(orders.Config{
		Pool: pool, Settings: st, Blobs: blobs, Jobs: jc, Reader: textReceipts{},
		Now: func() time.Time { return time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC) },
	})
	cat := categorise.New(categorise.Config{Pool: pool, Settings: st, Blobs: blobs, Jobs: jc})
	return Deps{
		Identity: ids, Admin: adm,
		Ledger:     ledger.New(ledger.Config{Pool: pool, Settings: st, Blobs: blobs, Jobs: jc}),
		Imports:    a.imports,
		LLM:        llm.New(llm.Config{Pool: pool, Settings: st, Blobs: blobs, Jobs: jc}),
		Insights:   insights.New(insights.Config{Pool: pool, Settings: st, Blobs: blobs, Jobs: jc}),
		Recurring:  recurring.New(recurring.Config{Pool: pool, Settings: st, Blobs: blobs, Jobs: jc}),
		Links:      links.New(links.Config{Pool: pool, Settings: st, Blobs: blobs, Jobs: jc, Categorise: cat.Run}),
		Orders:     a.orders,
		Categorise: cat,
	}
}
