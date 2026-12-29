package orders

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/receipt"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// A receipt's life: upload -> reading -> check (a person has to look) or done
// (accepted), or failed. Accepting writes an order with one line per category;
// from there the charge is found and split by the same code as for any order,
// now or when the statement with the charge arrives. See docs/receipts.md.
const (
	ReceiptReading = "reading"
	ReceiptCheck   = "check"
	ReceiptDone    = "done"
	ReceiptFailed  = "failed"

	problemUnreadable  = "unreadable"
	problemUnavailable = "unavailable"
)

// MaxReceiptBytes is the largest receipt file accepted.
const MaxReceiptBytes = 20 << 20

const (
	maxReceiptItems = 300
	// A date further back than this, or in the future, is a misreading.
	maxReceiptAge = 400 * 24 * time.Hour
)

// AutoAccept lets a receipt that needs nothing from a person skip the check.
var AutoAccept = settings.Define(settings.Def[bool]{
	Key: "receipts.auto_accept", Default: true,
	Description: "Accept a receipt without asking when its items add up to the total and each has a category " +
		"(learned from earlier receipts, or guessed from the item). It can be changed or removed afterwards.",
})

// ReceiptReader turns a file into items; receipt.Reader outside tests.
type ReceiptReader interface {
	Read(ctx context.Context, data []byte) (receipt.Result, error)
}

// Receipt is a store receipt with its items.
type Receipt struct {
	ID          uuid.UUID
	Status      string
	Problem     string
	Merchant    string
	PurchasedOn *time.Time
	TaxCents    int64
	TotalCents  int64
	Refund      bool
	HasPage     bool
	CreatedAt   time.Time
	Items       []ReceiptItem
	// TxnID is the charge it splits, once there is one.
	TxnID *uuid.UUID
	// Candidates are charges it may belong to, when none was certain.
	Candidates []uuid.UUID
}

// ReceiptItem is one line of a receipt. PriceCents is before DiscountCents and tax.
type ReceiptItem struct {
	ID             uuid.UUID
	Code           string
	Name           string
	Quantity       int
	PriceCents     int64
	DiscountCents  int64
	TaxCode        string
	TaxCents       int64
	Unsure         bool
	Top, Bottom    float32
	CategoryID     *uuid.UUID
	CategorySource string
}

// NetCents is what the item cost before tax.
func (i ReceiptItem) NetCents() int64 { return i.PriceCents - i.DiscountCents }

// UploadReceipt stores a receipt and queues its reading. txn is the charge it
// was added to, if it was. The same file again answers with the receipt it
// already is, read anew if that had failed.
func (s *Service) UploadReceipt(ctx context.Context, txn *uuid.UUID, body io.Reader) (Receipt, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return Receipt{}, err
	}
	data, err := io.ReadAll(io.LimitReader(body, MaxReceiptBytes+1))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) || len(data) > MaxReceiptBytes {
		return Receipt{}, apperr.New(http.StatusRequestEntityTooLarge, "payload_too_large", "A receipt can be at most 20 MB.")
	}
	if err != nil {
		return Receipt{}, fmt.Errorf("read upload: %w", err)
	}
	if receipt.Sniff(data) == "" {
		return Receipt{}, apperr.Invalid("Add a photo (JPEG, PNG or HEIC) or a PDF of the receipt.")
	}
	ref, _, err := s.blobs.Put(ctx, bytes.NewReader(data))
	if err != nil {
		return Receipt{}, fmt.Errorf("store receipt: %w", err)
	}
	var id uuid.UUID
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if txn != nil {
			if n, err := q.TxnInHousehold(ctx, dbq.TxnInHouseholdParams{ID: *txn, HouseholdID: household}); err != nil {
				return err
			} else if n == 0 {
				return apperr.NotFound()
			}
		}
		user := identity.PrincipalFrom(ctx).UserID
		id, err = q.InsertReceipt(ctx, dbq.InsertReceiptParams{
			ID: uuid.Must(uuid.NewV7()), HouseholdID: household, Sha256: string(ref), UploadedBy: &user, TxnID: txn,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			old, err := q.LockReceiptByFile(ctx, dbq.LockReceiptByFileParams{HouseholdID: household, Sha256: string(ref)})
			if err != nil {
				return err
			}
			id = old.ID
			if txn != nil && !old.Matched {
				if err := q.SetReceiptTxn(ctx, dbq.SetReceiptTxnParams{ID: id, HouseholdID: household, TxnID: txn}); err != nil {
					return err
				}
			}
			if old.Status != ReceiptFailed && !old.Stuck {
				return nil
			}
			if err := q.RequeueReceipt(ctx, dbq.RequeueReceiptParams{ID: id, HouseholdID: household}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		if err := s.enqueueReceipt(ctx, tx, household, id); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "receipt.upload", receiptTarget(id), nil, map[string]any{"size_bytes": len(data)})
	})
	if err != nil {
		return Receipt{}, err
	}
	return s.receiptView(ctx, household, id)
}

