package httpapi

import (
	"reflect"
	"slices"
	"strings"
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
	for _, scope := range []string{identity.ScopeMCPRead, identity.ScopeMCPWrite} {
		mcpDevice := &identity.Principal{Status: identity.StatusActive, HouseholdID: hh, Scopes: []string{scope}, IsAdmin: true, AdminFresh: true}
		for id, rs := range roles {
			if !slices.Contains(rs, RolePublic) && identity.Allow(mcpDevice, rs) == nil {
				t.Errorf("%s %v: a device token with %s reached a REST route", id, rs, scope)
			}
		}
	}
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

// TestNoOperationIsStubbed: every operation in the spec is implemented by
// Server itself. A stub would be a generated Unimplemented embedded in it (which
// answers 501 for whatever it covers); none may reach a release.
func TestNoOperationIsStubbed(t *testing.T) {
	typ := reflect.TypeOf(Server{})
	for i := 0; i < typ.NumField(); i++ {
		if f := typ.Field(i); f.Anonymous && strings.Contains(f.Type.String(), "Unimplemented") {
			t.Errorf("Server embeds %s: operations it covers answer 501", f.Type)
		}
	}
}
