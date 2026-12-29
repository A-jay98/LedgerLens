package orders

import (
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

const (
	defaultPage = 50
	maxPage     = 200
)

// Charge states for ListCharges.
const (
	ChargesOpen    = "open"
	ChargesMatched = "matched"
	ChargesAll     = "all"
)

func dateOf(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func pageSize(n int) int {
	switch {
	case n <= 0:
		return defaultPage
	case n > maxPage:
		return maxPage
	}
	return n
}

// cursor is "yyyy-mm-dd|uuid", base64 encoded.
func encodeCursor(day time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(day.Format("2006-01-02") + "|" + id.String()))
}

func decodeCursor(s string) (time.Time, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, apperr.Invalid("bad cursor")
	}
	d, i, ok := strings.Cut(string(raw), "|")
	if !ok {
		return time.Time{}, uuid.Nil, apperr.Invalid("bad cursor")
	}
	day, err := time.Parse("2006-01-02", d)
	if err != nil {
		return time.Time{}, uuid.Nil, apperr.Invalid("bad cursor")
	}
	id, err := uuid.Parse(i)
	if err != nil {
		return time.Time{}, uuid.Nil, apperr.Invalid("bad cursor")
	}
	return day, id, nil
}

// shops are the merchant names whose charges count as online orders: the
// setting plus the shop of every imported order. A receipt's shop counts for
// matching only: one trip does not make every other charge there an order to split.
func (s *Service) shops(ctx context.Context, q *dbq.Queries, household uuid.UUID, receipts bool) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range parseShops(ShopNames.Get(s.settings)) {
		add(k)
	}
	rows, err := q.ListOrdersForMatch(ctx, household)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if receipts || r.Source != OrderSourceReceipt {
			add(orderShop(r.Merchant))
		}
	}
	return out, nil
}

// loadOrders returns the orders with items and live matches, in the order asked.
func loadOrders(ctx context.Context, q *dbq.Queries, household uuid.UUID, ids []uuid.UUID) ([]Order, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := q.ListOrdersByIDs(ctx, dbq.ListOrdersByIDsParams{HouseholdID: household, Ids: ids})
	if err != nil {
		return nil, err
	}
	return assemble(ctx, q, household, ids, rows)
}

func assemble(ctx context.Context, q *dbq.Queries, household uuid.UUID, ids []uuid.UUID, rows []dbq.ListOrdersByIDsRow) ([]Order, error) {
	byID := make(map[uuid.UUID]*Order, len(rows))
	for _, r := range rows {
		byID[r.ID] = &Order{
			ID: r.ID, Source: r.Source, Merchant: r.Merchant, OrderRef: r.OrderRef, OrderedOn: r.OrderedOn.Time,
			TotalCents: r.TotalCents, PaymentHint: r.PaymentHint, Items: []Item{}, Matches: []MatchRef{},
		}
	}
	items, err := q.ListOrderItems(ctx, dbq.ListOrderItemsParams{HouseholdID: household, OrderIds: ids})
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		o := byID[i.OrderID]
		if o == nil {
			continue
		}
		it := Item{
			ID: i.ID, Position: int(i.Position), Name: i.Name, Quantity: int(i.Quantity), TotalCents: i.TotalCents,
			Shipment: i.Shipment, CategoryID: i.CategoryID,
		}
		if i.ShippedOn.Valid {
			t := i.ShippedOn.Time
			it.ShippedOn = &t
		}
		o.Items = append(o.Items, it)
	}
	ms, err := q.ListMatchesForOrders(ctx, dbq.ListMatchesForOrdersParams{HouseholdID: household, OrderIds: ids})
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if o := byID[m.OrderID]; o != nil {
			o.Matches = append(o.Matches, MatchRef{ID: m.ID, TxnID: m.TxnID, Shipment: m.Shipment, Status: m.Status})
		}
	}
	out := make([]Order, 0, len(ids))
	for _, id := range ids {
		if o := byID[id]; o != nil {
			out = append(out, *o)
		}
	}
	return out, nil
}

// OrderPage is a page of orders, newest first.
type OrderPage struct {
	Orders []Order
	Next   string
}

// ListOrders lists the household's orders, newest first. q searches the
// shop, the reference and the item names.
func (s *Service) ListOrders(ctx context.Context, q, cursor string, limit int) (OrderPage, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return OrderPage{}, err
	}
	if len(q) > 100 {
		return OrderPage{}, apperr.Invalid("q is at most 100 characters")
	}
	n := pageSize(limit)
	p := dbq.ListOrdersPageParams{HouseholdID: household, Q: q, PageSize: int32(n + 1)} //nolint:gosec // at most 201
	if cursor != "" {
		day, id, err := decodeCursor(cursor)
		if err != nil {
			return OrderPage{}, err
		}
		p.HasCursor, p.CursorDay, p.CursorID = true, dateOf(day), id
	}
	dq := dbq.New(s.pool)
	rows, err := dq.ListOrdersPage(ctx, p)
	if err != nil {
		return OrderPage{}, err
	}
	var next string
	if len(rows) > n {
		rows = rows[:n]
		last := rows[n-1]
		next = encodeCursor(last.OrderedOn.Time, last.ID)
	}
	ids := make([]uuid.UUID, len(rows))
	conv := make([]dbq.ListOrdersByIDsRow, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
		conv[i] = dbq.ListOrdersByIDsRow(r)
	}
	orders, err := assemble(ctx, dq, household, ids, conv)
	if err != nil {
		return OrderPage{}, err
	}
	return OrderPage{Orders: orders, Next: next}, nil
}