func receiptTarget(id uuid.UUID) audit.Target { return audit.Target{Type: "receipt", ID: id.String()} }

// ReadReceipt is the receipt.read job: it reads the file, categorises the items
// and accepts the receipt when nothing about it needs a person. Trouble with
// the file is recorded on the receipt; an error returned is worth a retry.
func (s *Service) ReadReceipt(ctx context.Context, household, id uuid.UUID) error {
	row, err := dbq.New(s.pool).GetReceipt(ctx, dbq.GetReceiptParams{ID: id, HouseholdID: household})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && row.Status != ReceiptReading {
		return nil // removed, or read by an earlier attempt
	} else if err != nil {
		return err
	}
	data, err := s.readBlob(ctx, blob.Ref(row.Sha256))
	if errors.Is(err, blob.ErrNotFound) || errors.Is(err, blob.ErrCorrupt) {
		return s.failReceipt(ctx, household, id, problemUnreadable)
	} else if err != nil {
		return err
	}
	res, err := s.reader.Read(ctx, data)
	switch {
	case errors.Is(err, receipt.ErrUnavailable):
		slog.ErrorContext(ctx, "receipts: a program is missing", "err", err)
		return s.failReceipt(ctx, household, id, problemUnavailable)
	case errors.Is(err, receipt.ErrUnreadable), err == nil && len(res.Items) == 0 && !res.HasTotal:
		return s.failReceipt(ctx, household, id, problemUnreadable)
	case err != nil:
		return err
	}
	var page *string
	if res.View != nil {
		ref, _, err := s.blobs.Put(ctx, bytes.NewReader(res.View))
		if err != nil {
			return fmt.Errorf("store receipt page: %w", err)
		}
		p := string(ref)
		page = &p
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		row, err := q.LockReceipt(ctx, dbq.LockReceiptParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && row.Status != ReceiptReading {
			return nil
		} else if err != nil {
			return err
		}
		row.PageRef, row.Status = page, ReceiptCheck
		row.Merchant = truncate(res.Merchant, 100)
		row.TaxCents, row.TotalCents, row.Refund = res.Tax, res.Total, res.Refund
		if !res.HasTotal {
			row.TotalCents = max(0, res.Sum()+res.Tax)
		}
		if now := s.now(); !res.Date.IsZero() && !res.Date.After(now.Add(24*time.Hour)) && now.Sub(res.Date) < maxReceiptAge {
			row.PurchasedOn = dateOf(res.Date)
		}
		if row.TaxByCode, err = json.Marshal(res.TaxByCode); err != nil {
			return err
		}
		items := make([]ReceiptItem, 0, len(res.Items))
		unsure := false
		for _, it := range res.Items[:min(len(res.Items), maxReceiptItems)] {
			items = append(items, ReceiptItem{
				ID: uuid.Must(uuid.NewV7()), Code: it.Code, Name: truncate(it.Name, 200), Quantity: min(max(1, it.Quantity), 10000),
				PriceCents: it.Price, DiscountCents: it.Discount, TaxCode: it.TaxCode, Unsure: it.Unsure,
				Top: float32(it.Top), Bottom: float32(it.Bottom),
			})
			unsure = unsure || it.Unsure
		}
		if err := s.categoriseReceipt(ctx, q, household, row.Merchant, items); err != nil {
			return err
		}
		shareTax(items, row.TaxCents, res.TaxByCode)

		sure := res.Balanced() && !unsure && len(items) == len(res.Items) && row.PurchasedOn.Valid && row.Merchant != "" && AutoAccept.Get(s.settings)
		for _, it := range items {
			sure = sure && it.CategoryID != nil
		}
		if sure && row.TxnID != nil {
			// Added to a charge of another amount: perhaps the wrong receipt.
			c, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: *row.TxnID, HouseholdID: household})
			if err != nil {
				return err
			}
			sure = abs(c.AmountCents) == row.TotalCents && explains(row.Refund, c.AmountCents, c.Kind) == nil
		}
		if !sure {
			return saveReceipt(ctx, q, row, items)
		}
		// In a savepoint, so that a refusal leaves no half-written order.
		err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
			return s.acceptTx(ctx, sp, dbq.New(sp), household, row, items, row.TxnID)
		})
		if _, refused := apperr.As(err); refused {
			// E.g. the charge has parts a person made: theirs to sort out.
			return saveReceipt(ctx, q, row, items)
		} else if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "receipt.auto_accept", receiptTarget(id), nil, map[string]any{"items": len(items)})
	})
}

