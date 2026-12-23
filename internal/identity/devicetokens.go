package identity

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// Device-token scopes. A token may do only what its scopes name.
const (
	// ScopeCapture lets the iOS Shortcut post a captured transaction (M2).
	ScopeCapture = "capture"
	// ScopeMCPRead lets an MCP client (Claude Desktop, Claude Code) read the
	// household's spending through the MCP server.
	ScopeMCPRead = "mcp:read"
	// ScopeMCPWrite lets an MCP client categorise, make rules and propose order matches.
	ScopeMCPWrite = "mcp:write"
)

// TokenScopes lists every scope a token may carry.
var TokenScopes = []string{ScopeCapture, ScopeMCPRead, ScopeMCPWrite}

// DeviceTokenPrefix marks device tokens, so a leaked one is recognisable.
const DeviceTokenPrefix = "llt_"

// maxDeviceTokens caps live tokens per user.
const maxDeviceTokens = 20

// CreateDeviceToken mints a token for the caller. The secret is returned
// once and never stored.
func (s *Service) CreateDeviceToken(ctx context.Context, name string, scopes []string) (dbq.DeviceToken, string, error) {
	p, err := requireUser(ctx)
	if err != nil {
		return dbq.DeviceToken{}, "", err
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return dbq.DeviceToken{}, "", &ValidationError{Field: "name", Msg: "must be 1 to 80 characters"}
	}
	if len(scopes) == 0 {
		return dbq.DeviceToken{}, "", &ValidationError{Field: "scopes", Msg: "must name at least one scope"}
	}
	scopes = slices.Compact(slices.Sorted(slices.Values(scopes)))
	for _, sc := range scopes {
		if !slices.Contains(TokenScopes, sc) {
			return dbq.DeviceToken{}, "", &ValidationError{Field: "scopes", Msg: "unknown scope " + sc}
		}
	}
	secret, _ := randomToken(32)
	secret = DeviceTokenPrefix + secret
	hash := hashToken(secret)
	var row dbq.DeviceToken
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		live, err := q.ListDeviceTokens(ctx, p.UserID)
		if err != nil {
			return err
		}
		if len(live) >= maxDeviceTokens {
			return ErrTooManyTokens
		}
		row, err = q.CreateDeviceToken(ctx, dbq.CreateDeviceTokenParams{
			ID: uuid.Must(uuid.NewV7()), UserID: p.UserID, HouseholdID: p.HouseholdID, Name: name, TokenHash: hash, Scopes: scopes,
		})
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "device_token.create", deviceTarget(row.ID), nil, map[string]any{"name": name, "scopes": scopes})
	})
	if err != nil {
		return dbq.DeviceToken{}, "", err
	}
	return row, secret, nil
}

// ListDeviceTokens lists the caller's live tokens.
func (s *Service) ListDeviceTokens(ctx context.Context) ([]dbq.DeviceToken, error) {
	p, err := requireUser(ctx)
	if err != nil {
		return nil, err
	}
	return s.q.ListDeviceTokens(ctx, p.UserID)
}

// RevokeDeviceToken revokes one of the caller's tokens.
func (s *Service) RevokeDeviceToken(ctx context.Context, id uuid.UUID) error {
	p, err := requireUser(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		row, err := s.q.WithTx(tx).RevokeDeviceToken(ctx, dbq.RevokeDeviceTokenParams{ID: id, UserID: p.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "device_token.revoke", deviceTarget(row.ID), map[string]any{"name": row.Name}, nil)
	})
}

// AuthenticateDeviceToken resolves a bearer token to the caller it acts as,
// carrying the token's scopes. Handlers accepting device tokens (M2) must
// check Principal.Scopes (the route's x-roles does). ErrUnauthenticated for anything invalid.
func (s *Service) AuthenticateDeviceToken(ctx context.Context, token string) (*Principal, error) {
	if !strings.HasPrefix(token, DeviceTokenPrefix) || len(token) > 128 {
		return nil, ErrUnauthenticated
	}
	row, err := s.q.GetDeviceTokenByHash(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	dt, user := row.DeviceToken, row.AppUser
	if dt.RevokedAt != nil || user.Status != StatusActive {
		return nil, ErrUnauthenticated
	}
	p := &Principal{UserID: user.ID, DisplayName: user.DisplayName, Status: user.Status, Scopes: dt.Scopes, TokenID: dt.ID}
	if p.Scopes == nil {
		p.Scopes = []string{} // non-nil marks a device caller
	}
	if err := s.loadHousehold(ctx, p); err != nil {
		return nil, err
	}
	if p.HouseholdID != dt.HouseholdID {
		return nil, ErrUnauthenticated // the user left the household the token was minted in
	}
	if dt.LastUsedAt == nil || s.now().Sub(*dt.LastUsedAt) >= time.Minute {
		if err := s.q.TouchDeviceToken(ctx, dt.ID); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func deviceTarget(id uuid.UUID) audit.Target {
	return audit.Target{Type: "device_token", ID: id.String()}
}
