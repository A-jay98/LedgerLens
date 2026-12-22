package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/statement"
)

// A one-line statement: "FAKE" opens it, "UNBAL" makes it not add up.
type fakeParser struct{}

func (fakeParser) ID() string   { return "fake" }
func (fakeParser) Version() int { return 1 }
func (fakeParser) Detect(d statement.Document) float64 {
	if len(d.Pages) > 0 && strings.HasPrefix(d.Pages[0], "FAKE") {
		return 1
	}
	return 0
}

func (fakeParser) Parse(d statement.Document) (statement.Statement, error) {
	closing := int64(-500)
	if strings.Contains(d.Pages[0], "UNBAL") {
		closing = -501
	}
	zero := int64(0)
	return statement.Statement{
		Institution: "Testbank", AccountKind: "credit", Last4: "1234",
		PeriodStart: statement.Day(2026, 10, 1), PeriodEnd: statement.Day(2026, 10, 31),
		Opening: &zero, Closing: &closing,
		Lines: []statement.Line{{PostedOn: statement.Day(2026, 10, 5), AmountCents: -500, Description: "COFFEE SHOP"}},
	}, nil
}

type textExtractor struct{}

func (textExtractor) Extract(_ context.Context, name string, data []byte) (statement.Document, error) {
	return statement.Document{Name: name, MediaType: "application/pdf", Data: data, Pages: []string{string(data)}}, nil
}