func (s *Service) readBlob(ctx context.Context, ref blob.Ref) ([]byte, error) {
	r, err := s.blobs.Open(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	return io.ReadAll(io.LimitReader(r, MaxReceiptBytes+1))
}

func (s *Service) failReceipt(ctx context.Context, household, id uuid.UUID, problem string) error {
	return dbq.New(s.pool).FailReceipt(ctx, dbq.FailReceiptParams{ID: id, HouseholdID: household, Problem: problem})
}

// categoriseReceipt fills in what the items are, as far as it is known.
func (s *Service) categoriseReceipt(ctx context.Context, q *dbq.Queries, household uuid.UUID, merchant string, items []ReceiptItem) error {
	shop := orderShop(merchant)
	var keys []string
	for _, it := range items {
		keys = append(keys, itemKeys(it.Code, it.Name)...)
	}
	rows, err := q.ListItemCategories(ctx, dbq.ListItemCategoriesParams{HouseholdID: household, Shop: shop, Keys: keys})
	if err != nil {
		return err
	}
	learned := map[string]uuid.UUID{}
	for _, r := range rows {
		// Item numbers mean something only at their own shop; names carry over.
		if _, ok := learned[r.ItemKey]; !ok && (r.Shop == shop || r.ItemKey[0] != '#') {
			learned[r.ItemKey] = r.CategoryID
		}
	}
	cats, err := q.ListCategoryKeys(ctx, household)
	if err != nil {
		return err
	}
	builtin := map[string]uuid.UUID{}
	for _, c := range cats {
		builtin[c.Key] = c.ID
	}
	categorise(shop, items, learned, builtin)
	return nil
}

func saveReceipt(ctx context.Context, q *dbq.Queries, row dbq.Receipt, items []ReceiptItem) error {
	if err := q.SaveReceipt(ctx, dbq.SaveReceiptParams{
		ID: row.ID, HouseholdID: row.HouseholdID, Status: row.Status, Problem: "", PageRef: row.PageRef, Merchant: row.Merchant,
		PurchasedOn: row.PurchasedOn, TaxCents: row.TaxCents, TotalCents: row.TotalCents, TaxByCode: row.TaxByCode,
		Refund: row.Refund, TxnID: row.TxnID, OrderID: row.OrderID,
	}); err != nil {
		return err
	}
	if err := q.DeleteReceiptItems(ctx, row.ID); err != nil {
		return err
	}
	ps := make([]dbq.InsertReceiptItemParams, len(items))
	for i, it := range items {
		ps[i] = dbq.InsertReceiptItemParams{
			ID: it.ID, ReceiptID: row.ID, Position: int32(i), Code: it.Code, Name: it.Name, Quantity: int32(it.Quantity), //nolint:gosec // both bounded
			PriceCents: it.PriceCents, DiscountCents: it.DiscountCents, TaxCode: it.TaxCode, TaxCents: it.TaxCents,
			Unsure: it.Unsure, Top: it.Top, Bottom: it.Bottom, CategoryID: it.CategoryID, CategorySource: it.CategorySource,
		}
	}
	var failed error
	q.InsertReceiptItem(ctx, ps).Exec(func(_ int, err error) {
		if err != nil && failed == nil {
			failed = err
		}
	})
	return failed
}

// acceptTx writes the receipt as an order and splits its charge: the one it
// already splits, else txn, else the only charge that fits. With none, the
// orders step splits the charge when it arrives.
func (s *Service) acceptTx(ctx context.Context, tx pgx.Tx, q *dbq.Queries, household uuid.UUID, row dbq.Receipt, items []ReceiptItem, txn *uuid.UUID) error {
	day := row.PurchasedOn.Time
	ref := "receipt-" + row.ID.String()
	var match *dbq.LockMatchRow
	if row.OrderID != nil {
		m, err := q.ReceiptOrderMatch(ctx, dbq.ReceiptOrderMatchParams{OrderID: *row.OrderID, HouseholdID: household})
		if err == nil {
			// Charge, then match: the lock order of every path that touches matches.
			if _, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: m.TxnID, HouseholdID: household}); err != nil {
				return err
			}
			l, err := q.LockMatch(ctx, dbq.LockMatchParams{ID: m.ID, HouseholdID: household})
			if err != nil {
				return err
			}
			match = &l
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if match != nil && txn != nil && match.TxnID != *txn {
			if err := s.decideTx(ctx, tx, q, household, *match, StatusRejected, Apply{}); err != nil {
				return err
			}
			match = nil
		}
		if _, err := q.UpdateReceiptOrder(ctx, dbq.UpdateReceiptOrderParams{
			ID: *row.OrderID, HouseholdID: household, Merchant: row.Merchant, OrderedOn: dateOf(day), TotalCents: row.TotalCents, Refund: row.Refund,
		}); err != nil {
			return err
		}
	}
	id, _, err := upsertOrder(ctx, q, household, OrderSourceReceipt, row.Merchant, ref, day, row.TotalCents, "", byCategory(items))
	if err != nil {
		return err
	}
	if err := q.SetOrderRefund(ctx, dbq.SetOrderRefundParams{ID: id, HouseholdID: household, Refund: row.Refund}); err != nil {
		return err
	}
	switch {
	case match != nil:
		err = s.decideTx(ctx, tx, q, household, *match, StatusConfirmed, Apply{})
	case txn != nil:
		err = s.pickTx(ctx, tx, q, household, *txn, id, "", Apply{})
		row.TxnID = txn
	default:
		_, _, err = s.matchTx(ctx, tx, q, household)
	}
	if err != nil {
		return err
	}
	row.Status, row.OrderID = ReceiptDone, &id
	return saveReceipt(ctx, q, row, items)
}

