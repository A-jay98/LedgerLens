package ledger

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

const maxSplits = 100

// SplitInput is one part of a split transaction.
type SplitInput struct {
	AmountCents int64
	CategoryID  *uuid.UUID
	PersonID    *uuid.UUID
	Shared      bool // for everyone, equally; excludes PersonID
	Label       string
}

// SetSplits replaces the parts of a transaction. The parts must add up to its
// amount exactly; an empty list removes the split. A transfer or card payment
// cannot be split. The user has acted on it, so it leaves Review.
func (s *Service) SetSplits(ctx context.Context, id uuid.UUID, parts []SplitInput) (Txn, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return Txn{}, err
	}
	if len(parts) > maxSplits {
		return Txn{}, apperr.Invalid("a transaction has at most 100 parts")
	}
	err = s.inSetupTx(ctx, sc.household, "category", func(q *dbq.Queries, tx pgx.Tx) error {
		cur, err := q.LockTxn(ctx, dbq.LockTxnParams{ID: id, HouseholdID: sc.household})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			}
			return err
		}
		if len(parts) > 0 && (cur.Kind == "transfer" || cur.Kind == "card_payment") {
			return apperr.Invalid("a transfer or card payment cannot be split")
		}
		var sum int64
		for i := range parts {
			p := &parts[i]
			if p.AmountCents == 0 {
				return apperr.Invalid("a part cannot be zero")
			}
			sum += p.AmountCents
			label := strings.TrimSpace(p.Label)
			if utf8.RuneCountInString(label) > 200 || strings.ContainsFunc(label, unicode.IsControl) {
				return apperr.Invalid("label must be at most 200 characters, without control characters")
			}
			p.Label = label
			if p.Shared && p.PersonID != nil {
				return apperr.Invalid("a part is for a person or shared, not both")
			}
			if err := s.checkRefs(ctx, q, sc.household, p.CategoryID, p.PersonID); err != nil {
				return err
			}
		}
		if len(parts) > 0 && sum != cur.AmountCents {
			return apperr.Invalid("the parts must add up to the transaction's amount")
		}
		// Replacing or removing the parts an order wrote means it no longer explains the charge.
		if err := q.ReleaseOrderMatchIfSplit(ctx, dbq.ReleaseOrderMatchIfSplitParams{TxnID: id, HouseholdID: sc.household}); err != nil {
			return err
		}
		if err := q.DeleteTxnSplits(ctx, dbq.DeleteTxnSplitsParams{ID: id, HouseholdID: sc.household}); err != nil {
			return err
		}
		// The person has decided this charge: an estimate never comes back to it.
		if err := q.DeclineEstimate(ctx, dbq.DeclineEstimateParams{ID: id, HouseholdID: sc.household}); err != nil {
			return err
		}
		if len(parts) > 0 {
			in := dbq.InsertTxnSplitsParams{TxnID: id}
			for _, p := range parts {
				in.Ids = append(in.Ids, uuid.Must(uuid.NewV7()))
				in.Amounts = append(in.Amounts, p.AmountCents)
				in.CategoryIds = append(in.CategoryIds, orZero(p.CategoryID))
				in.PersonIds = append(in.PersonIds, orZero(p.PersonID))
				in.Shareds = append(in.Shareds, p.Shared)
				in.Labels = append(in.Labels, p.Label)
			}
			if err := q.InsertTxnSplits(ctx, in); err != nil {
				return err
			}
		}
		if err := q.MarkTxnReviewed(ctx, dbq.MarkTxnReviewedParams{ID: id, HouseholdID: sc.household}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "txn.split", auditTarget("txn", id), nil, map[string]any{"parts": len(parts)})
	})
	if err != nil {
		return Txn{}, err
	}
	return s.oneTxn(ctx, s.setupQueries(), sc.household, id)
}

func orZero(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}