func importsApp(t *testing.T) *app {
	t.Helper()
	a := newApp(t, func(o *testOpts) {
		o.Imports = func(c *imports.Config) {
			c.Registry = statement.NewRegistry(fakeParser{})
			c.Extractor = textExtractor{}
			c.Redact = func(d statement.Document) string { return "masked:" + string(rune('0'+len(d.Pages))) }
		}
	})
	a.idp.id = alexID
	a.signIn(t, "/")
	if rec := a.call(t, http.MethodPost, "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	return a
}

func (a *app) upload(t *testing.T, path string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "https://ledgerlens.test")
	for k, v := range a.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func (a *app) householdID(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := a.pool.QueryRow(t.Context(), `SELECT id FROM household ORDER BY created_at LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (a *app) addAccount(t *testing.T, hh uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := a.pool.Exec(t.Context(),
		`INSERT INTO account (id, household_id, name, institution, kind, last4) VALUES ($1, $2, 'Card', 'Testbank', 'credit', '1234')`, id, hh); err != nil {
		t.Fatal(err)
	}
	return id
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v
}

func TestUploadRequiresSignIn(t *testing.T) {
	a := newApp(t)
	if rec := a.upload(t, "/api/uploads", []byte("x")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous upload: %d %s", rec.Code, rec.Body)
	}
	for _, p := range []string{"/api/imports", "/api/imports/" + uuid.NewString()} {
		if rec := a.call(t, http.MethodGet, p, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous GET %s: %d", p, rec.Code)
		}
	}
}

func TestUploadSizeLimit(t *testing.T) {
	a := importsApp(t)
	// The global body cap is 1 MB; the upload route alone takes 20 MB, and the
	// OpenAPI validator accepts an octet-stream of that size.
	exact := bytes.Repeat([]byte("a"), imports.MaxUploadBytes)
	if rec := a.upload(t, "/api/uploads", exact); rec.Code != http.StatusAccepted {
		t.Fatalf("20 MB upload: %d %.200s", rec.Code, rec.Body)
	}
	over := append(exact, 'a')
	rec := a.upload(t, "/api/uploads", over)
	if rec.Code != http.StatusRequestEntityTooLarge || problemCode(t, rec) != CodeTooLarge {
		t.Fatalf("20 MB + 1 upload: %d %.200s", rec.Code, rec.Body)
	}
	// Other routes keep the small cap.
	big := `{"name":"` + strings.Repeat("x", 2<<20) + `"}`
	if rec := a.call(t, http.MethodPost, "/api/household", big); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("2 MB JSON body: %d", rec.Code)
	}
	if rec := a.upload(t, "/api/uploads", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty upload: %d %s", rec.Code, rec.Body)
	}
}

func TestImportLifecycleOverHTTP(t *testing.T) {
	a := importsApp(t)
	hh := a.householdID(t)
	acct := a.addAccount(t, hh)

	rec := a.upload(t, "/api/uploads?filename=October.pdf", []byte("FAKE"))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	up := decode[Import](t, rec)
	if up.Status != ImportStatusQueued || up.FileName != "October.pdf" || up.Via != ImportVia("web") {
		t.Fatalf("upload answer: %+v", up)
	}
	// Same file again: same import.
	if again := decode[Import](t, a.upload(t, "/api/uploads", []byte("FAKE"))); again.Id != up.Id {
		t.Fatal("second upload of the same file made a new import")
	}

	if err := a.imports.Process(t.Context(), hh, up.Id); err != nil {
		t.Fatal(err)
	}
	rec = a.call(t, http.MethodGet, "/api/imports/"+up.Id.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	d := decode[ImportDetail](t, rec)
	if d.Import.Status != ImportStatusCommitted || d.Import.AccountId == nil || *d.Import.AccountId != acct || d.Import.NewCount != 1 ||
		d.Import.DiffCents == nil || *d.Import.DiffCents != 0 || len(d.Lines) != 1 || d.Lines[0].AmountCents != -500 ||
		d.Suspects == nil || d.Import.PeriodEnd == nil || d.Import.PeriodEnd.Format("2006-01-02") != "2026-10-31" {
		t.Fatalf("detail: %+v", d)
	}
	if !strings.Contains(rec.Body.String(), `"suspects":[]`) {
		t.Fatalf("suspects must be an empty array: %s", rec.Body)
	}

	list := decode[struct{ Imports []Import }](t, a.call(t, http.MethodGet, "/api/imports?limit=5&accountId="+acct.String(), ""))
	if len(list.Imports) != 1 || list.Imports[0].Id != up.Id {
		t.Fatalf("list: %+v", list)
	}

	file := a.call(t, http.MethodGet, "/api/imports/"+up.Id.String()+"/file", "")
	if file.Code != http.StatusOK || file.Body.String() != "FAKE" {
		t.Fatalf("file: %d %q", file.Code, file.Body)
	}
	red := a.call(t, http.MethodGet, "/api/imports/"+up.Id.String()+"/redacted", "")
	if red.Code != http.StatusOK || red.Body.String() != "masked:1" || !strings.HasPrefix(red.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("redacted: %d %q %s", red.Code, red.Body, red.Header().Get("Content-Type"))
	}

	// Discard, then retry makes a new queued import.
	if rec := a.call(t, http.MethodDelete, "/api/imports/"+up.Id.String(), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("discard: %d %s", rec.Code, rec.Body)
	}
	rec = a.call(t, http.MethodPost, "/api/imports/"+up.Id.String()+"/retry", "")
	if rec.Code != http.StatusAccepted || decode[Import](t, rec).Id == up.Id {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
}

func TestUnbalancedResolveAndForceOverHTTP(t *testing.T) {
	a := importsApp(t)
	hh := a.householdID(t)
	a.addAccount(t, hh)
	up := decode[Import](t, a.upload(t, "/api/uploads", []byte("FAKE UNBAL")))
	if err := a.imports.Process(t.Context(), hh, up.Id); err != nil {
		t.Fatal(err)
	}
	d := decode[ImportDetail](t, a.call(t, http.MethodGet, "/api/imports/"+up.Id.String(), ""))
	if d.Import.Status != ImportStatusUnbalanced || d.Import.Problem == nil || *d.Import.Problem != ImportProblem("unbalanced") ||
		d.Import.DiffCents == nil || *d.Import.DiffCents != 1 {
		t.Fatalf("held import: %+v", d.Import)
	}
	// Resolve validates its input.
	for name, body := range map[string]string{
		"unknown field": `{"nope":1}`,
		"unknown line":  `{"flipLines":[42]}`,
		"csv profile":   `{"csvProfile":{"dateColumn":0,"descriptionColumn":1,"amountColumn":2,"hasHeader":true,"dateFormat":"2006-01-02"}}`,
	} {
		if rec := a.call(t, http.MethodPost, "/api/imports/"+up.Id.String()+"/resolve", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	rec := a.call(t, http.MethodPost, "/api/imports/"+up.Id.String()+"/resolve", `{"closingCents":-500}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body)
	}
	if err := a.imports.Process(t.Context(), hh, up.Id); err != nil {
		t.Fatal(err)
	}
	if got := decode[ImportDetail](t, a.call(t, http.MethodGet, "/api/imports/"+up.Id.String(), "")); got.Import.Status != ImportStatusCommitted {
		t.Fatalf("after resolve: %+v", got.Import)
	}
	// A committed import cannot be resolved or forced.
	if rec := a.call(t, http.MethodPost, "/api/imports/"+up.Id.String()+"/resolve", `{"allowOverlap":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("resolve committed: %d", rec.Code)
	}

	// Force: admins only, with a reason.
	up2 := decode[Import](t, a.upload(t, "/api/uploads", []byte("FAKE UNBAL again")))
	if err := a.imports.Process(t.Context(), hh, up2.Id); err != nil {
		t.Fatal(err)
	}
	force := "/api/imports/" + up2.Id.String() + "/force"
	if rec := a.call(t, http.MethodPost, force, `{"reason":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("short reason: %d %s", rec.Code, rec.Body)
	}
	rec = a.call(t, http.MethodPost, force, `{"reason":"statement rounds the closing balance"}`)
	if rec.Code != http.StatusOK || decode[Import](t, rec).Status != ImportStatusCommitted {
		t.Fatalf("force: %d %s", rec.Code, rec.Body)
	}
}

func TestImportRoutesAreHouseholdScoped(t *testing.T) {
	a := importsApp(t)
	hh := a.householdID(t)
	a.addAccount(t, hh)
	up := decode[Import](t, a.upload(t, "/api/uploads", []byte("FAKE")))
	if err := a.imports.Process(t.Context(), hh, up.Id); err != nil {
		t.Fatal(err)
	}

	// Someone else, in their own household, and a member of ours who is not an admin.
	a.jar = map[string]string{}
	a.idp.id = identity.Identity{Subject: "bee", Email: "bee@example.test", Name: "Bee", Groups: []string{"ledgerlens_users"}}
	a.signIn(t, "/")
	var bee uuid.UUID
	if err := a.pool.QueryRow(t.Context(), `SELECT id FROM app_user WHERE display_name = 'Bee'`).Scan(&bee); err != nil {
		t.Fatal(err)
	}
	other := uuid.New()
	if _, err := a.pool.Exec(t.Context(), `INSERT INTO household (id, name) VALUES ($1, 'Elsewhere')`, other); err != nil {
		t.Fatal(err)
	}
	if _, err := a.pool.Exec(t.Context(), `INSERT INTO membership (user_id, household_id, role) VALUES ($1, $2, 'member')`, bee, other); err != nil {
		t.Fatal(err)
	}
	id := up.Id.String()
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/api/imports/" + id, ""},
		{"DELETE", "/api/imports/" + id, ""},
		{"POST", "/api/imports/" + id + "/retry", ""},
		{"POST", "/api/imports/" + id + "/resolve", `{"allowOverlap":true}`},
		{"GET", "/api/imports/" + id + "/file", ""},
	} {
		if rec := a.call(t, tc.method, tc.path, tc.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
	if list := decode[struct{ Imports []Import }](t, a.call(t, http.MethodGet, "/api/imports", "")); len(list.Imports) != 0 {
		t.Fatalf("another household's list shows %d imports", len(list.Imports))
	}
	// Force and redacted are admin-only: refused before the import is even looked at.
	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/imports/" + id + "/force", `{"reason":"let me in"}`},
		{"GET", "/api/imports/" + id + "/redacted", ""},
	} {
		if rec := a.call(t, tc.method, tc.path, tc.body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s as non-admin: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
	// An account id from another household is not accepted on upload.
	if rec := a.upload(t, "/api/uploads?accountId="+uuid.NewString(), []byte("FAKE other")); rec.Code != http.StatusBadRequest {
		t.Fatalf("upload to a foreign account: %d %s", rec.Code, rec.Body)
	}
}