// applyReceipts splits the charge of each accepted receipt that fits exactly
// one, when that charge fits no other order either. The rest wait for a person.
func (s *Service) applyReceipts(ctx context.Context, tx pgx.Tx, q *dbq.Queries, household uuid.UUID, pairs []Pair, accepted map[uuid.UUID]bool) error {
	perOrder, perTxn := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, p := range pairs {
		perOrder[p.Order]++
		perTxn[p.Txn]++
	}
	for _, p := range pairs {
		if !accepted[p.Order] || perOrder[p.Order] != 1 || perTxn[p.Txn] != 1 {
			continue
		}
		counts, err := q.CountTxnSplitsBySource(ctx, p.Txn)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(counts, func(c dbq.CountTxnSplitsBySourceRow) bool { return c.Source == "user" }) {
			continue // parts a person made: leave the proposal for them
		}
		err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
			return s.pickTx(ctx, sp, dbq.New(sp), household, p.Txn, p.Order, p.Shipment, Apply{})
		})
		if err != nil {
			if _, refused := apperr.As(err); !refused {
				return err
			}
		}
	}
	return nil
}

// ReceiptItemInput is an item as a person leaves it.
type ReceiptItemInput struct {
	ID         *uuid.UUID // an item that was read; nil for one they added
	Name       string
	NetCents   int64 // before tax, discounts off
	CategoryID uuid.UUID
}

