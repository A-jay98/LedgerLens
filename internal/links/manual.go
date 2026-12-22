package links

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// Create links two transactions by hand. from is the refund, or the side that
// received the money. A hand-made link is confirmed at once and, being the
// user's word, sets the kind (and a refund's category) even where a rule or
// default had decided otherwise. It answers with the link's id.
func (s *Service) Create(ctx context.Context, kind string, from, to uuid.UUID) (uuid.UUID, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if kind != KindRefund && kind != KindTransfer && kind != KindCardPayment {
		return uuid.Nil, apperr.Invalid("unknown link kind")
	}
	if from == to {
		return uuid.Nil, apperr.Invalid("a transaction cannot be linked to itself")
	}
	var id uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		rows, err := q.LockLinkTxns(ctx, dbq.LockLinkTxnsParams{HouseholdID: household, Ids: []uuid.UUID{from, to}})
		if err != nil {
			return err
		}
		if len(rows) != 2 {
			return apperr.NotFound()
		}
		var f, t dbq.LockLinkTxnsRow
		for _, r := range rows {
			if r.ID == from {
				f = r
			} else {
				t = r
			}
		}
		if err := checkPair(kind, f, t); err != nil {
			return err
		}
		both := kind != KindRefund
		n, err := q.LiveLinkConflicts(ctx, dbq.LiveLinkConflictsParams{
			HouseholdID: household, SkipID: uuid.Nil, Ids: []uuid.UUID{from, to}, BothSides: both,
		})
		if err != nil {
			return err
		}
		if n > 0 {
			return apperr.Conflict("a transaction is already linked; remove that link first")
		}
		if kind == KindRefund {
			// A refund is only ever one purchase's: but a purchase may take several refunds,
			// so the refund side (from) is all that is exclusive.
			if err := checkCapacity(ctx, q, household, f, t); err != nil {
				return err
			}
		}
		if id, err = q.UpsertManualLink(ctx, dbq.UpsertManualLinkParams{
			ID: uuid.New(), HouseholdID: household, FromTxn: from, ToTxn: to, Kind: kind,
		}); err != nil {
			return err
		}
		if err := q.DeleteSuggestedAround(ctx, dbq.DeleteSuggestedAroundParams{
			HouseholdID: household, SkipID: id, Ids: []uuid.UUID{from, to}, BothSides: both,
		}); err != nil {
			return err
		}
		if err := applyLink(ctx, q, household, kind, from, to, true); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "link.create", audit.Target{Type: "link", ID: id.String()}, nil, map[string]any{"kind": kind})
	})
	return id, err
}

