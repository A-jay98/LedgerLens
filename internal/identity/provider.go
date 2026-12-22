// Package identity owns users, the household and its people, sessions,
// device tokens and the authorization policy. Credentials are verified by a
// Provider (OIDC against Pocket ID today), which turns a redirect ceremony
// into a verified (provider, subject) that identity_link maps to a user.
package identity

import "context"

// Provider verifies sign-ins through an external identity provider. It is
// stateless: the service keeps state, nonce and PKCE verifier server-side
// (auth_ceremony) and hands them back exactly once.
type Provider interface {
	// ID names the provider in identity_link, e.g. "oidc:https://id.example".
	ID() string
	// AuthURL is where the browser is sent to sign in.
	AuthURL(ctx context.Context, req AuthRequest) (string, error)
	// Exchange trades the callback's code for a verified identity.
	Exchange(ctx context.Context, ex Exchange) (Identity, error)
	// LogoutURL is the provider's end-session URL for a session, or "" when
	// it has none. idToken is the token from sign-in.
	LogoutURL(ctx context.Context, idToken string) (string, error)
}

// AuthRequest parameterises an authorization request.
type AuthRequest struct {
	State, Nonce, CodeChallenge string
}

// Exchange carries the callback's answer.
type Exchange struct {
	Code, CodeVerifier, Nonce string
}

// Identity is a verified sign-in.
type Identity struct {
	Provider string
	Subject  string
	Email    string
	Name     string
	Picture  string
	Groups   []string
	// IDToken is kept (sealed) for RP-initiated logout.
	IDToken string
}