// ReceiptInput is a receipt as a person leaves it.
type ReceiptInput struct {
	Merchant    string
	PurchasedOn time.Time
	TaxCents    int64
	TotalCents  int64
	TxnID       *uuid.UUID // the charge, when they picked one
	Items       []ReceiptItemInput
}

// SaveReceipt accepts a receipt as the person left it, remembers what they said
// each item is, and splits the charge (again, if it was split already).
func (s *Service) SaveReceipt(ctx context.Context, id uuid.UUID, in ReceiptInput) (Receipt, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return Receipt{}, err
	}
	if in.Merchant, err = text("merchant", in.Merchant, 100, true); err != nil {
		return Receipt{}, err
	}
	if in.PurchasedOn.IsZero() || in.PurchasedOn.After(s.now().Add(48*time.Hour)) {
		return Receipt{}, apperr.Invalid("the date is missing or in the future")
	}
	if in.TotalCents <= 0 || in.TotalCents > maxMoneyCents || in.TaxCents < 0 || in.TaxCents > in.TotalCents {
		return Receipt{}, apperr.Invalid("the total or tax is out of range")
	}
	if len(in.Items) == 0 || len(in.Items) > maxReceiptItems {
		return Receipt{}, apperr.Invalid("a receipt has 1 to 300 items")
	}
	sum := in.TaxCents
	cats := make([]uuid.UUID, len(in.Items))
	for i := range in.Items {
		it := &in.Items[i]
		if it.Name, err = text("item name", it.Name, 200, true); err != nil {
			return Receipt{}, err
		}
		if abs(it.NetCents) > maxMoneyCents {
			return Receipt{}, apperr.Invalid("an item's price is out of range")
		}
		sum += it.NetCents
		cats[i] = it.CategoryID
	}
	if sum != in.TotalCents {
		return Receipt{}, apperr.Invalid("the items and tax do not add up to the total")
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		row, err := q.LockReceipt(ctx, dbq.LockReceiptParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if row.Status == ReceiptReading {
			return apperr.Conflict("the receipt is still being read")
		}
		if err := checkCategories(ctx, q, household, cats); err != nil {
			return err
		}
		old, err := q.ListReceiptItems(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		byID := map[uuid.UUID]ReceiptItem{}
		for _, o := range old {
			byID[o.ID] = itemOf(o)
		}
		items := make([]ReceiptItem, len(in.Items))
		learn := dbq.LearnItemCategoriesParams{HouseholdID: household, Shop: orderShop(in.Merchant)}
		learnt := map[string]bool{}
		for i, w := range in.Items {
			it := ReceiptItem{ID: uuid.Must(uuid.NewV7()), Quantity: 1}
			if w.ID != nil {
				var ok bool
				if it, ok = byID[*w.ID]; !ok {
					return apperr.Invalid("an item does not belong to the receipt")
				}
				delete(byID, *w.ID)
			}
			if it.NetCents() != w.NetCents {
				it.PriceCents, it.DiscountCents = w.NetCents, 0
			}
			c := w.CategoryID
			it.Name, it.Unsure, it.CategoryID, it.CategorySource = w.Name, false, &c, CategoryUser
			items[i] = it
			if w.ID == nil {
				continue // a made-up line ("not on the list") says nothing about an item
			}
			for _, k := range itemKeys(it.Code, it.Name) {
				if !learnt[k] {
					learnt[k] = true
					learn.Keys, learn.CategoryIds = append(learn.Keys, k), append(learn.CategoryIds, c)
				}
			}
		}
		if err := q.LearnItemCategories(ctx, learn); err != nil {
			return err
		}
		codes := map[string]int64{}
		if err := json.Unmarshal(row.TaxByCode, &codes); err != nil {
			return err
		}
		row.Merchant, row.PurchasedOn = in.Merchant, dateOf(in.PurchasedOn)
		row.TaxCents, row.TotalCents = in.TaxCents, in.TotalCents
		shareTax(items, row.TaxCents, codes)
		txn := in.TxnID
		if txn == nil && (row.OrderID == nil || row.Status == ReceiptCheck) {
			txn = row.TxnID // the charge it was added to
		}
		if txn != nil {
			// The charge they chose knows better than the print which way the money went.
			c, err := q.LockChargeTxn(ctx, dbq.LockChargeTxnParams{ID: *txn, HouseholdID: household})
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound()
			} else if err != nil {
				return err
			}
			row.Refund = c.AmountCents > 0
		}
		if err := s.acceptTx(ctx, tx, q, household, row, items, txn); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "receipt.save", receiptTarget(id), nil, map[string]any{"items": len(items)})
	})
	if err != nil {
		return Receipt{}, err
	}
	return s.receiptView(ctx, household, id)
}

