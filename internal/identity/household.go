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

// Member is one person in a household who can sign in.
type Member struct {
	UserID      uuid.UUID
	PersonID    uuid.UUID
	DisplayName string
	Role        string
}

// Household is the caller's household.
type Household struct {
	ID      uuid.UUID
	Name    string
	Members []Member
}

// CreateHousehold lets the first admin create the household and become its
// owner. Only one household exists for now; a second attempt answers
// ErrHouseholdExists.
func (s *Service) CreateHousehold(ctx context.Context, name string) (Household, error) {
	p, err := requireAdmin(ctx)
	if err != nil {
		return Household{}, err
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return Household{}, &ValidationError{Field: "name", Msg: "must be 1 to 80 characters"}
	}
	var hh dbq.Household
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockHouseholds(ctx); err != nil {
			return err
		}
		if n, err := q.CountHouseholds(ctx); err != nil {
			return err
		} else if n > 0 {
			return ErrHouseholdExists
		}
		var err error
		hh, err = q.CreateHousehold(ctx, dbq.CreateHouseholdParams{ID: uuid.Must(uuid.NewV7()), Name: name, CreatedBy: &p.UserID})
		if err != nil {
			return err
		}
		if err := s.addMember(ctx, q, hh.ID, p.UserID, HouseholdOwner); err != nil {
			return err
		}
		if s.onHouseholdCreated != nil {
			if err := s.onHouseholdCreated(ctx, tx, hh.ID); err != nil {
				return err
			}
		}
		return audit.Record(audit.WithActor(ctx, p.UserID, hh.ID), tx, "household.create", audit.HouseholdTarget(hh.ID), nil, map[string]any{"name": name})
	})
	if err != nil {
		return Household{}, err
	}
	return s.household(ctx, s.q, hh)
}

// addMember adds a user to a household with a person of the same name.
func (s *Service) addMember(ctx context.Context, q *dbq.Queries, household, user uuid.UUID, role string) error {
	u, err := q.GetUser(ctx, user)
	if err != nil {
		return err
	}
	if err := q.CreateMembership(ctx, dbq.CreateMembershipParams{UserID: user, HouseholdID: household, Role: role}); err != nil {
		return err
	}
	_, err = q.CreatePerson(ctx, dbq.CreatePersonParams{
		ID: uuid.Must(uuid.NewV7()), HouseholdID: household, UserID: &user, DisplayName: u.DisplayName,
	})
	return err
}

// linkMember adds a user to a household as an existing person of that
// household who has no login yet.
func (s *Service) linkMember(ctx context.Context, q *dbq.Queries, household, user uuid.UUID, role string, person uuid.UUID) error {
	pr, err := q.LockPersonForLink(ctx, person)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && pr.HouseholdID != household) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if pr.UserID != nil {
		return ErrPersonTaken
	}
	if err := q.CreateMembership(ctx, dbq.CreateMembershipParams{UserID: user, HouseholdID: household, Role: role}); err != nil {
		return err
	}
	return q.LinkPersonToUser(ctx, dbq.LinkPersonToUserParams{ID: person, UserID: &user})
}

// AdminRemoveMember takes a user out of the admin's household. Their person
// stays, with its accounts and spending, but loses the login; every session
// and device token of the user is revoked. The last owner can't be removed.
func (s *Service) AdminRemoveMember(ctx context.Context, user uuid.UUID) (Household, error) {
	p, err := requireAdmin(ctx)
	if err != nil {
		return Household{}, err
	}
	if p.HouseholdID == uuid.Nil {
		return Household{}, ErrNoHousehold
	}
	if user == p.UserID {
		return Household{}, ErrSelfRemoval
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.LockHouseholdForMembers(ctx, p.HouseholdID); err != nil {
			return err
		}
		m, err := q.GetMembership(ctx, user)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && m.HouseholdID != p.HouseholdID) {
			return ErrNotMember
		}
		if err != nil {
			return err
		}
		if m.Role == HouseholdOwner {
			if n, err := q.CountHouseholdOwners(ctx, p.HouseholdID); err != nil {
				return err
			} else if n <= 1 {
				return ErrLastOwner
			}
		}
		if _, err := q.DeleteMembership(ctx, dbq.DeleteMembershipParams{UserID: user, HouseholdID: p.HouseholdID}); err != nil {
			return err
		}
		person, err := q.GetPersonByUser(ctx, &user)
		if err != nil {
			return err
		}
		if err := q.DetachPersonOfUser(ctx, &user); err != nil {
			return err
		}
		if err := q.RevokeUserSessions(ctx, user); err != nil {
			return err
		}
		if err := q.RevokeUserDeviceTokens(ctx, user); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "household.member_remove", audit.UserTarget(user), nil, map[string]any{"role": m.Role, "person": person.ID.String()})
	})
	if err != nil {
		return Household{}, err
	}
	hh, err := s.q.GetHousehold(ctx, p.HouseholdID)
	if err != nil {
		return Household{}, err
	}
	return s.household(ctx, s.q, hh)
}

