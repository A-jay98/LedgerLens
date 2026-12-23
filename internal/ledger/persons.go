package ledger

import (
	"context"
	"errors"
	"net/http"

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
	// Accounts held and transactions (or parts of them) attributed to the person.
	Accounts, Transactions, Rules int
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
		out[i] = Person{ID: r.ID, DisplayName: r.DisplayName, HasLogin: r.HasLogin, Accounts: int(r.Accounts), Transactions: int(r.Transactions), Rules: int(r.Rules)}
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

// DeletePerson removes a person who has no login. A person who holds accounts
// or has spending attributed needs reassignTo: a person of the household who
// takes all of it over, in the same transaction.
func (s *Service) DeletePerson(ctx context.Context, id uuid.UUID, reassignTo *uuid.UUID) error {
	sc, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return s.inSetupTx(ctx, sc.household, "person", func(q *dbq.Queries, tx pgx.Tx) error {
		src, err := q.LockHouseholdPerson(ctx, dbq.LockHouseholdPersonParams{ID: id, Household: sc.household})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		}
		if err != nil {
			return err
		}
		if src.UserID != nil {
			return apperr.New(http.StatusConflict, "person_has_login", "Remove their login from the household first.")
		}
		if reassignTo != nil {
			if *reassignTo == id {
				return apperr.Invalid("reassignTo must be someone else")
			}
			dst, err := q.LockHouseholdPerson(ctx, dbq.LockHouseholdPersonParams{ID: *reassignTo, Household: sc.household})
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.Invalid("reassignTo isn't in this household")
			}
			if err != nil {
				return err
			}
			_ = dst
			if err := reassignPerson(ctx, q, id, *reassignTo); err != nil {
				return err
			}
		}
		// Nothing may point at the person now: the foreign keys would otherwise
		// drop holdings or blank the spending silently.
		used, err := q.PersonInUse(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return apperr.New(http.StatusConflict, "person_in_use", "They hold accounts or have spending. Choose who takes it over.")
		}
		if n, err := q.DeleteHouseholdPerson(ctx, dbq.DeleteHouseholdPersonParams{ID: id, Household: sc.household}); err != nil {
			return err
		} else if n == 0 {
			return apperr.NotFound()
		}
		detail := map[string]any{}
		if reassignTo != nil {
			detail["reassignedTo"] = reassignTo.String()
		}
		return audit.Record(ctx, tx, "person.delete", auditTarget("person", id), nil, detail)
	})
}

// reassignPerson moves everything attributed to source over to target.
func reassignPerson(ctx context.Context, q *dbq.Queries, source, target uuid.UUID) error {
	// Where the target already holds an account, keep the source's statement matching details.
	if err := q.MergeCollidingHolders(ctx, dbq.MergeCollidingHoldersParams{Source: source, Target: target}); err != nil {
		return err
	}
	dropped, err := q.DropCollidingHolders(ctx, dbq.DropCollidingHoldersParams{Source: source, Target: target})
	if err != nil {
		return err
	}
	var primary []uuid.UUID
	for _, d := range dropped {
		if d.Role == "primary" {
			primary = append(primary, d.AccountID)
		}
	}
	if len(primary) > 0 {
		if err := q.PromoteHolderToPrimary(ctx, dbq.PromoteHolderToPrimaryParams{Target: target, Accounts: primary}); err != nil {
			return err
		}
	}
	if err := q.MoveHolders(ctx, dbq.MoveHoldersParams{Source: source, Target: target}); err != nil {
		return err
	}
	if err := q.MoveRulePerson(ctx, dbq.MoveRulePersonParams{Source: source, Target: target}); err != nil {
		return err
	}
	if err := q.MoveTxnPerson(ctx, dbq.MoveTxnPersonParams{Source: source, Target: target}); err != nil {
		return err
	}
	return q.MoveSplitPerson(ctx, dbq.MoveSplitPersonParams{Source: source, Target: target})
}