// ChargePage is a page of charges, newest first.
type ChargePage struct {
	Charges []Charge
	Next    string
}

// ListCharges lists a shop's card charges with the orders proposed or
// confirmed for each. state is open (nothing confirmed yet, the default),
// matched or all.
func (s *Service) ListCharges(ctx context.Context, state, cursor string, limit int) (ChargePage, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return ChargePage{}, err
	}
	switch state {
	case "":
		state = ChargesOpen
	case ChargesOpen, ChargesMatched, ChargesAll:
	default:
		return ChargePage{}, apperr.Invalid("state must be open, matched or all")
	}
	dq := dbq.New(s.pool)
	shops, err := s.shops(ctx, dq, household, false)
	if err != nil {
		return ChargePage{}, err
	}
	n := pageSize(limit)
	p := dbq.ListOrderChargeIDsParams{HouseholdID: household, State: state, Shops: shops, PageSize: int32(n + 1)} //nolint:gosec // at most 201
	if cursor != "" {
		day, id, err := decodeCursor(cursor)
		if err != nil {
			return ChargePage{}, err
		}
		p.HasCursor, p.CursorDay, p.CursorID = true, dateOf(day), id
	}
	rows, err := dq.ListOrderChargeIDs(ctx, p)
	if err != nil {
		return ChargePage{}, err
	}
	var next string
	if len(rows) > n {
		rows = rows[:n]
		last := rows[n-1]
		next = encodeCursor(last.PostedOn.Time, last.ID)
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	charges, err := s.chargesFor(ctx, dq, household, ids)
	if err != nil {
		return ChargePage{}, err
	}
	return ChargePage{Charges: charges, Next: next}, nil
}

// ChargeFor returns one charge with its live matches.
func (s *Service) ChargeFor(ctx context.Context, txn uuid.UUID) (Charge, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return Charge{}, err
	}
	return s.chargeFor(ctx, dbq.New(s.pool), household, txn)
}

func (s *Service) chargeFor(ctx context.Context, q *dbq.Queries, household, txn uuid.UUID) (Charge, error) {
	if n, err := q.TxnInHousehold(ctx, dbq.TxnInHouseholdParams{ID: txn, HouseholdID: household}); err != nil {
		return Charge{}, err
	} else if n == 0 {
		return Charge{}, apperr.NotFound()
	}
	cs, err := s.chargesFor(ctx, q, household, []uuid.UUID{txn})
	if err != nil {
		return Charge{}, err
	}
	return cs[0], nil
}

func (s *Service) chargesFor(ctx context.Context, q *dbq.Queries, household uuid.UUID, txns []uuid.UUID) ([]Charge, error) {
	if len(txns) == 0 {
		return []Charge{}, nil
	}
	ms, err := q.ListMatchesForTxns(ctx, dbq.ListMatchesForTxnsParams{HouseholdID: household, TxnIds: txns})
	if err != nil {
		return nil, err
	}
	var orderIDs []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, m := range ms {
		if !seen[m.OrderID] {
			seen[m.OrderID] = true
			orderIDs = append(orderIDs, m.OrderID)
		}
	}
	orders, err := loadOrders(ctx, q, household, orderIDs)
	if err != nil {
		return nil, err
	}
	byOrder := make(map[uuid.UUID]Order, len(orders))
	for _, o := range orders {
		byOrder[o.ID] = o
	}
	out := make([]Charge, len(txns))
	idx := make(map[uuid.UUID]int, len(txns))
	for i, id := range txns {
		out[i] = Charge{TxnID: id, Matches: []Match{}}
		idx[id] = i
	}
	for _, m := range ms {
		o, ok := byOrder[m.OrderID]
		if !ok {
			continue
		}
		out[idx[m.TxnID]].Matches = append(out[idx[m.TxnID]].Matches, Match{
			ID: m.ID, OrderID: m.OrderID, Shipment: m.Shipment, Source: m.Source, Status: m.Status,
			ScopeCents: scopeTotal(o, m.Shipment), Order: inScope(o, m.Shipment),
		})
	}
	return out, nil
}

// scopeTotal is what the matched part of an order adds up to.
func scopeTotal(o Order, shipment string) int64 {
	if shipment == "" {
		return o.TotalCents
	}
	var t int64
	for _, i := range o.Items {
		if i.Shipment == shipment {
			t += i.TotalCents
		}
	}
	return t
}

// inScope is the order as a match sees it: a match of one shipment lists only
// that shipment's items, the ones the charge is split by.
func inScope(o Order, shipment string) Order {
	if shipment == "" {
		return o
	}
	items := make([]Item, 0, len(o.Items))
	for _, i := range o.Items {
		if i.Shipment == shipment {
			items = append(items, i)
		}
	}
	o.Items = items
	return o
}
