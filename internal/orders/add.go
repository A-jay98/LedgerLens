package orders

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// MaxImportBytes is the largest order file accepted.
const MaxImportBytes = 10 << 20

const (
	maxItems       = 500
	maxMoneyCents  = int64(100_000_000_00) // one hundred million dollars
	maxImportOrder = 50000
)

// ItemInput is one line of an order written by hand or by an email reader.
type ItemInput struct {
	Name       string
	Quantity   int
	TotalCents int64
	Shipment   string
	ShippedOn  *time.Time
	CategoryID *uuid.UUID
}

// OrderInput is an order written by hand or by an email reader.
type OrderInput struct {
	Merchant    string
	OrderRef    string
	OrderedOn   time.Time
	TotalCents  int64
	PaymentHint string
	Items       []ItemInput
}

func text(field, s string, limit int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", apperr.Invalid(field + " is required")
	}
	if utf8.RuneCountInString(s) > limit || strings.ContainsFunc(s, unicode.IsControl) {
		return "", apperr.Invalid(field + " must be at most " + strconv.Itoa(limit) + " characters, without control characters")
	}
	return s, nil
}

// Add records an order by hand (source manual) or from an email (source
// email), refreshing the order with the same shop and reference if there is
// one. It then proposes matches. Nothing is split.
func (s *Service) Add(ctx context.Context, source string, in OrderInput) (Order, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return Order{}, err
	}
	if source != OrderSourceManual && source != OrderSourceEmail {
		return Order{}, apperr.Invalid("unknown order source")
	}
	if in.Merchant, err = text("merchant", in.Merchant, 100, true); err != nil {
		return Order{}, err
	}
	if in.OrderRef, err = text("orderRef", in.OrderRef, 100, true); err != nil {
		return Order{}, err
	}
	if in.PaymentHint, err = text("paymentHint", in.PaymentHint, 80, false); err != nil {
		return Order{}, err
	}
	if in.OrderedOn.IsZero() {
		return Order{}, apperr.Invalid("orderedOn is required")
	}
	if in.TotalCents < 0 || in.TotalCents > maxMoneyCents {
		return Order{}, apperr.Invalid("totalCents is out of range")
	}
	if len(in.Items) > maxItems {
		return Order{}, apperr.Invalid("an order has at most 500 items")
	}
	items := make([]ItemInput, len(in.Items))
	var cats []uuid.UUID
	for i, it := range in.Items {
		if it.Name, err = text("item name", it.Name, 300, true); err != nil {
			return Order{}, err
		}
		if it.Shipment, err = text("shipment", it.Shipment, 100, false); err != nil {
			return Order{}, err
		}
		if it.Quantity == 0 {
			it.Quantity = 1
		}
		if it.Quantity < 0 || it.Quantity > 10000 {
			return Order{}, apperr.Invalid("quantity is out of range")
		}
		if it.TotalCents < 0 || it.TotalCents > maxMoneyCents {
			return Order{}, apperr.Invalid("an item's totalCents is out of range")
		}
		if it.CategoryID != nil {
			cats = append(cats, *it.CategoryID)
		}
		items[i] = it
	}
	var id uuid.UUID
	var inserted bool
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		if err := checkCategories(ctx, q, household, cats); err != nil {
			return err
		}
		if source == OrderSourceEmail {
			// An order read from an email may refresh another email-read order, but never
			// overwrite one a person typed in, or one they have already confirmed against a charge.
			var locked bool
			err := tx.QueryRow(ctx, `SELECT o.source <> 'email' OR EXISTS (SELECT 1 FROM order_match m WHERE m.order_id = o.id AND m.status = 'confirmed')
				FROM online_order o WHERE o.household_id = $1 AND o.merchant = $2 AND o.order_ref = $3`,
				household, in.Merchant, in.OrderRef).Scan(&locked)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if locked {
				return apperr.Conflict("this order was entered or confirmed by a person; change it in the web app")
			}
		}
		id, inserted, err = upsertOrder(ctx, q, household, source, in.Merchant, in.OrderRef, in.OrderedOn, in.TotalCents, in.PaymentHint, items)
		if err != nil {
			return err
		}
		if _, _, err := s.matchTx(ctx, tx, q, household); err != nil {
			return err
		}
		action := "order.update"
		if inserted {
			action = "order.add"
		}
		return audit.Record(ctx, tx, action, audit.Target{Type: "order", ID: id.String()}, nil, map[string]any{"source": source, "items": len(items)})
	})
	if err != nil {
		return Order{}, err
	}
	os, err := loadOrders(ctx, dbq.New(s.pool), household, []uuid.UUID{id})
	if err != nil || len(os) == 0 {
		return Order{}, err
	}
	return os[0], nil
}

