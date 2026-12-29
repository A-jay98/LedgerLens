package ledger

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// AcceptSuggestions takes the LLM's suggested category for each listed
// transaction as the user's own. Each merchant gets a user rule, so its other
// transactions follow in the next pipeline pass. Transactions with nothing
// to accept (no suggestion, or a transfer or card payment) are left alone and
// not counted. An id that is not the household's fails the whole request.
func (s *Service) AcceptSuggestions(ctx context.Context, ids []uuid.UUID) (int, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	ids = slices.Compact(slices.SortedFunc(slices.Values(ids), func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) }))
	accepted := 0
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		rows, err := q.LockTxnsForAccept(ctx, dbq.LockTxnsForAcceptParams{HouseholdID: sc.household, Ids: ids})
		if err != nil {
			return err
		}
		if len(rows) != len(ids) {
			return apperr.NotFound()
		}
		cats, err := loadCategories(ctx, q, sc.household)
		if err != nil {
			return err
		}
		remembered := map[uuid.UUID]bool{}
		for _, r := range rows {
			if r.SuggestedCategoryID == nil || r.Kind == "transfer" || r.Kind == "card_payment" ||
				deref(r.CategorySource) == "user" || deref(r.CategorySource) == "link" {
				continue
			}
			// What was filed automatically is confirmed as shown, even if the merchant's suggestion changed since.
			target := r.SuggestedCategoryID
			if deref(r.CategorySource) == "llm" && r.CategoryID != nil {
				target = r.CategoryID
			}
			usable := slices.ContainsFunc(cats, func(c Category) bool { return c.ID == *target && !c.Archived })
			if !usable {
				continue
			}
			if err := q.AcceptTxnCategory(ctx, dbq.AcceptTxnCategoryParams{ID: r.ID, HouseholdID: sc.household, CategoryID: target}); err != nil {
				return err
			}
			if err := q.DeleteEstimateSplits(ctx, dbq.DeleteEstimateSplitsParams{ID: r.ID, HouseholdID: sc.household}); err != nil {
				return err
			}
			accepted++
			if !remembered[r.MerchantID] {
				remembered[r.MerchantID] = true
				if err := s.rememberMerchant(ctx, q, tx, sc.household, r.MerchantKey, target, nil, false, ""); err != nil {
					return err
				}
			}
		}
		if accepted == 0 {
			return nil
		}
		if err := audit.Record(ctx, tx, "review.accept", audit.Target{Type: "household", ID: sc.household.String()}, nil,
			map[string]any{"accepted": accepted, "merchants": len(remembered)}); err != nil {
			return err
		}
		return s.applyToPast(ctx, tx, sc.household, true)
	})
	return accepted, err
}
