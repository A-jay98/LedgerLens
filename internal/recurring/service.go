// Package recurring finds repeating charges and income (bills, subscriptions,
// pay) in the ledger and serves the Bills API. Its Run is the after-import
// pipeline's third step; docs/recurring.md has the rules.
package recurring

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/insights"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Config is what the recurring service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Blobs    blob.Store
	Jobs     *jobs.Client
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Service is the recurring feature. Handlers in internal/httpapi only map types onto it.
type Service struct {
	pool     *pgxpool.Pool
	settings *settings.Store
	blobs    blob.Store
	jobs     *jobs.Client
	now      func() time.Time
	insights *insights.Service
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		pool: c.Pool, settings: c.Settings, blobs: c.Blobs, jobs: c.Jobs, now: now,
		insights: insights.New(insights.Config{Pool: c.Pool, Now: now}),
	}
}

func (s *Service) today() time.Time {
	n := s.now().In(time.Local)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func pgDatePtr(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgDate(*t)
}

func dateOf(d pgtype.Date) time.Time {
	return time.Date(d.Time.Year(), d.Time.Month(), d.Time.Day(), 0, 0, 0, 0, time.UTC)
}

func datePtr(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := dateOf(d)
	return &t
}

// categoryTree finds the built-in top-level category (by key) of any category.
type categoryTree struct {
	parent map[uuid.UUID]*uuid.UUID
	key    map[uuid.UUID]string
}

func (t categoryTree) rootKey(id *uuid.UUID) string {
	for i := 0; id != nil && i < 8; i++ {
		p := t.parent[*id]
		if p == nil {
			k := t.key[*id]
			return k
		}
		id = p
	}
	return ""
}

// Run finds the household's recurring series from its last 13 months and
// brings the stored series in line. It is the recurring step of the pipeline:
// whole household, idempotent, and it never touches a choice the user made
// (kind, cancelled, dismissed).
func (s *Service) Run(ctx context.Context, hh uuid.UUID) error {
	today := s.today()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "recurring:"+hh.String()); err != nil {
			return err
		}
		return s.run(ctx, dbq.New(tx), hh, today)
	})
	if err != nil {
		return fmt.Errorf("recurring: %w", err)
	}
	return nil
}

type groupKey struct {
	merchant, account uuid.UUID
	income            bool
}

