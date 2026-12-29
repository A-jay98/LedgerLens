package orders

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// What confirming a match does to the charge.
const (
	// ApplySplit splits the charge into the order's items, each with its
	// category, the difference (shipping, tax, discount) shared in proportion.
	ApplySplit = "split"
	// ApplyCategory gives the whole charge one category and splits nothing.
	ApplyCategory = "category"
	// ApplyNone only records which order explains the charge.
	ApplyNone = "none"
)

// ItemCategory sets the category of one item of the order.
type ItemCategory struct {
	ItemID     uuid.UUID
	CategoryID *uuid.UUID
}

// Apply says what confirming does. The zero value splits.
type Apply struct {
	Mode           string
	CategoryID     *uuid.UUID
	ItemCategories []ItemCategory
}

// Decide confirms or rejects a match.
//
// Confirming writes what apply asks for, in the same transaction: splits with
// source "order" (replacing the earlier order's, refusing to replace parts the
// user made), or one category the user chose, or nothing. Rejecting a
// confirmed match takes its order splits back; a rejected pair is never
// proposed again. It answers with the charge.
func (s *Service) Decide(ctx context.Context, id uuid.UUID, status string, apply Apply) (uuid.UUID, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if status != StatusConfirmed && status != StatusRejected {
		return uuid.Nil, apperr.Invalid("status must be confirmed or rejected")
	}
	if err := apply.validate(); err != nil {
		return uuid.Nil, err
	}
	var txn uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		// Lock order is charge, then match, as in the ledger's paths that
		// release matches; the other way round can deadlock with them.
		t, err := q.MatchTxn(ctx, dbq.MatchTxnParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if _, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: t, HouseholdID: household}); errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound() // the charge went (an import was discarded) since the read
		} else if err != nil {
			return err
		}
		m, err := q.LockMatch(ctx, dbq.LockMatchParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		txn = m.TxnID
		return s.decideTx(ctx, tx, q, household, m, status, apply)
	})
	return txn, err
}

// Pick is the user choosing an order for a charge, when none was proposed (or
// not the right one): it confirms the pair at once.
func (s *Service) Pick(ctx context.Context, txn, order uuid.UUID, shipment string, apply Apply) (uuid.UUID, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if err := apply.validate(); err != nil {
		return uuid.Nil, err
	}
	shipment = strings.TrimSpace(shipment)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		return s.pickTx(ctx, tx, q, household, txn, order, shipment, apply)
	})
	return txn, err
}

// pickTx confirms an order for a charge inside a transaction that holds the household's lock.
func (s *Service) pickTx(ctx context.Context, tx pgx.Tx, q *dbq.Queries, household, txn, order uuid.UUID, shipment string, apply Apply) error {
	if err := s.checkPair(ctx, q, household, txn, order, shipment); err != nil {
		return err
	}
	id, err := q.UpsertUserMatch(ctx, dbq.UpsertUserMatchParams{
		ID: uuid.Must(uuid.NewV7()), HouseholdID: household, TxnID: txn, OrderID: order, Shipment: shipment,
	})
	if err != nil {
		return err
	}
	m, err := q.LockMatch(ctx, dbq.LockMatchParams{ID: id, HouseholdID: household})
	if err != nil {
		return err
	}
	return s.decideTx(ctx, tx, q, household, m, StatusConfirmed, apply)
}

func (a Apply) validate() error {
	switch a.Mode {
	case "", ApplySplit, ApplyNone:
	case ApplyCategory:
		if a.CategoryID == nil {
			return apperr.Invalid("categoryId is required to categorise without splitting")
		}
	default:
		return apperr.Invalid("apply must be split, category or none")
	}
	return nil
}

// checkPair verifies the charge is a debit of this household and the order is
// its household's, and that the shipment, if named, is one of the order's.
func (s *Service) checkPair(ctx context.Context, q *dbq.Queries, household, txn, order uuid.UUID, shipment string) error {
	c, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: txn, HouseholdID: household})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound()
	} else if err != nil {
		return err
	}
	o, err := q.LockOrder(ctx, dbq.LockOrderParams{ID: order, HouseholdID: household})
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound()
	} else if err != nil {
		return err
	}
	if err := explains(o.Refund, c.AmountCents, c.Kind); err != nil {
		return err
	}
	if shipment != "" {
		os, err := loadOrders(ctx, q, household, []uuid.UUID{order})
		if err != nil || len(os) == 0 {
			return err
		}
		if scopeTotal(os[0], shipment) == 0 {
			return apperr.Invalid("the order has no such shipment")
		}
	}
	return nil
}