func checkCategories(ctx context.Context, q *dbq.Queries, household uuid.UUID, ids []uuid.UUID) error {
	uniq := map[uuid.UUID]bool{}
	var list []uuid.UUID
	for _, id := range ids {
		if !uniq[id] {
			uniq[id] = true
			list = append(list, id)
		}
	}
	if len(list) == 0 {
		return nil
	}
	n, err := q.CountCategories(ctx, dbq.CountCategoriesParams{HouseholdID: household, Ids: list})
	if err != nil {
		return err
	}
	if int(n) != len(list) {
		return apperr.Invalid("a category does not exist or is not a spending category")
	}
	return nil
}

func upsertOrder(ctx context.Context, q *dbq.Queries, household uuid.UUID, source, merchant, ref string, day time.Time,
	total int64, hint string, items []ItemInput,
) (uuid.UUID, bool, error) {
	row, err := q.UpsertOrder(ctx, dbq.UpsertOrderParams{
		ID: uuid.Must(uuid.NewV7()), HouseholdID: household, Source: source, Merchant: merchant, OrderRef: ref,
		OrderedOn: dateOf(day), TotalCents: total, PaymentHint: hint,
	})
	if err != nil {
		return uuid.Nil, false, err
	}
	if len(items) > 0 {
		p := dbq.UpsertOrderItemsParams{OrderID: row.ID}
		for i, it := range items {
			p.Ids = append(p.Ids, uuid.Must(uuid.NewV7()))
			p.Positions = append(p.Positions, int32(i))
			p.Names = append(p.Names, it.Name)
			p.Quantities = append(p.Quantities, int32(it.Quantity)) //nolint:gosec // at most 10000
			p.Totals = append(p.Totals, it.TotalCents)
			p.Shipments = append(p.Shipments, it.Shipment)
			if it.ShippedOn != nil {
				p.ShippedOns = append(p.ShippedOns, dateOf(*it.ShippedOn))
			} else {
				p.ShippedOns = append(p.ShippedOns, dateOf(time.Time{}))
			}
			c := uuid.Nil
			if it.CategoryID != nil {
				c = *it.CategoryID
			}
			p.CategoryIds = append(p.CategoryIds, c)
		}
		if err := q.UpsertOrderItems(ctx, p); err != nil {
			return uuid.Nil, false, err
		}
	}
	if err := q.DeleteOrderItemsFrom(ctx, dbq.DeleteOrderItemsFromParams{OrderID: row.ID, FromPosition: int32(len(items))}); err != nil { //nolint:gosec // at most 500
		return uuid.Nil, false, err
	}
	return row.ID, row.Inserted, nil
}

// ImportResult says what a file did.
type ImportResult struct {
	Importer string
	Created  int
	Updated  int
	Items    int
	// SkippedRows are lines left out: cancelled, another currency, or without a readable date or amount.
	SkippedRows int
	// Suggested counts the matches proposed after the import.
	Suggested int
}