// DeleteReceipt removes a receipt, its files and the parts it wrote. What it
// taught about its items stays.
func (s *Service) DeleteReceipt(ctx context.Context, id uuid.UUID) error {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return err
	}
	var refs []string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, household); err != nil {
			return err
		}
		q := dbq.New(tx)
		row, err := q.LockReceipt(ctx, dbq.LockReceiptParams{ID: id, HouseholdID: household})
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound()
		} else if err != nil {
			return err
		}
		if row.OrderID != nil {
			if err := deleteOrderTx(ctx, tx, q, household, *row.OrderID); err != nil {
				return err
			}
		}
		refs = append(refs, row.Sha256)
		if row.PageRef != nil {
			refs = append(refs, *row.PageRef)
		}
		if err := q.DeleteReceipt(ctx, dbq.DeleteReceiptParams{ID: id, HouseholdID: household}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, "receipt.delete", receiptTarget(id), nil, nil)
	})
	if err != nil {
		return err
	}
	for _, r := range refs {
		// The row is gone either way; a file left behind is only untidy.
		used, err := dbq.New(s.pool).BlobInUse(ctx, r)
		if err == nil && used != nil && !*used {
			err = s.blobs.Delete(ctx, blob.Ref(r))
		}
		if err != nil {
			slog.WarnContext(ctx, "receipts: a file was not removed", "err", err)
		}
	}
	return nil
}

// ReceiptPage is the cleaned picture of a receipt, as JPEG.
func (s *Service) ReceiptPage(ctx context.Context, id uuid.UUID) ([]byte, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	row, err := dbq.New(s.pool).GetReceipt(ctx, dbq.GetReceiptParams{ID: id, HouseholdID: household})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && row.PageRef == nil {
		return nil, apperr.NotFound()
	} else if err != nil {
		return nil, err
	}
	return s.readBlob(ctx, blob.Ref(*row.PageRef))
}

// GetReceipt returns one receipt.
func (s *Service) GetReceipt(ctx context.Context, id uuid.UUID) (Receipt, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return Receipt{}, err
	}
	return s.receiptView(ctx, household, id)
}