func (s *Service) run(ctx context.Context, q *dbq.Queries, hh uuid.UUID, today time.Time) error {
	since := time.Date(today.Year(), today.Month()-LookbackMonths, 1, 0, 0, 0, 0, time.UTC)
	rows, err := q.RecurringCandidates(ctx, dbq.RecurringCandidatesParams{HouseholdID: hh, Since: pgDate(since)})
	if err != nil {
		return err
	}
	cats, err := q.RecurringCategories(ctx, hh)
	if err != nil {
		return err
	}
	tree := categoryTree{parent: map[uuid.UUID]*uuid.UUID{}, key: map[uuid.UUID]string{}}
	for _, c := range cats {
		tree.parent[c.ID] = c.ParentID
		if c.Key != nil {
			tree.key[c.ID] = *c.Key
		}
	}
	cov, err := q.RecurringCoverage(ctx, hh)
	if err != nil {
		return err
	}
	type span struct{ from, to time.Time }
	spans := map[uuid.UUID][]span{}
	for _, c := range cov {
		if c.AccountID == nil {
			continue
		}
		spans[*c.AccountID] = append(spans[*c.AccountID], span{dateOf(c.PeriodStart), dateOf(c.PeriodEnd)})
	}
	covered := func(acct uuid.UUID) func(time.Time) bool {
		return func(d time.Time) bool {
			return slices.ContainsFunc(spans[acct], func(sp span) bool { return !d.Before(sp.from) && !d.After(sp.to) })
		}
	}

	groups := map[groupKey][]hit{}
	latestCat := map[groupKey]*uuid.UUID{}
	latestOn := map[groupKey]time.Time{}
	catOf := map[uuid.UUID]*uuid.UUID{}
	for _, r := range rows {
		k := groupKey{r.MerchantID, r.AccountID, r.AmountCents > 0}
		on := dateOf(r.PostedOn)
		groups[k] = append(groups[k], hit{ID: r.ID, On: on, Cents: r.AmountCents})
		catOf[r.ID] = r.CategoryID
		if !on.Before(latestOn[k]) {
			latestOn[k], latestCat[k] = on, r.CategoryID
		}
	}

	type candidate struct {
		key   groupKey
		found Found
		sum   Summary
		subs  bool // its latest charge is booked under Subscriptions
	}
	var cands []candidate
	for k, hits := range groups {
		flexible := !k.income && tree.rootKey(latestCat[k]) == "home"
		for _, f := range detect(hits, flexible) {
			c := candidate{key: k, found: f, sum: summarise(f)}
			last := f.Hits[len(f.Hits)-1].ID
			c.subs = tree.rootKey(catOf[last]) == "subscriptions"
			cands = append(cands, c)
		}
	}
	// Longer series claim an existing row first; the rest is for determinism.
	slices.SortFunc(cands, func(a, b candidate) int {
		if c := len(b.found.Hits) - len(a.found.Hits); c != 0 {
			return c
		}
		if c := a.sum.LastOn.Compare(b.sum.LastOn); c != 0 {
			return c
		}
		return strings.Compare(a.found.Hits[0].ID.String(), b.found.Hits[0].ID.String())
	})

	existing, err := q.RecurringSeriesAll(ctx, hh)
	if err != nil {
		return err
	}
	owned, err := q.RecurringSeriesTxns(ctx, hh)
	if err != nil {
		return err
	}
	owner := map[uuid.UUID]uuid.UUID{}
	for _, o := range owned {
		owner[o.TxnID] = o.SeriesID
	}
	byID := map[uuid.UUID]*dbq.RecurringSeriesAllRow{}
	for i := range existing {
		byID[existing[i].ID] = &existing[i]
	}

	// Match each found series to the stored one that shares most of its charges.
	type plan struct {
		row *dbq.RecurringSeriesAllRow // nil: new
		c   *candidate
	}
	var plans []plan
	claimed := map[uuid.UUID]bool{}
	for i := range cands {
		c := &cands[i]
		votes := map[uuid.UUID]int{}
		for _, h := range c.found.Hits {
			if id, ok := owner[h.ID]; ok {
				r := byID[id]
				if r.MerchantID == c.key.merchant && r.AccountID == c.key.account && r.Cadence == c.found.Cadence && !claimed[id] {
					votes[id]++
				}
			}
		}
		var best uuid.UUID
		for id, n := range votes {
			if n > votes[best] || (n == votes[best] && n > 0 && id.String() < best.String()) {
				best = id
			}
		}
		if votes[best] > 0 {
			claimed[best] = true
			plans = append(plans, plan{byID[best], c})
		} else {
			plans = append(plans, plan{nil, c})
		}
	}

	// Stored series that are no longer found go, unless the user has a say in them.
	for i := range existing {
		r := &existing[i]
		if claimed[r.ID] {
			continue
		}
		if r.KindSource == "auto" && (r.Status == "active" || r.Status == "ended") {
			if err := q.RecurringDeleteSeries(ctx, dbq.RecurringDeleteSeriesParams{ID: r.ID, HouseholdID: hh}); err != nil {
				return err
			}
			delete(byID, r.ID)
		}
	}
	// The variant of a new row: the lowest one free for its merchant, account and cadence.
	taken := map[string]bool{}
	vkey := func(m, a uuid.UUID, cad string, v int16) string { return fmt.Sprintf("%s/%s/%s/%d", m, a, cad, v) }
	for _, r := range byID {
		taken[vkey(r.MerchantID, r.AccountID, r.Cadence, r.Variant)] = true
	}

	if err := q.RecurringClearTxns(ctx, hh); err != nil {
		return err
	}
	for _, p := range plans {
		c, sum := p.c, p.c.sum
		spec := specOf(c.found.Cadence)
		missed := missedCycles(spec, sum.NextOn, c.found.Anchor, today, covered(c.key.account))
		kind := KindBill
		switch {
		case c.key.income:
			kind = KindIncome
		case c.subs:
			kind = KindSubscription
		}
		status, reactivated := "active", (*time.Time)(nil)
		id := uuid.Nil
		if r := p.row; r != nil {
			id = r.ID
			if r.KindSource == "user" {
				kind = r.Kind
			}
			status, reactivated = r.Status, datePtr(r.ReactivatedOn)
			switch r.Status {
			case "cancelled":
				if sum.LastOn.After(dateOf(r.LastOn)) {
					status, reactivated = "active", &today
				}
			case "active", "ended":
				status = "active"
			}
		}
		if status == "active" && missed >= EndedAfterMissed {
			status = "ended"
		}
		if p.row == nil {
			var v int16
			for taken[vkey(c.key.merchant, c.key.account, c.found.Cadence, v)] {
				v++
			}
			taken[vkey(c.key.merchant, c.key.account, c.found.Cadence, v)] = true
			id = uuid.Must(uuid.NewV7())
			err = q.RecurringInsertSeries(ctx, dbq.RecurringInsertSeriesParams{
				ID: id, HouseholdID: hh, MerchantID: c.key.merchant, AccountID: c.key.account, Kind: kind, KindSource: "auto",
				Cadence: c.found.Cadence, Status: status, LastCents: sum.Last, PreviousCents: sum.Previous, ChangedOn: pgDatePtr(sum.ChangedOn),
				MinCents: sum.Min, MaxCents: sum.Max, FirstOn: pgDate(sum.First), LastOn: pgDate(sum.LastOn), NextOn: pgDate(sum.NextOn),
				Occurrences: int32(len(c.found.Hits)), Variant: v, ReactivatedOn: pgDatePtr(reactivated), //nolint:gosec // at most 60 hits
			})
		} else {
			err = q.RecurringUpdateSeries(ctx, dbq.RecurringUpdateSeriesParams{
				ID: id, HouseholdID: hh, Kind: kind, Status: status, LastCents: sum.Last, PreviousCents: sum.Previous, ChangedOn: pgDatePtr(sum.ChangedOn),
				MinCents: sum.Min, MaxCents: sum.Max, FirstOn: pgDate(sum.First), LastOn: pgDate(sum.LastOn), NextOn: pgDate(sum.NextOn),
				Occurrences: int32(len(c.found.Hits)), ReactivatedOn: pgDatePtr(reactivated), //nolint:gosec // at most 60 hits
			})
		}
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(c.found.Hits))
		for i, h := range c.found.Hits {
			ids[i] = h.ID
		}
		if err := q.RecurringAttachTxns(ctx, dbq.RecurringAttachTxnsParams{SeriesID: id, TxnIds: ids}); err != nil {
			return err
		}
	}
	return nil
}
