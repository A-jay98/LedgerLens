package httpapi

// Handlers for the online orders area. The logic lives in internal/orders.

import (
	"context"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/orders"
)

func orderOut(o orders.Order) Order {
	out := Order{
		Id: o.ID, Source: OrderSource(o.Source), Merchant: o.Merchant, OrderRef: o.OrderRef, OrderedOn: dateOut(o.OrderedOn),
		TotalCents: o.TotalCents, PaymentHint: o.PaymentHint,
		Items: make([]OrderItem, len(o.Items)), Matches: make([]OrderMatchRef, len(o.Matches)),
	}
	for i, it := range o.Items {
		out.Items[i] = OrderItem{
			Id: it.ID, Position: it.Position, Name: it.Name, Quantity: it.Quantity, TotalCents: it.TotalCents,
			Shipment: it.Shipment, CategoryId: it.CategoryID, ShippedOn: dateOnly(it.ShippedOn),
		}
	}
	for i, m := range o.Matches {
		out.Matches[i] = OrderMatchRef{Id: m.ID, TxnId: m.TxnID, Shipment: m.Shipment, Status: OrderMatchRefStatus(m.Status)}
	}
	return out
}

func (s *Server) orderChargeOut(ctx context.Context, c orders.Charge) (OrderCharge, error) {
	t, err := s.ledger.GetTxn(ctx, c.TxnID)
	if err != nil {
		return OrderCharge{}, err
	}
	out := OrderCharge{Txn: txnOut(t), Matches: make([]OrderMatch, len(c.Matches))}
	for i, m := range c.Matches {
		out.Matches[i] = OrderMatch{
			Id: m.ID, OrderId: m.OrderID, Shipment: m.Shipment, Source: OrderMatchSource(m.Source),
			Status: OrderMatchStatus(m.Status), ScopeCents: m.ScopeCents, Order: orderOut(m.Order),
		}
	}
	return out, nil
}

func applyIn(a *OrderApply) orders.Apply {
	if a == nil {
		return orders.Apply{}
	}
	out := orders.Apply{CategoryID: a.CategoryId}
	if a.Mode != nil {
		out.Mode = string(*a.Mode)
	}
	if a.ItemCategories != nil {
		for _, ic := range *a.ItemCategories {
			out.ItemCategories = append(out.ItemCategories, orders.ItemCategory{ItemID: ic.ItemId, CategoryID: ic.CategoryId})
		}
	}
	return out
}

