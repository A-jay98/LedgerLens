package ledger

// Shared plumbing for the household setup area: persons, accounts,
// categories, rules and their seeds.

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// setupScope is what every setup operation starts from: the caller's
// household (from the session, never the request) and the acting user.
type setupScope struct {
	household uuid.UUID
}

func (s *Service) scope(ctx context.Context) (setupScope, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return setupScope{}, err
	}
	return setupScope{household: hh}, nil
}

// inSetupTx runs fn in a transaction. lock, when set, serialises writers of
// one kind (persons, categories) inside the household.
func (s *Service) inSetupTx(ctx context.Context, household uuid.UUID, lock string, fn func(q *dbq.Queries, tx pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if lock != "" {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lock+":"+household.String()); err != nil {
				return err
			}
		}
		return fn(dbq.New(tx), tx)
	})
}

func (s *Service) setupQueries() *dbq.Queries { return dbq.New(s.pool) }

// auditTarget names a setup row in the audit trail.
func auditTarget(kind string, id uuid.UUID) audit.Target {
	return audit.Target{Type: kind, ID: id.String()}
}

// actor is the signed-in user, for created_by columns.
func actor(ctx context.Context) *uuid.UUID {
	if p := identity.PrincipalFrom(ctx); p != nil && p.UserID != uuid.Nil {
		id := p.UserID
		return &id
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// cleanName trims a user-entered name and checks its length in characters.
func cleanName(field, raw string, limit int) (string, error) {
	name := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(name); n < 1 || n > limit {
		return "", apperr.Invalid(field + " must be 1 to " + itoa(limit) + " characters")
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return "", apperr.Invalid(field + " must not contain control characters")
	}
	return name, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for ; n > 0; n /= 10 {
		i--
		b[i] = byte('0' + n%10)
	}
	return string(b[i:])
}

// ptrIfTrue is nil for false: a "set only when true" flag for an optional query argument.
func ptrIfTrue(b bool) *bool {
	if !b {
		return nil
	}
	return &b
}

func ptrIfSet(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
