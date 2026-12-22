package identity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// SessionToken is a newly issued or renewed session, for Set-Cookie.
type SessionToken struct {
	Token     string
	ExpiresAt time.Time
}

// touchEvery throttles sliding-expiry writes to one per session per period.
const touchEvery = time.Minute

func (s *Service) sessionTTL() time.Duration {
	return time.Duration(SessionDays.Get(s.settings)) * 24 * time.Hour
}

// Authenticate loads the session for a cookie token. It slides the expiry
// (returning a renewed token, or a zero one if unchanged). ErrUnauthenticated
// for anything invalid.
func (s *Service) Authenticate(ctx context.Context, token string) (*Principal, SessionToken, error) {
	if token == "" || len(token) > 128 {
		return nil, SessionToken{}, ErrUnauthenticated
	}
	row, err := s.q.GetSessionByTokenHash(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, SessionToken{}, ErrUnauthenticated
	}
	if err != nil {
		return nil, SessionToken{}, err
	}
	sess, user := row.Session, row.AppUser
	now := s.now()
	if sess.RevokedAt != nil || !sess.ExpiresAt.After(now) || user.Status != StatusActive ||
		now.Sub(sess.CreatedAt) >= time.Duration(SessionMaxDays.Get(s.settings))*24*time.Hour {
		return nil, SessionToken{}, ErrUnauthenticated
	}
	p := &Principal{
		UserID: user.ID, SessionID: sess.ID, DisplayName: user.DisplayName, Status: user.Status,
		IsAdmin: user.IsAdmin, Groups: sess.Groups,
		AdminFresh: now.Sub(sess.AdminCheckedAt) < time.Duration(AdminRecheckHours.Get(s.settings))*time.Hour,
	}
	if err := s.loadHousehold(ctx, p); err != nil {
		return nil, SessionToken{}, err
	}
	// renewed is set only when the expiry slid, so the caller re-sends the
	// cookie at most once per touchEvery.
	var renewed SessionToken
	if now.Sub(sess.LastSeenAt) >= touchEvery {
		renewed = SessionToken{Token: token, ExpiresAt: now.Add(s.sessionTTL())}
		if err := s.q.TouchSession(ctx, dbq.TouchSessionParams{
			ID: sess.ID, LastSeenAt: now, ExpiresAt: renewed.ExpiresAt, Ip: clientIP(ctx),
		}); err != nil {
			return nil, SessionToken{}, err
		}
	}
	return p, renewed, nil
}

func (s *Service) loadHousehold(ctx context.Context, p *Principal) error {
	m, err := s.q.GetMembership(ctx, p.UserID)
	switch {
	case err == nil:
		p.HouseholdID, p.HouseholdRole = m.HouseholdID, m.Role
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	return nil
}

// Logout revokes the caller's session and returns the identity provider's
// end-session URL ("" when it has none), which the client then visits so the
// provider's own session ends too.
func (s *Service) Logout(ctx context.Context) (string, error) {
	p := PrincipalFrom(ctx)
	if p == nil || p.SessionID == uuid.Nil {
		return "", ErrUnauthenticated
	}
	var idToken string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		sess, err := s.q.WithTx(tx).RevokeSession(ctx, p.SessionID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnauthenticated
		}
		if err != nil {
			return err
		}
		if len(sess.IDToken) > 0 {
			if b, err := s.box.Open(sess.IDToken, sess.ID[:]); err == nil {
				idToken = string(b)
			}
		}
		return audit.Record(ctx, tx, "auth.logout", audit.SessionTarget(sess.ID), nil, nil)
	})
	if err != nil || s.provider == nil {
		return "", err
	}
	u, err := s.provider.LogoutURL(ctx, idToken)
	if err != nil {
		return "", nil // the local session is gone; the provider's lives on
	}
	return u, nil
}