// ListOrderCharges lists a shop's charges with their proposed or confirmed orders.
func (s *Server) ListOrderCharges(ctx context.Context, r ListOrderChargesRequestObject) (ListOrderChargesResponseObject, error) {
	var state, cursor string
	var limit int
	if r.Params.State != nil {
		state = string(*r.Params.State)
	}
	if r.Params.Cursor != nil {
		cursor = *r.Params.Cursor
	}
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	var page orders.ChargePage
	var err error
	if r.Params.Txn != nil {
		var c orders.Charge
		if c, err = s.orders.ChargeFor(ctx, *r.Params.Txn); err == nil {
			page.Charges = []orders.Charge{c}
		}
	} else {
		page, err = s.orders.ListCharges(ctx, state, cursor, limit)
	}
	if err != nil {
		return nil, err
	}
	out := OrderChargePage{Charges: make([]OrderCharge, len(page.Charges))}
	for i, c := range page.Charges {
		if out.Charges[i], err = s.orderChargeOut(ctx, c); err != nil {
			return nil, err
		}
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return ListOrderCharges200JSONResponse(out), nil
}

// ListOrders lists orders, newest first.
func (s *Server) ListOrders(ctx context.Context, r ListOrdersRequestObject) (ListOrdersResponseObject, error) {
	var q, cursor string
	var limit int
	if r.Params.Q != nil {
		q = *r.Params.Q
	}
	if r.Params.Cursor != nil {
		cursor = *r.Params.Cursor
	}
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	page, err := s.orders.ListOrders(ctx, q, cursor, limit)
	if err != nil {
		return nil, err
	}
	out := OrderPage{Orders: make([]Order, len(page.Orders))}
	for i, o := range page.Orders {
		out.Orders[i] = orderOut(o)
	}
	if page.Next != "" {
		out.NextCursor = &page.Next
	}
	return ListOrders200JSONResponse(out), nil
}

// CreateOrder adds an order by hand.
func (s *Server) CreateOrder(ctx context.Context, r CreateOrderRequestObject) (CreateOrderResponseObject, error) {
	if r.Body == nil {
		return nil, apperr.Invalid("a body is required")
	}
	b := r.Body
	in := orders.OrderInput{
		Merchant: b.Merchant, OrderRef: b.OrderRef, OrderedOn: b.OrderedOn.Time, TotalCents: b.TotalCents,
	}
	if b.PaymentHint != nil {
		in.PaymentHint = *b.PaymentHint
	}
	if b.Items != nil {
		for _, it := range *b.Items {
			ii := orders.ItemInput{Name: it.Name, TotalCents: it.TotalCents, CategoryID: it.CategoryId}
			if it.Quantity != nil {
				ii.Quantity = *it.Quantity
			}
			if it.Shipment != nil {
				ii.Shipment = *it.Shipment
			}
			if it.ShippedOn != nil {
				t := it.ShippedOn.Time
				ii.ShippedOn = &t
			}
			in.Items = append(in.Items, ii)
		}
	}
	o, err := s.orders.Add(ctx, orders.OrderSourceManual, in)
	if err != nil {
		return nil, err
	}
	return CreateOrder201JSONResponse(orderOut(o)), nil
}

// ImportOrders reads a shop's order file.
func (s *Server) ImportOrders(ctx context.Context, r ImportOrdersRequestObject) (ImportOrdersResponseObject, error) {
	res, err := s.orders.Import(ctx, string(r.Params.Importer), r.Body)
	if err != nil {
		return nil, err
	}
	return ImportOrders200JSONResponse(OrderImportResult{
		Importer: res.Importer, Created: res.Created, Updated: res.Updated, Items: res.Items,
		SkippedRows: res.SkippedRows, Suggested: res.Suggested,
	}), nil
}

// PickOrderMatch confirms an order the user chose for a charge.
func (s *Server) PickOrderMatch(ctx context.Context, r PickOrderMatchRequestObject) (PickOrderMatchResponseObject, error) {
	if r.Body == nil {
		return nil, apperr.Invalid("a body is required")
	}
	var shipment string
	if r.Body.Shipment != nil {
		shipment = *r.Body.Shipment
	}
	txn, err := s.orders.Pick(ctx, r.Body.TxnId, r.Body.OrderId, shipment, applyIn(r.Body.Apply))
	if err != nil {
		return nil, err
	}
	out, err := s.chargeResponse(ctx, txn)
	if err != nil {
		return nil, err
	}
	return PickOrderMatch200JSONResponse(out), nil
}

// DecideOrderMatch confirms or rejects a proposed match.
func (s *Server) DecideOrderMatch(ctx context.Context, r DecideOrderMatchRequestObject) (DecideOrderMatchResponseObject, error) {
	if r.Body == nil {
		return nil, apperr.Invalid("a body is required")
	}
	txn, err := s.orders.Decide(ctx, r.Id, string(r.Body.Status), applyIn(r.Body.Apply))
	if err != nil {
		return nil, err
	}
	out, err := s.chargeResponse(ctx, txn)
	if err != nil {
		return nil, err
	}
	return DecideOrderMatch200JSONResponse(out), nil
}

func (s *Server) chargeResponse(ctx context.Context, txn uuid.UUID) (OrderCharge, error) {
	c, err := s.orders.ChargeFor(ctx, txn)
	if err != nil {
		return OrderCharge{}, err
	}
	return s.orderChargeOut(ctx, c)
}

// DeleteOrder removes an order and the parts it wrote.
func (s *Server) DeleteOrder(ctx context.Context, r DeleteOrderRequestObject) (DeleteOrderResponseObject, error) {
	if err := s.orders.Delete(ctx, r.Id); err != nil {
		return nil, err
	}
	return DeleteOrder204Response{}, nil
}
