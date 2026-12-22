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
)

// RouteRoles lists every role x-roles may name.
var RouteRoles = []string{RolePublic, RoleSignedIn, RoleUser, RoleAdmin}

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
}

// Active reports an enabled user.
func (p *Principal) Active() bool { return p != nil && p.Status == StatusActive }

// HasRole reports whether p satisfies one route role. p may be nil.
func (p *Principal) HasRole(role string) bool {
	switch role {
	case RolePublic:
		return true
	case RoleSignedIn:
		return p.Active()
	case RoleUser:
		return p.Active() && p.HouseholdID != uuid.Nil
	case RoleAdmin:
		return p.Active() && p.IsAdmin && p.AdminFresh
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
