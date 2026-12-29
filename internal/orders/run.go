package orders

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

const pageRows = 5000

// Run is the orders step of the after-import pipeline. It looks at the whole
// household: it proposes the orders that may explain each shop charge and
// drops proposals that no longer hold (the order was claimed by another
// charge, or its data changed). It is idempotent, never proposes a rejected
// pair again and never confirms, splits or categorises anything, with one
// exception: a receipt was accepted by a person or added up on its own, so it
// splits its charge as soon as exactly one charge fits (applyReceipts).
func (s *Service) Run(ctx context.Context, household uuid.UUID) error {
	var added, dropped int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		a, d, err := s.matchTx(ctx, tx, q, household)
		added, dropped = a, d
		return err
	})
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "orders: pass done", "household", household, "suggested_new", added, "dropped", dropped)
	return nil
}

func lock(ctx context.Context, tx pgx.Tx, household uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "orders:"+household.String())
	return err
}

// matchTx proposes and prunes inside a transaction that holds the household's lock.
func (s *Service) matchTx(ctx context.Context, tx pgx.Tx, q *dbq.Queries, household uuid.UUID) (added, dropped int, err error) {
	shops, err := s.shops(ctx, q, household, true)
	if err != nil {
		return 0, 0, err
	}
	orderRows, err := q.ListOrdersForMatch(ctx, household)
	if err != nil {
		return 0, 0, err
	}
	if len(orderRows) == 0 {
		// Nothing to explain a charge with; only clear what is left over.
		return 0, 0, s.pruneAll(ctx, q, household, &dropped)
	}
	shipRows, err := q.ListShipmentTotals(ctx, household)
	if err != nil {
		return 0, 0, err
	}
	ships := map[uuid.UUID][]ShipmentInfo{}
	for _, r := range shipRows {
		si := ShipmentInfo{Key: r.Shipment, Total: r.TotalCents}
		if r.ShippedOn.Valid {
			t := r.ShippedOn.Time
			si.ShippedOn = &t
		}
		ships[r.OrderID] = append(ships[r.OrderID], si)
	}
	orders := make([]OrderInfo, len(orderRows))
	for i, r := range orderRows {
		orders[i] = OrderInfo{
			ID: r.ID, Shop: orderShop(r.Merchant), OrderedOn: r.OrderedOn.Time, Total: r.TotalCents, Refund: r.Refund, Shipments: ships[r.ID],
		}
	}
	var charges []ChargeInfo
	after := uuid.Nil
	for {
		rows, err := q.ListShopCharges(ctx, dbq.ListShopChargesParams{HouseholdID: household, Shops: shops, After: after, PageSize: pageRows})
		if err != nil {
			return 0, 0, err
		}
		for _, r := range rows {
			charges = append(charges, ChargeInfo{ID: r.ID, Day: r.PostedOn.Time, Amount: r.AmountCents, Shop: r.Shop})
		}
		if len(rows) < pageRows {
			break
		}
		after = rows[len(rows)-1].ID
	}
	stored, err := q.ListHouseholdOrderMatches(ctx, household)
	if err != nil {
		return 0, 0, err
	}
	existing := make([]Existing, len(stored))
	for i, m := range stored {
		existing[i] = Existing{Txn: m.TxnID, Order: m.OrderID, Shipment: m.Shipment, Status: m.Status}
	}
	// Proposals are recomputed from scratch: what is no longer wanted goes,
	// what is wanted and missing is added. Confirmed and rejected rows stay.
	var live []Existing
	for _, e := range existing {
		if e.Status != StatusSuggested {
			live = append(live, e)
		}
	}
	want := Suggest(charges, orders, live)
	wanted := make(map[pairKey]bool, len(want))
	for _, p := range want {
		wanted[pairKey{p.Txn, p.Order, p.Shipment}] = true
	}
	var stale []uuid.UUID
	for _, m := range stored {
		if m.Status == StatusSuggested && m.Source == SourceAuto && !wanted[pairKey{m.TxnID, m.OrderID, m.Shipment}] {
			stale = append(stale, m.ID)
		}
	}
	if len(stale) > 0 {
		n, err := q.DeleteSuggestedMatches(ctx, dbq.DeleteSuggestedMatchesParams{HouseholdID: household, Ids: stale})
		if err != nil {
			return 0, 0, err
		}
		dropped = int(n)
	}
	for _, p := range want {
		n, err := q.InsertSuggestedMatch(ctx, dbq.InsertSuggestedMatchParams{
			ID: uuid.Must(uuid.NewV7()), HouseholdID: household, TxnID: p.Txn, OrderID: p.Order, Shipment: p.Shipment, Source: SourceAuto,
		})
		if err != nil {
			return 0, 0, err
		}
		added += int(n)
	}
	accepted := map[uuid.UUID]bool{}
	for _, r := range orderRows {
		if r.Source == OrderSourceReceipt {
			accepted[r.ID] = true
		}
	}
	return added, dropped, s.applyReceipts(ctx, tx, q, household, want, accepted)
}

// pruneAll drops every automatic proposal (there are no orders to back them).
func (s *Service) pruneAll(ctx context.Context, q *dbq.Queries, household uuid.UUID, dropped *int) error {
	stored, err := q.ListHouseholdOrderMatches(ctx, household)
	if err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, m := range stored {
		if m.Status == StatusSuggested && m.Source == SourceAuto {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	n, err := q.DeleteSuggestedMatches(ctx, dbq.DeleteSuggestedMatchesParams{HouseholdID: household, Ids: ids})
	*dropped = int(n)
	return err
}