// Decide confirms or rejects a link. Rejecting a live link frees its
// transactions: what they took from it is undone and the pair is never
// proposed again.
func (s *Service) Decide(ctx context.Context, id uuid.UUID, status string) error {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return err
	}
	if status != StatusConfirmed && status != StatusRejected {
		return apperr.Invalid("status must be confirmed or rejected")
	}
	var freed bool
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		l, err := q.LockLink(ctx, dbq.LockLinkParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if l.Status == status {
			return nil
		}
		ids := []uuid.UUID{l.FromTxn, l.ToTxn}
		if status == StatusRejected {
			if err := q.SetLinkStatus(ctx, dbq.SetLinkStatusParams{ID: id, HouseholdID: household, Status: status}); err != nil {
				return err
			}
			if l.Status == StatusAuto || l.Status == StatusConfirmed {
				reverted, err := q.RevertLinkKinds(ctx, dbq.RevertLinkKindsParams{HouseholdID: household, Ids: ids})
				if err != nil {
					return err
				}
				freed = len(reverted) > 0
			}
			return audit.Record(ctx, tx, "link.reject", audit.Target{Type: "link", ID: id.String()}, map[string]any{"status": l.Status}, nil)
		}
		// Confirm: the pair must still be valid and unclaimed.
		rows, err := q.LockLinkTxns(ctx, dbq.LockLinkTxnsParams{HouseholdID: household, Ids: ids})
		if err != nil {
			return err
		}
		if len(rows) != 2 {
			return apperr.NotFound()
		}
		var f, t dbq.LockLinkTxnsRow
		for _, r := range rows {
			if r.ID == l.FromTxn {
				f = r
			} else {
				t = r
			}
		}
		if err := checkPair(l.Kind, f, t); err != nil {
			return err
		}
		both := l.Kind != KindRefund
		n, err := q.LiveLinkConflicts(ctx, dbq.LiveLinkConflictsParams{HouseholdID: household, SkipID: id, Ids: ids, BothSides: both})
		if err != nil {
			return err
		}
		if n > 0 {
			return apperr.Conflict("a transaction is already linked; remove that link first")
		}
		if l.Kind == KindRefund {
			if err := checkCapacity(ctx, q, household, f, t); err != nil {
				return err
			}
		}
		if err := q.SetLinkStatus(ctx, dbq.SetLinkStatusParams{ID: id, HouseholdID: household, Status: status}); err != nil {
			return err
		}
		if err := q.DeleteSuggestedAround(ctx, dbq.DeleteSuggestedAroundParams{HouseholdID: household, SkipID: id, Ids: ids, BothSides: both}); err != nil {
			return err
		}
		if err := applyLink(ctx, q, household, l.Kind, l.FromTxn, l.ToTxn, false); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "link.confirm", audit.Target{Type: "link", ID: id.String()}, map[string]any{"status": l.Status}, nil)
	})
	if err != nil {
		return err
	}
	if freed && s.recat != nil {
		if err := s.recat(ctx, household); err != nil {
			slog.WarnContext(ctx, "links: re-categorising after a rejected link failed", "household", household, "err", err)
		}
	}
	return nil
}

// checkPair verifies a link's two halves make sense for its kind.
func checkPair(kind string, from, to dbq.LockLinkTxnsRow) error {
	if from.AmountCents <= 0 || to.AmountCents >= 0 {
		return apperr.Invalid("a link joins a credit to a debit")
	}
	switch kind {
	case KindRefund:
		if to.Kind == KindTransfer || to.Kind == KindCardPayment {
			return apperr.Invalid("that transaction is a transfer, not a purchase")
		}
		if from.AmountCents > -to.AmountCents {
			return apperr.Invalid("a refund cannot be larger than the purchase")
		}
	default:
		if from.AmountCents != -to.AmountCents {
			return apperr.Invalid("the two halves of a transfer must be for the same amount")
		}
		if from.AccountID == to.AccountID {
			return apperr.Invalid("the two halves must be on different accounts")
		}
		if kind == KindCardPayment && from.AccountKind != "credit" {
			return apperr.Invalid("a card payment arrives on a credit account")
		}
	}
	return nil
}

// checkCapacity refuses a refund that, with those already live, exceeds its purchase.
func checkCapacity(ctx context.Context, q *dbq.Queries, household uuid.UUID, from, to dbq.LockLinkTxnsRow) error {
	credited, err := q.RefundedAmount(ctx, dbq.RefundedAmountParams{HouseholdID: household, PurchaseID: to.ID, RefundID: from.ID})
	if err != nil {
		return err
	}
	if credited+from.AmountCents > -to.AmountCents {
		return apperr.Conflict("the purchase is already refunded in full")
	}
	return nil
}

// applyLink sets the halves' fields. force is for a link the user made by hand;
// confirming a suggestion keeps what the user set before.
func applyLink(ctx context.Context, q *dbq.Queries, household uuid.UUID, kind string, from, to uuid.UUID, force bool) error {
	if kind == KindRefund {
		_, err := q.ApplyRefund(ctx, dbq.ApplyRefundParams{HouseholdID: household, RefundID: from, PurchaseID: to, Force: force})
		return err
	}
	_, err := q.ApplyMoveKind(ctx, dbq.ApplyMoveKindParams{HouseholdID: household, Kind: kind, Ids: []uuid.UUID{from, to}, Force: force})
	return err
}