// Import reads a shop's file with the named importer and records its orders,
// refreshing those already known (by shop and reference). It then proposes
// matches. A file in an unknown layout is refused, naming the missing columns.
func (s *Service) Import(ctx context.Context, importer string, r io.Reader) (ImportResult, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	imp, ok := s.importers[importer]
	if !ok {
		return ImportResult{}, apperr.Invalid("unknown importer")
	}
	parsed, err := imp.Parse(r)
	if err != nil {
		var miss *MissingColumnsError
		if errors.As(err, &miss) {
			return ImportResult{}, apperr.Invalid(miss.Error())
		}
		return ImportResult{}, apperr.Invalid("the file could not be read as " + importer)
	}
	if len(parsed.Orders) > maxImportOrder {
		return ImportResult{}, apperr.Invalid("the file has too many orders")
	}
	res := ImportResult{Importer: importer, SkippedRows: parsed.SkippedRows}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		for _, o := range parsed.Orders {
			items := make([]ItemInput, len(o.Items))
			for i, it := range o.Items {
				items[i] = ItemInput{Name: it.Name, Quantity: it.Quantity, TotalCents: it.TotalCents, Shipment: it.Shipment, ShippedOn: it.ShippedOn}
			}
			_, inserted, err := upsertOrder(ctx, q, household, o.Source, o.Merchant, o.Ref, o.OrderedOn, o.Total(), o.PaymentHint, items)
			if err != nil {
				return err
			}
			if inserted {
				res.Created++
			} else {
				res.Updated++
			}
			res.Items += len(items)
		}
		added, _, err := s.matchTx(ctx, tx, q, household)
		if err != nil {
			return err
		}
		res.Suggested = added
		return audit.Record(ctx, tx, "order.import", audit.HouseholdTarget(household), nil, map[string]any{
			"importer": importer, "created": res.Created, "updated": res.Updated, "skipped": res.SkippedRows,
		})
	})
	return res, err
}

// Propose records a match for a person to decide: a charge and the order (or
// shipment) that may explain it. It is what the MCP server uses. A pair that
// already exists in any state is left as it is. It answers with the match's id.
func (s *Service) Propose(ctx context.Context, source string, txn, order uuid.UUID, shipment string) (uuid.UUID, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if source != SourceMCP && source != SourceUser {
		return uuid.Nil, apperr.Invalid("unknown match source")
	}
	var id uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		if err := s.checkPair(ctx, q, household, txn, order, shipment); err != nil {
			return err
		}
		// A pair that was there already keeps its state and answers with its id.
		id, err = q.ProposeMatch(ctx, dbq.ProposeMatchParams{
			ID: uuid.Must(uuid.NewV7()), HouseholdID: household, TxnID: txn, OrderID: order, Shipment: shipment, Source: source,
		})
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "order.propose", audit.Target{Type: "order_match", ID: id.String()}, nil, map[string]any{"source": source})
	})
	return id, err
}

// Delete removes an order, for one typed in wrongly. Parts it wrote on the
// charges it explained go too; a category the user chose stays theirs.
func (s *Service) Delete(ctx context.Context, id uuid.UUID) error {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		return deleteOrderTx(ctx, tx, dbq.New(tx), household, id)
	})
}

// deleteOrderTx removes an order and the parts it wrote, inside a transaction that holds the household's lock.
func deleteOrderTx(ctx context.Context, tx pgx.Tx, q *dbq.Queries, household, id uuid.UUID) error {
	if _, err := q.LockOrder(ctx, dbq.LockOrderParams{ID: id, HouseholdID: household}); errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound()
	} else if err != nil {
		return err
	}
	txns, err := q.ConfirmedMatchTxns(ctx, dbq.ConfirmedMatchTxnsParams{OrderID: id, HouseholdID: household})
	if err != nil {
		return err
	}
	// Charge locks first (in a fixed order), as everywhere that touches matches.
	slices.SortFunc(txns, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, t := range txns {
		if _, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: t, HouseholdID: household}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	for _, t := range txns {
		if err := undoOrderSplits(ctx, q, household, t); err != nil {
			return err
		}
	}
	if _, err := q.DeleteOrder(ctx, dbq.DeleteOrderParams{ID: id, HouseholdID: household}); err != nil {
		return err
	}
	return audit.Record(ctx, tx, "order.delete", audit.Target{Type: "order", ID: id.String()}, nil, map[string]any{"charges": len(txns)})
}
