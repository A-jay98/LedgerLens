package identity

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// User statuses and household roles.
const (
	StatusActive   = "active"
	StatusDisabled = "disabled"

	HouseholdOwner  = "owner"
	HouseholdMember = "member"
)

// Route roles, as listed in an operation's x-roles. A request may call the
// operation when it satisfies any one of them.
const (
	RolePublic   = "public"    // anyone
	RoleSignedIn = "signed_in" // any session, even without a household yet
	RoleUser     = "user"      // active user who belongs to a household
	RoleAdmin    = "admin"     // active admin whose group was re-confirmed recently

	// RoleTokenCapture admits only an active device token holding ScopeCapture
	// (uploading statements). No browser session satisfies it.
	RoleTokenCapture = "token_capture"
)

// HasScope reports a device-token caller holding scope. A browser session
// never has one, so MCP tools cannot be reached with a cookie.
func (p *Principal) HasScope(scope string) bool {
	return p.Active() && p.IsDevice() && p.HouseholdID != uuid.Nil && slices.Contains(p.Scopes, scope)
}

// RouteRoles lists every role x-roles may name.
var RouteRoles = []string{RolePublic, RoleSignedIn, RoleUser, RoleAdmin, RoleTokenCapture}

// Principal is the signed-in caller.
type Principal struct {
	UserID      uuid.UUID
	SessionID   uuid.UUID // uuid.Nil for a device token
	DisplayName string
	Status      string
	IsAdmin     bool
	// AdminFresh reports that the identity provider vouched for the admins
	// group within auth.admin_recheck_hours.
	AdminFresh bool
	// HouseholdID is the active household; uuid.Nil when the user has none.
	HouseholdID   uuid.UUID
	HouseholdRole string
	// Groups are the identity provider groups presented at this session's
	// sign-in; empty for sessions older than the column and device tokens.
	Groups []string
	// Scopes is set for device-token callers only.
	Scopes []string
	// TokenID names the device token of a device-token caller; uuid.Nil otherwise.
	TokenID uuid.UUID
}

// Active reports an enabled user.
func (p *Principal) Active() bool { return p != nil && p.Status == StatusActive }

// IsDevice reports a device-token caller, which has non-nil Scopes (possibly
// empty). Sessions never set Scopes.
func (p *Principal) IsDevice() bool { return p != nil && p.Scopes != nil }

// HasRole reports whether p satisfies one route role. p may be nil. A device
// token satisfies only the token roles it has the scope for, never the
// session roles.
func (p *Principal) HasRole(role string) bool {
	switch role {
	case RolePublic:
		return true
	case RoleSignedIn:
		return p.Active() && !p.IsDevice()
	case RoleUser:
		return p.Active() && !p.IsDevice() && p.HouseholdID != uuid.Nil
	case RoleAdmin:
		return p.Active() && !p.IsDevice() && p.IsAdmin && p.AdminFresh
	case RoleTokenCapture:
		return p.Active() && p.IsDevice() && p.HouseholdID != uuid.Nil && slices.Contains(p.Scopes, ScopeCapture)
	}
	return false
}

// Allow decides a route: nil, ErrUnauthenticated (no session), ErrReauthRequired
// (an admin whose check is stale) or ErrForbidden.
func Allow(p *Principal, roles []string) error {
	if slices.ContainsFunc(roles, p.HasRole) {
		return nil
	}
	switch {
	case p == nil:
		return ErrUnauthenticated
	case p.Active() && p.IsAdmin && !p.AdminFresh && slices.Contains(roles, RoleAdmin):
		return ErrReauthRequired
	}
	return ErrForbidden
}

type principalKey struct{}

// WithPrincipal returns ctx carrying p.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom returns the caller, or nil when the request has no session.
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey{}).(*Principal)
	return p
}

// HouseholdID is the caller's active household. Every household-scoped
// query takes its household id from here, never from the request body.
func HouseholdID(ctx context.Context) (uuid.UUID, error) {
	p := PrincipalFrom(ctx)
	switch {
	case p == nil:
		return uuid.Nil, ErrUnauthenticated
	case !p.Active():
		return uuid.Nil, ErrForbidden
	case p.HouseholdID == uuid.Nil:
		return uuid.Nil, ErrNoHousehold
	}
	return p.HouseholdID, nil
}

func requireActive(ctx context.Context) (*Principal, error) {
	p := PrincipalFrom(ctx)
	if p == nil {
		return nil, ErrUnauthenticated
	}
	if !p.Active() {
		return nil, ErrForbidden
	}
	return p, nil
}

func requireUser(ctx context.Context) (*Principal, error) {
	p, err := requireActive(ctx)
	if err != nil {
		return nil, err
	}
	if p.HouseholdID == uuid.Nil {
		return nil, ErrNoHousehold
	}
	return p, nil
}

func requireAdmin(ctx context.Context) (*Principal, error) {
	p, err := requireActive(ctx)
	if err != nil {
		return nil, err
	}
	if !p.IsAdmin {
		return nil, ErrForbidden
	}
	if !p.AdminFresh {
		return nil, ErrReauthRequired
	}
	return p, nil
}

// RequireAdmin returns the caller when they are an active admin whose group
// was re-confirmed recently. Admin services call it as a second line behind
// the x-roles check on the route.
func RequireAdmin(ctx context.Context) (*Principal, error) { return requireAdmin(ctx) }
