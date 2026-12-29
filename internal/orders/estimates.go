package orders

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Trip estimates: a charge at a shop where the household has saved receipts, but
// with no receipt of its own, is split by category in the proportions of those
// receipts. The parts are source "estimate": they are shown as estimates
// everywhere and are replaced by a receipt, or by parts a person makes. A charge
// is never estimated when a person chose its category, when it has parts a
// person or a receipt made, when an order is proposed or confirmed for it, or
// when a person removed its estimate.

// EstimatesEnabled turns trip estimates on or off. Off removes them all.
var EstimatesEnabled = settings.Define(settings.Def[bool]{
	Key: "estimates.enabled", Default: true,
	Description: "Split a charge at a shop where you saved receipts, but with no receipt of its own, by category in the " +
		"proportions of those receipts. Always shown as an estimate. Turning it off removes the estimates.",
})

// EstimatesMinReceipts is how many receipts a shop needs before it is guessed at.
var EstimatesMinReceipts = settings.Define(settings.Def[int]{
	Key: "estimates.min_receipts", Default: 3,
	Description: "Receipts a shop needs inside the lookback before its charges are estimated. With fewer, the charge is left as it is.",
	Validate:    settings.Between(1, 1000),
})

// EstimatesLookbackDays is how far back receipts count.
var EstimatesLookbackDays = settings.Define(settings.Def[int]{
	Key: "estimates.lookback_days", Default: 180,
	Description: "Only receipts from this many days back are used for estimates.",
	Validate:    settings.Between(7, 3650),
})

// EstimatesMinChargeCents is the smallest charge that is estimated.
var EstimatesMinChargeCents = settings.Define(settings.Def[int]{
	Key: "estimates.min_charge_cents", Default: 2000,
	Description: "Charges smaller than this (in cents) are not estimated: a snack is not a trip.",
	Validate:    settings.Between(0, 10_000_000),
})

const (
	// A category under this share (percent) of a shop's spending is left out of an estimate.
	estimateMinSharePercent = 3
	// At most this many parts in one estimate; the rest is spread over them.
	estimateMaxParts = 8
	estimateLabel    = "Estimated from past receipts"
)

// ShopHistory is what one shop's receipts say.
type ShopHistory struct {
	Receipts int
	// ByCategory is spending per category, tax included, all positive.
	ByCategory map[uuid.UUID]int64
}

// EstimatePart is one part of an estimate.
type EstimatePart struct {
	CategoryID uuid.UUID
	Cents      int64 // carries the charge's sign
}

// Estimate splits a charge in a shop's usual proportions. It adds up to the
// charge to the cent, and answers nil when there is too little to go on:
// fewer than minReceipts receipts, or none with a category.
func Estimate(h ShopHistory, minReceipts int, charge int64) []EstimatePart {
	if charge == 0 || h.Receipts < minReceipts || h.Receipts == 0 {
		return nil
	}
	var total int64
	type cat struct {
		id    uuid.UUID
		cents int64
	}
	var cats []cat
	for id, c := range h.ByCategory {
		if c > 0 {
			cats = append(cats, cat{id, c})
			total += c
		}
	}
	if total == 0 {
		return nil
	}
	// Biggest first; equal ones in a fixed order, so the same history gives the same parts.
	slices.SortFunc(cats, func(a, b cat) int {
		return cmp.Or(cmp.Compare(b.cents, a.cents), strings.Compare(a.id.String(), b.id.String()))
	})
	var kept []cat
	for _, c := range cats {
		if len(kept) < estimateMaxParts && c.cents*100 >= total*estimateMinSharePercent {
			kept = append(kept, c)
		}
	}
	if len(kept) == 0 {
		kept = cats[:1]
	}
	for len(kept) > 0 {
		weights := make([]int64, len(kept))
		for i, c := range kept {
			weights[i] = c.cents
		}
		parts, err := Spread(weights, abs(charge))
		if err == nil {
			out := make([]EstimatePart, len(parts))
			for i, p := range parts {
				if charge < 0 {
					p = -p
				}
				out[i] = EstimatePart{CategoryID: kept[i].id, Cents: p}
			}
			return out
		}
		kept = kept[:len(kept)-1] // the smallest part rounded to nothing: drop it
	}
	return nil
}

// estimateHistory loads each shop's history, keyed like a charge's merchant.
func (s *Service) estimateHistory(ctx context.Context, q *dbq.Queries, household uuid.UUID, since time.Time) (map[string]*ShopHistory, error) {
	day := pgtype.Date{Time: since, Valid: true}
	counts, err := q.EstimateReceiptCounts(ctx, dbq.EstimateReceiptCountsParams{HouseholdID: household, Since: day})
	if err != nil {
		return nil, err
	}
	rows, err := q.EstimateHistory(ctx, dbq.EstimateHistoryParams{HouseholdID: household, Since: day})
	if err != nil {
		return nil, err
	}
	out := map[string]*ShopHistory{}
	get := func(merchant string) *ShopHistory {
		k := orderShop(merchant)
		if k == "" {
			return nil
		}
		if out[k] == nil {
			out[k] = &ShopHistory{ByCategory: map[uuid.UUID]int64{}}
		}
		return out[k]
	}
	for _, c := range counts {
		if h := get(c.Merchant); h != nil {
			h.Receipts += int(c.Receipts)
		}
	}
	for _, r := range rows {
		if h := get(r.Merchant); h != nil && r.CategoryID != uuid.Nil {
			h.ByCategory[r.CategoryID] += r.TotalCents
		}
	}
	return out, nil
}