// GetHousehold returns the caller's household and its members.
func (s *Service) GetHousehold(ctx context.Context) (Household, error) {
	id, err := HouseholdID(ctx)
	if err != nil {
		return Household{}, err
	}
	hh, err := s.q.GetHousehold(ctx, id)
	if err != nil {
		return Household{}, err
	}
	return s.household(ctx, s.q, hh)
}

func (s *Service) household(ctx context.Context, q *dbq.Queries, hh dbq.Household) (Household, error) {
	rows, err := q.ListMembers(ctx, hh.ID)
	if err != nil {
		return Household{}, err
	}
	out := Household{ID: hh.ID, Name: hh.Name, Members: make([]Member, len(rows))}
	for i, r := range rows {
		out.Members[i] = Member{UserID: r.UserID, PersonID: r.PersonID, DisplayName: r.DisplayName, Role: r.Role}
	}
	return out, nil
}

// AdminUser is a user as the admin list shows them.
type AdminUser struct {
	User           dbq.AppUser
	HouseholdID    uuid.UUID
	HouseholdRole  string
	ActiveSessions int
}

// Pending reports a user who signed in but isn't in a household yet.
func (u AdminUser) Pending() bool { return u.HouseholdID == uuid.Nil }

// AdminListUsers lists everyone who has signed in, pending users included.
func (s *Service) AdminListUsers(ctx context.Context) ([]AdminUser, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}
	users, err := s.q.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := s.q.ListMemberships(ctx)
	if err != nil {
		return nil, err
	}
	live, err := s.q.CountActiveSessionsByUser(ctx, s.now())
	if err != nil {
		return nil, err
	}
	sessions := make(map[uuid.UUID]int, len(live))
	for _, r := range live {
		sessions[r.UserID] = int(r.Sessions)
	}
	first := make(map[uuid.UUID]dbq.ListMembershipsRow, len(ms))
	for _, m := range ms {
		if _, ok := first[m.UserID]; !ok {
			first[m.UserID] = m
		}
	}
	out := make([]AdminUser, len(users))
	for i, u := range users {
		m := first[u.ID]
		out[i] = AdminUser{User: u, HouseholdID: m.HouseholdID, HouseholdRole: m.Role, ActiveSessions: sessions[u.ID]}
	}
	return out, nil
}

// AdminAddMember puts a pending user into the admin's household. With a
// person, the user is linked to that existing person (accounts and spending
// stay with them); without, a new person is created.
func (s *Service) AdminAddMember(ctx context.Context, user uuid.UUID, role string, person *uuid.UUID) (Household, error) {
	p, err := requireAdmin(ctx)
	if err != nil {
		return Household{}, err
	}
	if p.HouseholdID == uuid.Nil {
		return Household{}, ErrNoHousehold
	}
	if role != HouseholdOwner && role != HouseholdMember {
		return Household{}, &ValidationError{Field: "role", Msg: "must be owner or member"}
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		target, err := q.GetUser(ctx, user)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if target.Status != StatusActive {
			return ErrAccountDisabled
		}
		if _, err := q.GetMembership(ctx, user); err == nil {
			return ErrAlreadyMember
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		detail := map[string]any{"role": role}
		if person == nil {
			err = s.addMember(ctx, q, p.HouseholdID, user, role)
		} else {
			detail["person"] = person.String()
			err = s.linkMember(ctx, q, p.HouseholdID, user, role, *person)
		}
		if err != nil {
			if isUniqueViolation(err) {
				return ErrAlreadyMember
			}
			return err
		}
		return audit.Record(ctx, tx, "household.member_add", audit.UserTarget(user), nil, detail)
	})
	if err != nil {
		return Household{}, err
	}
	hh, err := s.q.GetHousehold(ctx, p.HouseholdID)
	if err != nil {
		return Household{}, err
	}
	return s.household(ctx, s.q, hh)
}

// AdminRevokeSessions signs a user out everywhere: every live session and
// device token is revoked. The user can sign in again while they are still in
// the identity provider's groups.
func (s *Service) AdminRevokeSessions(ctx context.Context, user uuid.UUID) error {
	if _, err := requireAdmin(ctx); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if _, err := q.GetUser(ctx, user); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if err := q.RevokeUserSessions(ctx, user); err != nil {
			return err
		}
		if err := q.RevokeUserDeviceTokens(ctx, user); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "user.sessions_revoke", audit.UserTarget(user), nil, nil)
	})
}
