package categorise

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/ledger"
)

// pageSize bounds how many transactions one pass holds in memory at a time.
const pageSize = 2000

// Run is the categorise step of the after-import pipeline. It decides kind,
// category, person and Review reason for every transaction of the household
// from its rules, statement hints and the merchant's LLM suggestion. It is
// idempotent, and a field whose source is "user" is never touched.
func (s *Service) Run(ctx context.Context, household uuid.UUID) error {
	q := dbq.New(s.pool)
	cas, accountKind, err := s.load(ctx, q, household)
	if err != nil {
		return err
	}
	var seen, changed int
	after := uuid.Nil
	for {
		rows, err := q.ListCascadePage(ctx, dbq.ListCascadePageParams{HouseholdID: household, After: after, PageSize: pageSize})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		after = rows[len(rows)-1].ID
		seen += len(rows)
		var w dbq.ApplyCascadeParams
		w.HouseholdID = household
		for _, r := range rows {
			d := cas.Decide(rowOf(r, accountKind[r.AccountID]))
			if !differs(r, d) {
				continue
			}
			w.Ids = append(w.Ids, r.ID)
			w.Kinds = append(w.Kinds, d.Kind)
			w.KindSources = append(w.KindSources, d.KindSource)
			w.CategoryIds = append(w.CategoryIds, orNil(d.Category))
			w.CategorySources = append(w.CategorySources, d.CategorySource)
			w.PersonIds = append(w.PersonIds, orNil(d.Person))
			w.PersonSources = append(w.PersonSources, d.PersonSource)
			w.Shareds = append(w.Shareds, d.Shared)
			w.RuleIds = append(w.RuleIds, orNil(d.Rule))
			w.Reviews = append(w.Reviews, d.Review)
		}
		if len(w.Ids) > 0 {
			n, err := q.ApplyCascade(ctx, w)
			if err != nil {
				return err
			}
			changed += int(n)
		}
	}
	slog.InfoContext(ctx, "categorise: pass done", "household", household, "transactions", seen, "changed", changed)
	return nil
}

func (s *Service) load(ctx context.Context, q *dbq.Queries, household uuid.UUID) (*Cascade, map[uuid.UUID]string, error) {
	ruleRows, err := q.ListHouseholdRules(ctx, household)
	if err != nil {
		return nil, nil, err
	}
	rules := make([]ledger.Rule, len(ruleRows))
	for i, r := range ruleRows {
		rules[i] = ledger.Rule{
			ID: r.ID, Source: r.Source, Priority: int(r.Priority), MatchType: r.MatchType, Pattern: r.Pattern,
			AccountID: r.AccountID, AccountKind: str(r.AccountKind), Direction: str(r.Direction),
			MinAbsCents: r.MinAbsCents, MaxAbsCents: r.MaxAbsCents,
			SetCategory: r.SetCategoryID, SetPerson: personUnlessShared(r.SetPersonID, r.SetShared), SetShared: r.SetShared, SetKind: str(r.SetKind),
		}
	}
	catRows, err := q.ListHouseholdCategories(ctx, household)
	if err != nil {
		return nil, nil, err
	}
	cats := make([]Category, len(catRows))
	for i, c := range catRows {
		cats[i] = Category{ID: c.ID, Key: str(c.Key), Name: c.Name, Archived: c.ArchivedAt != nil}
	}
	holderRows, err := q.ListCascadeHolders(ctx, household)
	if err != nil {
		return nil, nil, err
	}
	holders := map[uuid.UUID][]Holder{}
	for _, h := range holderRows {
		holders[h.AccountID] = append(holders[h.AccountID], Holder{
			PersonID: h.PersonID, Primary: h.Role == "primary", CardLast4: h.CardLast4, StatementName: h.StatementName,
		})
	}
	accRows, err := q.ListCascadeAccounts(ctx, household)
	if err != nil {
		return nil, nil, err
	}
	kinds := make(map[uuid.UUID]string, len(accRows))
	sharedDefault := map[uuid.UUID]bool{}
	for _, a := range accRows {
		kinds[a.ID] = a.Kind
		sharedDefault[a.ID] = a.DefaultShared
	}
	cas, err := NewCascade(rules, cats, holders, sharedDefault, Options{
		ConfidentAt:  float32(ConfidentAt.Get(s.settings)) / 100,
		AskPerson:    AskPerson.Get(s.settings),
		AutoAccept:   AutoAccept.Get(s.settings),
		AutoAt:       float32(AutoAcceptAt.Get(s.settings)) / 100,
		AutoMaxCents: int64(AutoAcceptMaxCents.Get(s.settings)),
	})
	return cas, kinds, err
}

func rowOf(r dbq.ListCascadePageRow, accountKind string) Row {
	row := Row{
		ID: r.ID, AccountID: r.AccountID, AccountKind: accountKind, AmountCents: r.AmountCents,
		Descriptor: r.Description, MerchantKey: r.MerchantKey,
		SuggestedCategory: r.SuggestedCategoryID, Kind: r.Kind, KindSource: r.KindSource,
		CategoryID: r.CategoryID, CategorySource: str(r.CategorySource),
		PersonID: personUnlessShared(r.PersonID, r.Shared), PersonSource: str(r.PersonSource), Shared: r.Shared,
		CategoryHint: r.CategoryHint, KindHint: r.KindHint, Reviewed: r.ReviewedAt != nil,
	}
	if r.SuggestedConfidence != nil {
		row.SuggestedConfidence = *r.SuggestedConfidence
	}
	if r.Holders == 1 { // lines that disagree on the cardholder say nothing
		row.Cardholder = r.Cardholder
	}
	return row
}

// differs reports whether the decision changes what is stored.
func differs(r dbq.ListCascadePageRow, d Decision) bool {
	return r.Kind != d.Kind || r.KindSource != d.KindSource ||
		!sameID(r.CategoryID, d.Category) || str(r.CategorySource) != d.CategorySource ||
		!sameID(personUnlessShared(r.PersonID, r.Shared), d.Person) || r.Shared != d.Shared || str(r.PersonSource) != d.PersonSource ||
		!sameID(r.RuleID, d.Rule) || str(r.Review) != d.Review
}

// personUnlessShared: shared wins over a person left on the row by an older release.
func personUnlessShared(p *uuid.UUID, shared bool) *uuid.UUID {
	if shared {
		return nil
	}
	return p
}

func sameID(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func orNil(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func str(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
