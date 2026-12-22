package ledger

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// Person is someone money can belong to. Members who sign in have one
// automatically; others (a child, a partner without a login) are added here.
type Person struct {
	ID          uuid.UUID
	DisplayName string
	HasLogin    bool
}

const personNameMax = 80

// ListPersons returns the household's people, oldest first.
func (s *Service) ListPersons(ctx context.Context) ([]Person, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.setupQueries().ListHouseholdPersons(ctx, sc.household)
	if err != nil {
		return nil, err
	}
	out := make([]Person, len(rows))
	for i, r := range rows {
		out[i] = Person{ID: r.ID, DisplayName: r.DisplayName, HasLogin: r.HasLogin}
	}
	return out, nil
}

// CreatePerson adds a person without a login. Names are unique in a
// household, ignoring case.
func (s *Service) CreatePerson(ctx context.Context, displayName string) (Person, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Person{}, err
	}
	name, err := cleanName("displayName", displayName, personNameMax)
	if err != nil {
		return Person{}, err
	}
	var out Person
	err = s.inSetupTx(ctx, sc.household, "person", func(q *dbq.Queries, tx pgx.Tx) error {
		if err := s.requireFreeName(ctx, q, sc.household, name, uuid.Nil); err != nil {
			return err
		}
		r, err := q.CreateDetachedPerson(ctx, dbq.CreateDetachedPersonParams{ID: uuid.Must(uuid.NewV7()), HouseholdID: sc.household, DisplayName: name})
		if err != nil {
			return err
		}
		out = Person{ID: r.ID, DisplayName: r.DisplayName, HasLogin: r.HasLogin}
		return audit.Record(ctx, tx, "person.create", auditTarget("person", out.ID), nil, nil)
	})
	return out, err
}

// UpdatePerson renames a person of the caller's household.
func (s *Service) UpdatePerson(ctx context.Context, id uuid.UUID, displayName string) (Person, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Person{}, err
	}
	name, err := cleanName("displayName", displayName, personNameMax)
	if err != nil {
		return Person{}, err
	}
	var out Person
	err = s.inSetupTx(ctx, sc.household, "person", func(q *dbq.Queries, tx pgx.Tx) error {
		if err := s.requireFreeName(ctx, q, sc.household, name, id); err != nil {
			return err
		}
		r, err := q.RenameHouseholdPerson(ctx, dbq.RenameHouseholdPersonParams{ID: id, HouseholdID: sc.household, DisplayName: name})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		out = Person{ID: r.ID, DisplayName: r.DisplayName, HasLogin: r.HasLogin}
		return audit.Record(ctx, tx, "person.update", auditTarget("person", out.ID), nil, nil)
	})
	return out, err
}

func (s *Service) requireFreeName(ctx context.Context, q *dbq.Queries, household uuid.UUID, name string, except uuid.UUID) error {
	taken, err := q.HouseholdPersonNameTaken(ctx, dbq.HouseholdPersonNameTakenParams{Household: household, Name: name, SkipID: except})
	if err != nil {
		return err
	}
	if taken {
		return apperr.Conflict("a person with that name already exists")
	}
	return nil
}

// personsInHousehold reports whether every id is a person of the household.
func personsInHousehold(ctx context.Context, q *dbq.Queries, household uuid.UUID, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	n, err := q.CountHouseholdPersonsIn(ctx, dbq.CountHouseholdPersonsInParams{Household: household, Ids: ids})
	return int(n) == len(ids), err
}
