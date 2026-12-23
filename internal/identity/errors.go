package identity

// Error is a failure the client may see. Code is stable; the HTTP layer maps
// it to a status.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Errors returned by the service.
var (
	ErrUnauthenticated  = &Error{"unauthenticated", "Sign in to continue."}
	ErrReauthRequired   = &Error{"reauth_required", "Confirm your sign-in to continue."}
	ErrForbidden        = &Error{"forbidden", "You don't have access to this."}
	ErrNotFound         = &Error{"not_found", "Not found."}
	ErrAuthUnavailable  = &Error{"auth_not_configured", "Sign-in isn't configured on this server."}
	ErrCeremonyInvalid  = &Error{"ceremony_expired", "That sign-in attempt expired. Try again."}
	ErrNotAuthorized    = &Error{"not_authorized", "Your account isn't allowed to use LedgerLens."}
	ErrAccountDisabled  = &Error{"account_disabled", "This account is disabled."}
	ErrNoHousehold      = &Error{"no_household", "You aren't in a household yet."}
	ErrHouseholdExists  = &Error{"household_exists", "A household already exists."}
	ErrAlreadyMember    = &Error{"already_member", "This user is already in a household."}
	ErrPersonTaken      = &Error{"person_has_login", "That person already has a login."}
	ErrLastOwner        = &Error{"last_owner", "The household needs at least one owner."}
	ErrSelfRemoval      = &Error{"cannot_remove_self", "You can't remove yourself from the household."}
	ErrNotMember        = &Error{"not_member", "That user isn't in your household."}
	ErrTooManyTokens    = &Error{"too_many_tokens", "Revoke an unused device token first."}
	ErrUpstreamIdentity = &Error{"identity_provider_error", "The identity provider didn't accept the sign-in."}
)

// ValidationError is a bad input field.
type ValidationError struct {
	Field string
	Msg   string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Msg }