// RunEstimates is the estimates step of the pipeline. It looks at the whole
// household and is idempotent: it adds estimates where they are due, redoes
// them when the history changed, and removes those that no longer hold (a
// receipt or a person's parts came, history ran short, the setting went off).
func (s *Service) RunEstimates(ctx context.Context, household uuid.UUID) error {
	var added, removed int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		a, r, err := s.estimateTx(ctx, dbq.New(tx), household)
		added, removed = a, r
		return err
	})
	if err != nil {
		return err
	}
	if added+removed > 0 {
		slog.InfoContext(ctx, "orders: estimates done", "household", household, "written", added, "removed", removed)
	}
	return nil
}

func (s *Service) estimateTx(ctx context.Context, q *dbq.Queries, household uuid.UUID) (written, removed int, err error) {
	want := map[uuid.UUID][]EstimatePart{}
	var history map[string]*ShopHistory
	if EstimatesEnabled.Get(s.settings) {
		since := s.now().AddDate(0, 0, -EstimatesLookbackDays.Get(s.settings))
		history, err = s.estimateHistory(ctx, q, household, since)
		if err != nil {
			return 0, 0, err
		}
	}
	minReceipts := EstimatesMinReceipts.Get(s.settings)
	var shops []string
	for k, h := range history {
		if h.Receipts >= minReceipts {
			shops = append(shops, k)
		}
	}
	slices.Sort(shops)
	if len(shops) > 0 {
		after := uuid.Nil
		for {
			rows, err := q.ListEstimateCandidates(ctx, dbq.ListEstimateCandidatesParams{
				HouseholdID: household, Shops: shops, MinCents: int64(EstimatesMinChargeCents.Get(s.settings)), After: after, PageSize: pageRows,
			})
			if err != nil {
				return 0, 0, err
			}
			for _, r := range rows {
				if h := bestShop(history, shops, r.Shop); h != nil {
					if parts := Estimate(*h, minReceipts, r.AmountCents); parts != nil {
						want[r.ID] = parts
					}
				}
			}
			if len(rows) < pageRows {
				break
			}
			after = rows[len(rows)-1].ID
		}
	}

	have, err := q.ListEstimatedTxns(ctx, household)
	if err != nil {
		return 0, 0, err
	}
	// What no longer holds goes; what changed is written again.
	var todo []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, id := range have {
		seen[id] = true
		todo = append(todo, id)
	}
	for id := range want {
		if !seen[id] {
			todo = append(todo, id)
		}
	}
	slices.SortFunc(todo, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	for _, id := range todo {
		t, err := q.LockTxnForEstimate(ctx, dbq.LockTxnForEstimateParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		} else if err != nil {
			return 0, 0, err
		}
		parts, ok := want[id]
		if t.Blocked {
			ok = false // a person got there first
		}
		if seen[id] {
			existing, err := q.ListTxnSplits(ctx, dbq.ListTxnSplitsParams{HouseholdID: household, TxnIds: []uuid.UUID{id}})
			if err != nil {
				return 0, 0, err
			}
			if ok && sameEstimate(parts, existing) {
				continue
			}
			if err := q.DeleteEstimateSplits(ctx, dbq.DeleteEstimateSplitsParams{ID: id, HouseholdID: household}); err != nil {
				return 0, 0, err
			}
			if !ok {
				removed++
			}
		}
		if !ok {
			continue
		}
		in := dbq.InsertEstimateSplitsParams{TxnID: id}
		var sum int64
		for _, p := range parts {
			in.Ids = append(in.Ids, uuid.Must(uuid.NewV7()))
			in.Amounts = append(in.Amounts, p.Cents)
			in.CategoryIds = append(in.CategoryIds, p.CategoryID)
			in.Labels = append(in.Labels, estimateLabel)
			sum += p.Cents
		}
		if sum != t.AmountCents {
			return 0, 0, fmt.Errorf("orders: estimate does not add up to the charge") // a bug, never data
		}
		if err := q.InsertEstimateSplits(ctx, in); err != nil {
			return 0, 0, err
		}
		written++
	}
	return written, removed, nil
}

// sameEstimate reports whether the stored parts are exactly these.
func sameEstimate(parts []EstimatePart, stored []dbq.ListTxnSplitsRow) bool {
	if len(parts) != len(stored) {
		return false
	}
	type key struct {
		c uuid.UUID
		n int64
	}
	m := map[key]int{}
	for _, p := range parts {
		m[key{p.CategoryID, p.Cents}]++
	}
	for _, r := range stored {
		if r.Source != "estimate" || r.CategoryID == nil {
			return false
		}
		k := key{*r.CategoryID, r.AmountCents}
		if m[k] == 0 {
			return false
		}
		m[k]--
	}
	return true
}

// bestShop picks the history for a charge's merchant: the shop whose name it
// contains, the one with most receipts if several.
func bestShop(history map[string]*ShopHistory, shops []string, merchant string) *ShopHistory {
	var best *ShopHistory
	for _, k := range shops {
		if h := history[k]; strings.Contains(merchant, k) && (best == nil || h.Receipts > best.Receipts) {
			best = h
		}
	}
	return best
}

// DeclineEstimate takes the estimate off a charge and keeps it from coming back.
// Parts that are not estimates are left alone.
func (s *Service) DeclineEstimate(ctx context.Context, txn uuid.UUID) error {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		if _, err := q.LockTxnForEstimate(ctx, dbq.LockTxnForEstimateParams{ID: txn, HouseholdID: household}); errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if err := q.DeleteEstimateSplits(ctx, dbq.DeleteEstimateSplitsParams{ID: txn, HouseholdID: household}); err != nil {
			return err
		}
		if err := q.DeclineEstimate(ctx, dbq.DeclineEstimateParams{ID: txn, HouseholdID: household}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "txn.estimate_decline", audit.Target{Type: "txn", ID: txn.String()}, nil, nil)
	})
}