// explains checks that an order can be behind a transaction: a purchase behind
// money out, a refund behind money in.
func explains(refund bool, amount int64, kind string) error {
	if kind == "transfer" || kind == "card_payment" || amount == 0 || !refund && amount > 0 {
		return apperr.Invalid("only a purchase can be explained by an order")
	}
	if refund && amount < 0 {
		return apperr.Invalid("a refund receipt cannot explain a purchase")
	}
	return nil
}

func (s *Service) decideTx(ctx context.Context, tx pgx.Tx, q *dbq.Queries, household uuid.UUID, m dbq.LockMatchRow, status string, apply Apply) error {
	target := audit.Target{Type: "order_match", ID: m.ID.String()}
	if status == StatusRejected {
		if m.Status == StatusRejected {
			return nil
		}
		if err := q.SetMatchStatus(ctx, dbq.SetMatchStatusParams{ID: m.ID, HouseholdID: household, Status: status}); err != nil {
			return err
		}
		if m.Status == StatusConfirmed {
			// The parts it wrote go; a category the user chose stays theirs.
			if err := undoOrderSplits(ctx, q, household, m.TxnID); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, "order.reject", target, map[string]any{"status": m.Status}, nil)
	}

	// Confirm.
	c, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: m.TxnID, HouseholdID: household})
	if err != nil {
		return err
	}
	o, err := q.LockOrder(ctx, dbq.LockOrderParams{ID: m.OrderID, HouseholdID: household})
	if err != nil {
		return err
	}
	if err := explains(o.Refund, c.AmountCents, c.Kind); err != nil {
		return err
	}
	n, err := q.ConfirmedMatchConflicts(ctx, dbq.ConfirmedMatchConflictsParams{
		HouseholdID: household, SkipID: m.ID, TxnID: m.TxnID, OrderID: m.OrderID, Shipment: m.Shipment,
	})
	if err != nil {
		return err
	}
	if n > 0 {
		return apperr.Conflict("that charge or that part of the order is already matched")
	}
	orders, err := loadOrders(ctx, q, household, []uuid.UUID{m.OrderID})
	if err != nil || len(orders) == 0 {
		return err
	}
	order := orders[0]

	// Categories the user chose for items are kept on the items.
	var cats []uuid.UUID
	for _, ic := range apply.ItemCategories {
		if ic.CategoryID != nil {
			cats = append(cats, *ic.CategoryID)
		}
	}
	if apply.CategoryID != nil {
		cats = append(cats, *apply.CategoryID)
	}
	if err := checkCategories(ctx, q, household, cats); err != nil {
		return err
	}
	for _, ic := range apply.ItemCategories {
		rows, err := q.SetOrderItemCategory(ctx, dbq.SetOrderItemCategoryParams{ID: ic.ItemID, OrderID: m.OrderID, HouseholdID: household, CategoryID: ic.CategoryID})
		if err != nil {
			return err
		}
		if rows != 1 {
			return apperr.Invalid("an item does not belong to the order")
		}
		for i := range order.Items {
			if order.Items[i].ID == ic.ItemID {
				order.Items[i].CategoryID = ic.CategoryID
			}
		}
	}

	mode := apply.Mode
	if mode == "" {
		mode = ApplySplit
	}
	// Parts the user made are theirs: confirming does not replace them.
	if mode != ApplyNone {
		counts, err := q.CountTxnSplitsBySource(ctx, m.TxnID)
		if err != nil {
			return err
		}
		for _, k := range counts {
			if k.Source == "user" {
				return apperr.Conflict("the charge has parts you set; remove them first, or confirm without applying")
			}
		}
	}
	if mode == ApplyNone {
		// The order explains the charge now; an estimate no longer stands.
		if err := q.DeleteEstimateSplits(ctx, dbq.DeleteEstimateSplitsParams{ID: m.TxnID, HouseholdID: household}); err != nil {
			return err
		}
	} else {
		if err := q.DeleteOrderSplits(ctx, dbq.DeleteOrderSplitsParams{ID: m.TxnID, HouseholdID: household}); err != nil {
			return err
		}
	}
	switch mode {
	case ApplySplit:
		allCategorised, err := writeSplits(ctx, q, m.TxnID, c.AmountCents, c.CategoryID, order, m.Shipment)
		if err != nil {
			return err
		}
		// Parts without a category still need the user's eye: they stay in Review.
		if allCategorised {
			if err := q.MarkTxnReviewedByOrder(ctx, dbq.MarkTxnReviewedByOrderParams{ID: m.TxnID, HouseholdID: household}); err != nil {
				return err
			}
		}
	case ApplyCategory:
		if err := q.SetTxnCategoryFromOrder(ctx, dbq.SetTxnCategoryFromOrderParams{ID: m.TxnID, HouseholdID: household, CategoryID: apply.CategoryID}); err != nil {
			return err
		}
	}
	if err := q.SetMatchStatus(ctx, dbq.SetMatchStatusParams{ID: m.ID, HouseholdID: household, Status: StatusConfirmed}); err != nil {
		return err
	}
	if err := q.DeleteCompetingSuggestions(ctx, dbq.DeleteCompetingSuggestionsParams{
		HouseholdID: household, SkipID: m.ID, TxnID: m.TxnID, OrderID: m.OrderID, Shipment: m.Shipment,
	}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, "order.confirm", target, map[string]any{"status": m.Status}, map[string]any{"apply": mode})
}

