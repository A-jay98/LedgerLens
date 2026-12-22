package identity

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/oauth2"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/reqctx"
)

// ceremonyTTL bounds how long a sign-in may take at the identity provider.
const ceremonyTTL = 10 * time.Minute

// Login is a started sign-in.
type Login struct {
	// RedirectURL sends the browser to the identity provider.
	RedirectURL string
	// State is also set as the login cookie, binding the callback to the
	// browser that started it (login CSRF).
	State string
	TTL   time.Duration
}

// BeginLogin starts a sign-in that returns to next (validated by SafeNext).
func (s *Service) BeginLogin(ctx context.Context, next string) (Login, error) {
	if s.provider == nil {
		return Login{}, ErrAuthUnavailable
	}
	state, stateHash := randomToken(32)
	nonce, _ := randomToken(24)
	verifier := oauth2.GenerateVerifier()
	now := s.now()
	// Ask the provider first: an unreachable one must not leave rows behind.
	u, err := s.provider.AuthURL(ctx, AuthRequest{State: state, Nonce: nonce, CodeChallenge: oauth2.S256ChallengeFromVerifier(verifier)})
	if err != nil {
		return Login{}, fmt.Errorf("identity provider: %w", err)
	}
	// Abandoned ceremonies are pruned as new ones start.
	if err := s.q.DeleteCeremoniesBefore(ctx, now); err != nil {
		return Login{}, err
	}
	if err := s.q.CreateCeremony(ctx, dbq.CreateCeremonyParams{
		StateHash: stateHash, Nonce: nonce, CodeVerifier: verifier,
		Next: SafeNext(next), ExpiresAt: now.Add(ceremonyTTL),
	}); err != nil {
		return Login{}, err
	}
	return Login{RedirectURL: u, State: state, TTL: ceremonyTTL}, nil
}

// LoginResult is a completed sign-in.
type LoginResult struct {
	Session SessionToken
	// Next is the validated destination.
	Next string
}

