package httpapi

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/identity"
)

// TestDeviceTokenOnlyReachesTokenRoutes: for every operation in the spec, an
// active device principal holding "capture" passes exactly when the operation
// lists token_capture; a session user and a fresh admin never pass a
// token-only route.
func TestDeviceTokenOnlyReachesTokenRoutes(t *testing.T) {
	spec, err := GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	roles, err := ParseRoles(spec)
	if err != nil {
		t.Fatal(err)
	}
	hh := uuid.New()
	device := &identity.Principal{Status: identity.StatusActive, HouseholdID: hh, Scopes: []string{identity.ScopeCapture}, IsAdmin: true, AdminFresh: true}
	emptyDevice := &identity.Principal{Status: identity.StatusActive, HouseholdID: hh, Scopes: []string{}}
	admin := &identity.Principal{Status: identity.StatusActive, HouseholdID: hh, IsAdmin: true, AdminFresh: true}
	tokenOps := 0
	for id, rs := range roles {
		wantDevice := slices.Contains(rs, RolePublic) || slices.Contains(rs, identity.RoleTokenCapture)
		if got := identity.Allow(device, rs) == nil; got != wantDevice {
			t.Errorf("%s %v: device with capture allowed = %v, want %v", id, rs, got, wantDevice)
		}
		if identity.Allow(emptyDevice, rs) == nil && !slices.Contains(rs, RolePublic) {
			t.Errorf("%s %v: device without scopes got in", id, rs)
		}
		if slices.Contains(rs, identity.RoleTokenCapture) {
			tokenOps++
			if len(rs) == 1 && identity.Allow(admin, rs) == nil {
				t.Errorf("%s: a browser session passed a token-only route", id)
			}
		}
	}
	if tokenOps == 0 {
		t.Fatal("no operation uses token_capture")
	}
}

// TestUnimplementedOperationsAnswer501 calls one operation of every stubbed
// area as a signed-in household member (admin ones as an admin): each must
// answer 501 not_implemented, not 404 or 500. As tasks fill an area in, they
// drop its line here.
func TestUnimplementedOperationsAnswer501(t *testing.T) {
	a := newApp(t)
	a.idp.id = ajID
	a.signIn(t, "/")
	if rec := a.call(t, http.MethodPost, "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	id := uuid.NewString()
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/persons"},
		{"GET", "/api/accounts"},
		{"GET", "/api/categories"},
		{"GET", "/api/rules"},
		{"GET", "/api/statements"},
		{"GET", "/api/imports"},
		{"GET", "/api/imports/" + id},
		{"GET", "/api/transactions"},
		{"DELETE", "/api/goals/" + id},
		{"GET", "/api/goals"},
		{"GET", "/api/insights/home"},
		{"GET", "/api/insights/flow"},
		{"GET", "/api/insights/trends"},
		{"GET", "/api/insights/bills"},
		{"GET", "/api/months"},
		{"GET", "/api/admin/llm"},
		{"GET", "/api/admin/telemetry"},
	} {
		rec := a.call(t, tc.method, tc.path, "")
		if rec.Code != http.StatusNotImplemented || problemCode(t, rec) != "not_implemented" {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, rec.Code, rec.Body)
		}
	}
}