// writeSplits splits the charge over the items of the matched part of the order.
// An item without a category takes the charge's own, when it has one. It reports
// whether every part ended up with a category.
func writeSplits(ctx context.Context, q *dbq.Queries, txn uuid.UUID, amount int64, fallback *uuid.UUID, o Order, shipment string) (bool, error) {
	var items []Item
	for _, it := range o.Items {
		if it.TotalCents == 0 || (shipment != "" && it.Shipment != shipment) {
			continue
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return false, apperr.Invalid("the order has no priced items to split the charge by")
	}
	totals := make([]int64, len(items))
	for i, it := range items {
		totals[i] = it.TotalCents
	}
	parts, err := Spread(totals, abs(amount))
	if err != nil {
		return false, apperr.Invalid("the order's items cannot be spread over this charge")
	}
	if amount < 0 { // the parts take the transaction's sign
		for i := range parts {
			parts[i] = -parts[i]
		}
	}
	in := dbq.InsertOrderSplitsParams{TxnID: txn}
	all := true
	for i, it := range items {
		in.Ids = append(in.Ids, uuid.Must(uuid.NewV7()))
		in.Amounts = append(in.Amounts, parts[i])
		c := uuid.Nil
		switch {
		case it.CategoryID != nil:
			c = *it.CategoryID
		case fallback != nil:
			c = *fallback
		}
		if c == uuid.Nil {
			all = false
		}
		in.CategoryIds = append(in.CategoryIds, c)
		in.Labels = append(in.Labels, truncate(it.Name, 200))
	}
	return all, q.InsertOrderSplits(ctx, in)
}

// undoOrderSplits removes the parts an order wrote and, if that leaves an
// uncategorised charge, puts it back in Review.
func undoOrderSplits(ctx context.Context, q *dbq.Queries, household, txn uuid.UUID) error {
	counts, err := q.CountTxnSplitsBySource(ctx, txn)
	if err != nil {
		return err
	}
	wrote := slices.ContainsFunc(counts, func(k dbq.CountTxnSplitsBySourceRow) bool { return k.Source == "order" })
	if err := q.DeleteOrderSplits(ctx, dbq.DeleteOrderSplitsParams{ID: txn, HouseholdID: household}); err != nil {
		return err
	}
	if !wrote {
		return nil // confirmed without applying: nothing of the order's to undo
	}
	return q.RestoreReviewAfterUndo(ctx, dbq.RestoreReviewAfterUndoParams{ID: txn, HouseholdID: household})
}