// FinishLogin completes the callback. cookieState is the login cookie's
// value, state and code come from the query, previousSession is the session
// cookie the browser arrived with (revoked, so re-confirming doesn't leave
// the old session behind), or "". Errors the visitor should see
// are *Error values; the rest are internal.
func (s *Service) FinishLogin(ctx context.Context, cookieState, state, code, previousSession string) (LoginResult, error) {
	if s.provider == nil {
		return LoginResult{}, ErrAuthUnavailable
	}
	if state == "" || code == "" || subtle.ConstantTimeCompare([]byte(cookieState), []byte(state)) != 1 {
		return LoginResult{}, ErrCeremonyInvalid
	}
	cer, err := s.q.ConsumeCeremony(ctx, hashToken(state))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !cer.ExpiresAt.After(s.now())) {
		return LoginResult{}, ErrCeremonyInvalid
	}
	if err != nil {
		return LoginResult{}, err
	}
	id, err := s.provider.Exchange(ctx, Exchange{Code: code, CodeVerifier: cer.CodeVerifier, Nonce: cer.Nonce})
	if err != nil {
		slog.WarnContext(ctx, "sign-in rejected by identity provider", "err", err)
		return LoginResult{}, ErrUpstreamIdentity
	}
	if id.Subject == "" {
		return LoginResult{}, ErrUpstreamIdentity
	}

	admin := slices.Contains(id.Groups, AdminsGroup.Get(s.settings))
	allowed := admin || slices.Contains(id.Groups, UsersGroup.Get(s.settings))

	var (
		tok    SessionToken
		denied error
	)
	attempt := func() error {
		return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			q := s.q.WithTx(tx)
			if previousSession != "" {
				if err := q.RevokeSessionByTokenHash(ctx, hashToken(previousSession)); err != nil {
					return err
				}
			}
			user, err := q.GetUserByLink(ctx, dbq.GetUserByLinkParams{Provider: id.Provider, Subject: id.Subject})
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				if !allowed {
					denied = ErrNotAuthorized
					return audit.Record(ctx, tx, "auth.login_denied", audit.Target{Type: "identity", ID: id.Subject}, nil, map[string]any{"reason": "not in a LedgerLens group"})
				}
				user, err = q.CreateUser(ctx, dbq.CreateUserParams{
					ID: uuid.Must(uuid.NewV7()), DisplayName: displayName(id), Email: clip(id.Email, 254),
					AvatarUrl: avatarURL(id.Picture), IsAdmin: admin,
				})
				if err != nil {
					return err
				}
				if err := q.CreateIdentityLink(ctx, dbq.CreateIdentityLinkParams{
					ID: uuid.Must(uuid.NewV7()), UserID: user.ID, Provider: id.Provider, Subject: id.Subject,
				}); err != nil {
					return err
				}
				if err := audit.Record(audit.WithActor(ctx, user.ID, uuid.Nil), tx, "user.create", audit.UserTarget(user.ID), nil,
					map[string]any{"displayName": user.DisplayName, "isAdmin": admin}); err != nil {
					return err
				}
			case err != nil:
				return err
			case !allowed:
				// The identity provider no longer vouches for this person:
				// sign them out everywhere and revoke their device tokens.
				denied = ErrNotAuthorized
				if err := q.RevokeUserSessions(ctx, user.ID); err != nil {
					return err
				}
				if err := q.RevokeUserDeviceTokens(ctx, user.ID); err != nil {
					return err
				}
				if err := q.SetUserAdmin(ctx, dbq.SetUserAdminParams{ID: user.ID, IsAdmin: false}); err != nil {
					return err
				}
				return audit.Record(audit.WithActor(ctx, user.ID, uuid.Nil), tx, "auth.login_denied", audit.UserTarget(user.ID), nil, map[string]any{"reason": "left the LedgerLens groups"})
			case user.Status == StatusDisabled:
				denied = ErrAccountDisabled
				return audit.Record(audit.WithActor(ctx, user.ID, uuid.Nil), tx, "auth.login_denied", audit.UserTarget(user.ID), nil, map[string]any{"reason": "disabled"})
			default:
				if err := q.RecordLogin(ctx, dbq.RecordLoginParams{
					ID: user.ID, Email: clip(id.Email, 254), AvatarUrl: avatarURL(id.Picture), IsAdmin: admin,
				}); err != nil {
					return err
				}
				if err := q.TouchIdentityLink(ctx, dbq.TouchIdentityLinkParams{Provider: id.Provider, Subject: id.Subject}); err != nil {
					return err
				}
			}
			m, err := q.GetMembership(ctx, user.ID)
			hh := uuid.Nil
			switch {
			case err == nil:
				hh = m.HouseholdID
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
			actx := audit.WithActor(ctx, user.ID, hh)
			tok, err = s.createSession(actx, q, user.ID, hh, id.IDToken, id.Groups)
			if err != nil {
				return err
			}
			return audit.Record(audit.WithActor(ctx, user.ID, hh), tx, "auth.login", audit.UserTarget(user.ID), nil, map[string]any{"admin": admin})
		})
	}
	err = attempt()
	if isUniqueViolation(err) {
		// Two callbacks for a brand-new user raced; the winner's row is there now.
		denied, err = nil, attempt()
	}
	if err != nil {
		return LoginResult{}, err
	}
	if denied != nil {
		return LoginResult{}, denied
	}
	return LoginResult{Session: tok, Next: SafeNext(cer.Next)}, nil
}

// displayName picks the name shown for a new user.
func displayName(id Identity) string {
	for _, n := range []string{id.Name, localPart(id.Email)} {
		if n = clip(strings.TrimSpace(n), 80); n != "" {
			return n
		}
	}
	return "New user"
}

func localPart(email string) string {
	local, _, _ := strings.Cut(email, "@")
	return local
}

// clip truncates s to n runes.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// avatarURL keeps the provider's picture only when it is an https URL, since
// the web app renders it in an <img>.
func avatarURL(u string) string {
	if len(u) > 2048 || !strings.HasPrefix(u, "https://") {
		return ""
	}
	return u
}

// createSession issues a session and marks the request as the user's, so its
// access log row names them. householdID may be uuid.Nil.
func (s *Service) createSession(ctx context.Context, q *dbq.Queries, user, household uuid.UUID, idToken string, groups []string) (SessionToken, error) {
	tok, hash := randomToken(32)
	id := uuid.Must(uuid.NewV7())
	expires := s.now().Add(s.sessionTTL())
	ua := ""
	if info := reqctx.From(ctx); info != nil {
		ua = clip(info.UserAgent, 512)
	}
	var sealed []byte
	if idToken != "" {
		sealed = s.box.Seal([]byte(idToken), id[:])
	}
	if err := q.CreateSession(ctx, dbq.CreateSessionParams{
		ID: id, TokenHash: hash, UserID: user, CreatedAt: s.now(), ExpiresAt: expires,
		IDToken: sealed, Ip: clientIP(ctx), UserAgent: ua, Groups: append([]string{}, groups...),
	}); err != nil {
		return SessionToken{}, err
	}
	if info := reqctx.From(ctx); info != nil {
		info.UserID, info.SessionID, info.HouseholdID = user, id, household
	}
	return SessionToken{Token: tok, ExpiresAt: expires}, nil
}

// isUniqueViolation reports a Postgres unique_violation (23505).
func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
