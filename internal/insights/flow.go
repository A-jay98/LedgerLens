package insights

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// FlowIncome is one source of a month's income.
type FlowIncome struct {
	Name       string
	CategoryID *uuid.UUID
	PersonID   *uuid.UUID
	Cents      int64
}

// FlowCategory is a category's own direct spending (a refund can make it negative).
type FlowCategory struct {
	CategoryID *uuid.UUID
	Cents      int64
}

// FlowAccount is what one account spent and its biggest top-level category.
type FlowAccount struct {
	AccountID     uuid.UUID
	TopCategoryID *uuid.UUID
	Cents         int64
}

// Flow is where a month's money came from and went.
type Flow struct {
	Month       string
	IncomeCents int64
	SpentCents  int64
	Income      []FlowIncome
	Categories  []FlowCategory
	Accounts    []FlowAccount
}

// Flow computes the money-flow view of a month (default: see Months).
func (s *Service) Flow(ctx context.Context, month *string, person *uuid.UUID) (Flow, error) {
	hh, err := s.householdAndPerson(ctx, person)
	if err != nil {
		return Flow{}, err
	}
	sn, err := s.load(ctx, hh, nil) // months only; totals come from the queries below
	if err != nil {
		return Flow{}, err
	}
	m, err := s.pickMonth(sn, month)
	if err != nil {
		return Flow{}, err
	}
	q := dbq.New(s.pool)
	first := m.first()
	inc, err := q.InsightsFlowIncome(ctx, dbq.InsightsFlowIncomeParams{HouseholdID: hh, Month: pgDate(first), PersonID: person})
	if err != nil {
		return Flow{}, fmt.Errorf("insights: flow income: %w", err)
	}
	cats, err := q.InsightsFlowCategories(ctx, dbq.InsightsFlowCategoriesParams{HouseholdID: hh, Month: pgDate(first), PersonID: person})
	if err != nil {
		return Flow{}, fmt.Errorf("insights: flow categories: %w", err)
	}
	accs, err := q.InsightsFlowAccounts(ctx, dbq.InsightsFlowAccountsParams{HouseholdID: hh, Month: pgDate(first), PersonID: person})
	if err != nil {
		return Flow{}, fmt.Errorf("insights: flow accounts: %w", err)
	}
	f := Flow{Month: m.String(), Income: []FlowIncome{}, Categories: []FlowCategory{}, Accounts: []FlowAccount{}}
	for _, r := range inc {
		f.IncomeCents += r.Cents
		f.Income = append(f.Income, FlowIncome{Name: r.Name, CategoryID: r.CategoryID, PersonID: r.PersonID, Cents: r.Cents})
	}
	for _, r := range cats {
		f.SpentCents -= r.Cents
		if r.Cents != 0 {
			f.Categories = append(f.Categories, FlowCategory{CategoryID: r.CategoryID, Cents: -r.Cents})
		}
	}
	slices.SortFunc(f.Categories, func(a, b FlowCategory) int {
		if c := cmpDesc(a.Cents, b.Cents); c != 0 {
			return c
		}
		return slices.Compare(idBytes(a.CategoryID), idBytes(b.CategoryID))
	})
	type acc struct {
		total int64
		best  uuid.UUID
		bestC int64
	}
	byAcc := map[uuid.UUID]*acc{}
	for _, r := range accs {
		a := byAcc[r.AccountID]
		if a == nil {
			a = &acc{}
			byAcc[r.AccountID] = a
		}
		a.total -= r.Cents
		if c := -r.Cents; r.CategoryID != nil && c > 0 && (c > a.bestC || (c == a.bestC && slices.Compare(r.CategoryID[:], a.best[:]) < 0)) {
			a.best, a.bestC = *r.CategoryID, c
		}
	}
	for id, a := range byAcc {
		if a.total != 0 {
			f.Accounts = append(f.Accounts, FlowAccount{AccountID: id, TopCategoryID: optID(a.best), Cents: a.total})
		}
	}
	slices.SortFunc(f.Accounts, func(a, b FlowAccount) int {
		if c := cmpDesc(a.Cents, b.Cents); c != 0 {
			return c
		}
		return slices.Compare(a.AccountID[:], b.AccountID[:])
	})
	return f, nil
}

func cmpDesc(a, b int64) int { return int(sign(b - a)) }

func idBytes(id *uuid.UUID) []byte {
	if id == nil {
		return []byte{0xff}
	}
	return id[:]
}