// ListReceipts returns the latest receipts, newest first; open leaves out the accepted ones.
func (s *Service) ListReceipts(ctx context.Context, open bool, limit int) ([]Receipt, error) {
	household, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	q := dbq.New(s.pool)
	rows, err := q.ListReceipts(ctx, dbq.ListReceiptsParams{HouseholdID: household, OnlyOpen: open, PageSize: int32(pageSize(limit))}) //nolint:gosec // at most 200
	if err != nil {
		return nil, err
	}
	return s.receiptViews(ctx, q, household, rows)
}

func (s *Service) receiptView(ctx context.Context, household, id uuid.UUID) (Receipt, error) {
	q := dbq.New(s.pool)
	row, err := q.GetReceipt(ctx, dbq.GetReceiptParams{ID: id, HouseholdID: household})
	if errors.Is(err, pgx.ErrNoRows) {
		return Receipt{}, apperr.NotFound()
	} else if err != nil {
		return Receipt{}, err
	}
	out, err := s.receiptViews(ctx, q, household, []dbq.Receipt{row})
	if err != nil {
		return Receipt{}, err
	}
	return out[0], nil
}

func itemOf(r dbq.ReceiptItem) ReceiptItem {
	return ReceiptItem{
		ID: r.ID, Code: r.Code, Name: r.Name, Quantity: int(r.Quantity), PriceCents: r.PriceCents, DiscountCents: r.DiscountCents,
		TaxCode: r.TaxCode, TaxCents: r.TaxCents, Unsure: r.Unsure, Top: r.Top, Bottom: r.Bottom,
		CategoryID: r.CategoryID, CategorySource: r.CategorySource,
	}
}

func (s *Service) receiptViews(ctx context.Context, q *dbq.Queries, household uuid.UUID, rows []dbq.Receipt) ([]Receipt, error) {
	out := make([]Receipt, len(rows))
	ids := make([]uuid.UUID, len(rows))
	at := map[uuid.UUID]int{}
	for i, r := range rows {
		ids[i], at[r.ID] = r.ID, i
		out[i] = Receipt{
			ID: r.ID, Status: r.Status, Problem: r.Problem, Merchant: r.Merchant, TaxCents: r.TaxCents, TotalCents: r.TotalCents,
			Refund: r.Refund, HasPage: r.PageRef != nil, CreatedAt: r.CreatedAt, Items: []ReceiptItem{}, Candidates: []uuid.UUID{},
		}
		if r.PurchasedOn.Valid {
			d := r.PurchasedOn.Time
			out[i].PurchasedOn = &d
		}
		if r.Status == ReceiptDone && r.OrderID == nil {
			out[i].Status = ReceiptCheck // its order was removed elsewhere
		}
	}
	items, err := q.ListReceiptItems(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		r := &out[at[it.ReceiptID]]
		r.Items = append(r.Items, itemOf(it))
	}
	for i, r := range rows {
		v := &out[i]
		if r.OrderID != nil {
			m, err := q.ReceiptOrderMatch(ctx, dbq.ReceiptOrderMatchParams{OrderID: *r.OrderID, HouseholdID: household})
			if err == nil {
				v.TxnID = &m.TxnID
				continue
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
		if r.TxnID != nil && v.Status != ReceiptDone {
			v.TxnID = r.TxnID
			continue
		}
		if !r.PurchasedOn.Valid || r.TotalCents == 0 {
			continue
		}
		amount := -r.TotalCents
		if r.Refund {
			amount = r.TotalCents
		}
		day := r.PurchasedOn.Time
		found, err := q.ListReceiptCandidates(ctx, dbq.ListReceiptCandidatesParams{
			HouseholdID: household, AmountCents: amount,
			FirstDay: pgtype.Date{Time: day.AddDate(0, 0, -3), Valid: true}, LastDay: pgtype.Date{Time: day.AddDate(0, 0, 14), Valid: true},
		})
		if err != nil {
			return nil, err
		}
		v.Candidates = append(v.Candidates, found...)
	}
	return out, nil
}
