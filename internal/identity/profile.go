package identity

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// Themes a user may pick.
var Themes = []string{"light", "dark", "system"}

// Profile is the caller's account as the Profile page shows it.
type Profile struct {
	User dbq.AppUser
	// HouseholdID, HouseholdName and HouseholdRole are zero without a household.
	HouseholdID   uuid.UUID
	HouseholdName string
	HouseholdRole string
	// PersonID is the person spending is attributed to; uuid.Nil without a household.
	PersonID uuid.UUID
	// HouseholdExists reports that some household exists, so a user without
	// one waits to be added instead of creating it.
	HouseholdExists bool
}

// Me returns the caller's profile.
func (s *Service) Me(ctx context.Context) (Profile, error) {
	p, err := requireActive(ctx)
	if err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, s.q, p.UserID)
}

func (s *Service) profile(ctx context.Context, q *dbq.Queries, user uuid.UUID) (Profile, error) {
	u, err := q.GetUser(ctx, user)
	if err != nil {
		return Profile{}, err
	}
	out := Profile{User: u}
	m, err := q.GetMembership(ctx, user)
	switch {
	case err == nil:
		out.HouseholdID, out.HouseholdName, out.HouseholdRole = m.HouseholdID, m.HouseholdName, m.Role
	case !errors.Is(err, pgx.ErrNoRows):
		return Profile{}, err
	default:
		n, err := q.CountHouseholds(ctx)
		if err != nil {
			return Profile{}, err
		}
		out.HouseholdExists = n > 0
	}
	switch person, err := q.GetPersonByUser(ctx, &user); {
	case err == nil:
		out.PersonID = person.ID
	case !errors.Is(err, pgx.ErrNoRows):
		return Profile{}, err
	}
	return out, nil
}

// ProfileUpdate holds the fields a user may change; nil leaves one alone.
type ProfileUpdate struct {
	DisplayName *string
	Theme       *string
}

// UpdateProfile changes the caller's display name (also their person's) and
// theme.
func (s *Service) UpdateProfile(ctx context.Context, in ProfileUpdate) (Profile, error) {
	p, err := requireActive(ctx)
	if err != nil {
		return Profile{}, err
	}
	if in.DisplayName != nil {
		name := strings.TrimSpace(*in.DisplayName)
		if n := utf8.RuneCountInString(name); n < 1 || n > 80 {
			return Profile{}, &ValidationError{Field: "displayName", Msg: "must be 1 to 80 characters"}
		}
		if strings.ContainsFunc(name, unicode.IsControl) {
			return Profile{}, &ValidationError{Field: "displayName", Msg: "must not contain control characters"}
		}
		in.DisplayName = &name
	}
	if in.Theme != nil && !contains(Themes, *in.Theme) {
		return Profile{}, &ValidationError{Field: "theme", Msg: "must be light, dark or system"}
	}
	var out Profile
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		before, err := q.GetUser(ctx, p.UserID)
		if err != nil {
			return err
		}
		after, err := q.UpdateProfile(ctx, dbq.UpdateProfileParams{ID: p.UserID, DisplayName: in.DisplayName, Theme: in.Theme})
		if err != nil {
			return err
		}
		if in.DisplayName != nil {
			if err := q.RenamePersonOfUser(ctx, dbq.RenamePersonOfUserParams{UserID: &p.UserID, DisplayName: after.DisplayName}); err != nil {
				return err
			}
		}
		if err := audit.Record(ctx, tx, "user.profile_update", audit.UserTarget(p.UserID),
			map[string]any{"displayName": before.DisplayName, "theme": before.Theme},
			map[string]any{"displayName": after.DisplayName, "theme": after.Theme}); err != nil {
			return err
		}
		out, err = s.profile(ctx, q, p.UserID)
		return err
	})
	return out, err
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
