package identity_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/identity"
)

// TestRoleTable pins which principal satisfies which route role. A device
// token (non-nil Scopes) must never pass a session role.
func TestRoleTable(t *testing.T) {
	hh := uuid.New()
	active := identity.StatusActive
	cases := []struct {
		name string
		p    *identity.Principal
		want map[string]bool // role -> allowed
	}{
		{"anonymous", nil, map[string]bool{identity.RolePublic: true}},
		{"no household", &identity.Principal{Status: active}, map[string]bool{identity.RolePublic: true, identity.RoleSignedIn: true}},
		{"member", &identity.Principal{Status: active, HouseholdID: hh}, map[string]bool{identity.RolePublic: true, identity.RoleSignedIn: true, identity.RoleUser: true}},
		{"stale admin", &identity.Principal{Status: active, HouseholdID: hh, IsAdmin: true}, map[string]bool{identity.RolePublic: true, identity.RoleSignedIn: true, identity.RoleUser: true}},
		{"fresh admin", &identity.Principal{Status: active, HouseholdID: hh, IsAdmin: true, AdminFresh: true}, map[string]bool{identity.RolePublic: true, identity.RoleSignedIn: true, identity.RoleUser: true, identity.RoleAdmin: true}},
		{"disabled", &identity.Principal{Status: identity.StatusDisabled, HouseholdID: hh, IsAdmin: true, AdminFresh: true}, map[string]bool{identity.RolePublic: true}},
		{"device with capture", &identity.Principal{Status: active, HouseholdID: hh, Scopes: []string{identity.ScopeCapture}}, map[string]bool{identity.RolePublic: true, identity.RoleTokenCapture: true}},
		{"device with capture even if flagged admin", &identity.Principal{Status: active, HouseholdID: hh, IsAdmin: true, AdminFresh: true, Scopes: []string{identity.ScopeCapture}}, map[string]bool{identity.RolePublic: true, identity.RoleTokenCapture: true}},
		{"device without scopes", &identity.Principal{Status: active, HouseholdID: hh, Scopes: []string{}}, map[string]bool{identity.RolePublic: true}},
		{"device with other scope", &identity.Principal{Status: active, HouseholdID: hh, Scopes: []string{"other"}}, map[string]bool{identity.RolePublic: true}},
		{"disabled device", &identity.Principal{Status: identity.StatusDisabled, HouseholdID: hh, Scopes: []string{identity.ScopeCapture}}, map[string]bool{identity.RolePublic: true}},
		{"device without household", &identity.Principal{Status: active, Scopes: []string{identity.ScopeCapture}}, map[string]bool{identity.RolePublic: true}},
		{"session never has capture", &identity.Principal{Status: active, HouseholdID: hh, IsAdmin: true, AdminFresh: true}, map[string]bool{identity.RolePublic: true, identity.RoleSignedIn: true, identity.RoleUser: true, identity.RoleAdmin: true}},
	}
	for _, c := range cases {
		for _, role := range identity.RouteRoles {
			if got := c.p.HasRole(role); got != c.want[role] {
				t.Errorf("%s: HasRole(%s) = %v, want %v", c.name, role, got, c.want[role])
			}
		}
	}
	if (&identity.Principal{}).HasRole("nonsense") {
		t.Error("unknown role must be denied")
	}
}
