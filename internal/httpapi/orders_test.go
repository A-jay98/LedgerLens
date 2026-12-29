package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/categorise"
	"github.com/a-jay98/ledgerlens/internal/orders"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// orderEnv is a txnEnv with the real categorise and orders steps.
type orderEnv struct {
	*txnEnv
	st  *settings.Store
	run func(t *testing.T)
}

func newOrderEnv(t *testing.T) *orderEnv {
	t.Helper()
	e := &orderEnv{txnEnv: newTxnEnv(t)}
	st, err := settings.NewStore(e.a.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.st = st
	cat := categorise.New(categorise.Config{Pool: e.a.pool, Settings: st})
	os := orders.New(orders.Config{Pool: e.a.pool, Settings: st})
	e.run = func(t *testing.T) {
		t.Helper()
		if err := cat.Run(t.Context(), e.hh); err != nil {
			t.Fatal(err)
		}
		if err := os.Run(t.Context(), e.hh); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *orderEnv) importCSV(t *testing.T, csv string, status int, out any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/api/orders/import?importer=amazon_export", strings.NewReader(csv))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "https://ledgerlens.test")
	for k, v := range e.a.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	e.a.h.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("import: %d (want %d) %s", rec.Code, status, rec.Body)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *orderEnv) charges(t *testing.T, state string) []OrderCharge {
	t.Helper()
	var p OrderChargePage
	e.do(t, "GET", "/api/orders/charges?state="+state, "", 200, &p)
	return p.Charges
}

func (e *orderEnv) chargeOf(t *testing.T, state string, txn uuid.UUID) *OrderCharge {
	t.Helper()
	for _, c := range e.charges(t, state) {
		if c.Txn.Id == txn {
			return &c
		}
	}
	return nil
}

func (e *orderEnv) txnOut(t *testing.T, id uuid.UUID) Txn {
	t.Helper()
	var x Txn
	e.do(t, "GET", "/api/transactions/"+id.String(), "", 200, &x)
	return x
}

func (e *orderEnv) spent(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := e.a.pool.QueryRow(t.Context(), `SELECT COALESCE(-sum(amount_cents) FILTER (WHERE flow = 'out'), 0)::bigint FROM txn_part WHERE household_id = $1`, e.hh).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Two shipments: 22.60 + 45.20 = 67.80 of items; the card was charged 75.69 (tax and shipping).
const ordersCSV = `"Website","Order ID","Order Date","Currency","Quantity","Product Name","Total Owed","Ship Date","Payment Instrument Type","Order Status","Carrier Name & Tracking Number"
"Amazon.ca","701-0000001-0000001","2026-03-01T10:00:00Z","CAD","2","USB cable, 2 pack","22.60","2026-03-02T00:00:00Z","Visa - 1234","Closed","CARRIER 111"
"Amazon.ca","701-0000001-0000001","2026-03-01T10:00:00Z","CAD","1","Desk lamp","45.20","2026-03-02T00:00:00Z","Visa - 1234","Closed","CARRIER 111"
"Amazon.ca","701-0000002-0000002","2026-03-10T10:00:00Z","CAD","1","Coffee beans","18.00","2026-03-11T00:00:00Z","Visa - 1234","Closed","CARRIER 333"
`

func TestImportOrdersRefreshesInPlaceAndRefusesUnknownLayouts(t *testing.T) {
	e := newOrderEnv(t)
	var r OrderImportResult
	e.importCSV(t, ordersCSV, 200, &r)
	if r.Created != 2 || r.Updated != 0 || r.Items != 3 || r.SkippedRows != 0 {
		t.Fatalf("%+v", r)
	}
	e.importCSV(t, ordersCSV, 200, &r)
	if r.Created != 0 || r.Updated != 2 {
		t.Fatalf("a second import must refresh: %+v", r)
	}
	var page OrderPage
	e.do(t, "GET", "/api/orders", "", 200, &page)
	if len(page.Orders) != 2 || page.Orders[0].OrderRef != "701-0000002-0000002" || len(page.Orders[1].Items) != 2 || page.Orders[1].TotalCents != 6780 {
		t.Fatalf("%+v", page)
	}
	e.do(t, "GET", "/api/orders?q=lamp", "", 200, &page)
	if len(page.Orders) != 1 {
		t.Fatalf("search: %+v", page)
	}

	// A file that is not that layout names what is missing.
	var p Problem
	e.importCSV(t, "Order ID,When,Thing\n1,2026-01-01,x\n", 400, &p)
	if p.Detail == nil || !strings.Contains(*p.Detail, "Order Date") || !strings.Contains(*p.Detail, "Total Owed") || !strings.Contains(*p.Detail, "Product Name") {
		t.Fatalf("the missing columns must be named: %+v", p)
	}
	// The other household sees none of it.
	var n int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM online_order WHERE household_id = $1`, e.other.hh).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestOrderChargesAreProposedThenConfirmedIntoExactSplits(t *testing.T) {
	e := newOrderEnv(t)
	e.importCSV(t, ordersCSV, 200, nil)
	// 22.60 + 45.20 = 67.80: the card was charged exactly that.
	big := e.txn(t, e.hh, e.card, "2026-03-03", -6780, "AMAZON.CA*1A2B3C4D")
	beans := e.txn(t, e.hh, e.card, "2026-03-12", -1800, "AMZN Mktp CA*2K4HG8Z1")
	e.txn(t, e.hh, e.card, "2026-03-05", -6780, "NETFLIX.COM")   // not a shop: never listed
	e.txn(t, e.hh, e.card, "2026-03-05", -999, "AMAZON.CA*ZZZZ") // no order of that amount
	e.run(t)

	open := e.charges(t, "open")
	if len(open) != 3 {
		t.Fatalf("%d open charges, want the three Amazon ones", len(open))
	}
	c := e.chargeOf(t, "open", big)
	if c == nil || len(c.Matches) != 1 || c.Matches[0].Status != "suggested" || c.Matches[0].Source != "auto" ||
		c.Matches[0].Order.OrderRef != "701-0000001-0000001" || c.Matches[0].ScopeCents != 6780 {
		t.Fatalf("%+v", c)
	}
	// Proposals change nothing.
	if x := e.txnOut(t, big); len(x.Splits) != 0 {
		t.Fatalf("a proposal split the charge: %+v", x.Splits)
	}
	spentBefore := e.spent(t)

	groceries, dining := e.cat("food.groceries"), e.cat("food.dining_out")
	items := c.Matches[0].Order.Items
	body := fmt.Sprintf(`{"status":"confirmed","apply":{"mode":"split","itemCategories":[{"itemId":"%s","categoryId":"%s"},{"itemId":"%s","categoryId":"%s"}]}}`,
		items[0].Id, groceries, items[1].Id, dining)
	var out OrderCharge
	e.do(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), body, 200, &out)
	if len(out.Matches) != 1 || out.Matches[0].Status != "confirmed" {
		t.Fatalf("%+v", out)
	}
	sp := out.Txn.Splits
	if len(sp) != 2 {
		t.Fatalf("%+v", sp)
	}
	var sum int64
	for _, s := range sp {
		sum += s.AmountCents
		if s.Source != "order" || s.AmountCents >= 0 || s.CategoryId == nil {
			t.Fatalf("%+v", s)
		}
	}
	if sum != -6780 {
		t.Fatalf("parts add up to %d, want the charge exactly", sum)
	}
	if e.spent(t) != spentBefore {
		t.Fatalf("splitting changed the household's spending: %d -> %d", spentBefore, e.spent(t))
	}
	// It is out of the open list, in the matched one, and another charge cannot take the same order.
	if e.chargeOf(t, "open", big) != nil || e.chargeOf(t, "matched", big) == nil {
		t.Fatal("state lists")
	}
	twin := e.txn(t, e.hh, e.card, "2026-03-04", -6780, "AMAZON.CA*TWIN")
	e.run(t)
	if tc := e.chargeOf(t, "open", twin); tc == nil || len(tc.Matches) != 0 {
		t.Fatalf("a claimed order was offered again: %+v", tc)
	}
	e.problem(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, twin, c.Matches[0].OrderId), 409, "conflict")

	// A user edit of the splits replaces the order's parts (and stays the user's through the pipeline).
	e.do(t, "PUT", "/api/transactions/"+big.String()+"/splits", fmt.Sprintf(`{"splits":[{"amountCents":-6780,"categoryId":"%s"}]}`, dining), 200, nil)
	e.run(t)
	if x := e.txnOut(t, big); len(x.Splits) != 1 || x.Splits[0].Source != "user" {
		t.Fatalf("%+v", x.Splits)
	}

	// Beans: confirm without splitting, with one category.
	bc := e.chargeOf(t, "open", beans)
	e.do(t, "PUT", "/api/order-matches/"+bc.Matches[0].Id.String(), fmt.Sprintf(`{"status":"confirmed","apply":{"mode":"category","categoryId":"%s"}}`, groceries), 200, &out)
	if x := out.Txn; len(x.Splits) != 0 || x.CategoryId == nil || *x.CategoryId != groceries || *x.CategorySource != "user" || x.Review != nil {
		t.Fatalf("%+v", x)
	}
	e.problem(t, "PUT", "/api/order-matches/"+bc.Matches[0].Id.String(), `{"status":"confirmed","apply":{"mode":"category"}}`, 400, "invalid_value")
}

func TestRejectedOrderMatchesAreNeverProposedAgain(t *testing.T) {
	e := newOrderEnv(t)
	e.importCSV(t, ordersCSV, 200, nil)
	beans := e.txn(t, e.hh, e.card, "2026-03-12", -1800, "AMAZON.CA*BEANS")
	e.run(t)
	c := e.chargeOf(t, "open", beans)
	if len(c.Matches) != 1 {
		t.Fatalf("%+v", c)
	}
	var out OrderCharge
	e.do(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), `{"status":"rejected"}`, 200, &out)
	if len(out.Matches) != 0 {
		t.Fatalf("%+v", out)
	}
	for i := 0; i < 2; i++ {
		e.run(t)
		if c := e.chargeOf(t, "open", beans); c == nil || len(c.Matches) != 0 {
			t.Fatalf("a rejected pair came back: %+v", c)
		}
		// A fresh import of the same file does not bring it back either.
		e.importCSV(t, ordersCSV, 200, nil)
	}
	// Picking it by hand lifts the rejection and confirms.
	var order OrderPage
	e.do(t, "GET", "/api/orders?q=coffee", "", 200, &order)
	e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s","apply":{"mode":"none"}}`, beans, order.Orders[0].Id), 200, &out)
	if len(out.Matches) != 1 || out.Matches[0].Status != "confirmed" || out.Matches[0].Source != "user" || len(out.Txn.Splits) != 0 {
		t.Fatalf("%+v", out)
	}
	// Rejecting a confirmed match takes back the parts it wrote.
	e.do(t, "PUT", "/api/order-matches/"+out.Matches[0].Id.String(), `{"status":"confirmed","apply":{"mode":"split"}}`, 200, &out)
	if len(out.Txn.Splits) != 1 || out.Txn.Splits[0].Source != "order" || out.Txn.Splits[0].AmountCents != -1800 {
		t.Fatalf("%+v", out.Txn.Splits)
	}
	e.do(t, "PUT", "/api/order-matches/"+out.Matches[0].Id.String(), `{"status":"rejected"}`, 200, &out)
	if len(out.Txn.Splits) != 0 {
		t.Fatalf("%+v", out.Txn.Splits)
	}
}

func TestConfirmingKeepsPartsTheUserMade(t *testing.T) {
	e := newOrderEnv(t)
	e.importCSV(t, ordersCSV, 200, nil)
	beans := e.txn(t, e.hh, e.card, "2026-03-12", -1800, "AMAZON.CA*BEANS")
	e.run(t)
	c := e.chargeOf(t, "open", beans)
	e.do(t, "PUT", "/api/transactions/"+beans.String()+"/splits", `{"splits":[{"amountCents":-1000},{"amountCents":-800}]}`, 200, nil)
	e.problem(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), `{"status":"confirmed"}`, 409, "conflict")
	if x := e.txnOut(t, beans); len(x.Splits) != 2 || x.Splits[0].Source != "user" {
		t.Fatalf("%+v", x.Splits)
	}
	// Recording the match alone is fine.
	e.do(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), `{"status":"confirmed","apply":{"mode":"none"}}`, 200, nil)
	if x := e.txnOut(t, beans); len(x.Splits) != 2 {
		t.Fatalf("%+v", x.Splits)
	}
}

func TestPickAnOrderByHandSpreadsTheDifference(t *testing.T) {
	e := newOrderEnv(t)
	var o Order
	e.do(t, "POST", "/api/orders", fmt.Sprintf(`{"merchant":"Walmart.ca","orderRef":"W-1","orderedOn":"2026-03-01","totalCents":3000,"paymentHint":"Visa 1234",
		"items":[{"name":"Rice","totalCents":1000,"categoryId":"%s"},{"name":"Soap","totalCents":2000}]}`, e.cat("food.groceries")), 201, &o)
	if o.Source != "manual" || len(o.Items) != 2 || o.Items[0].Quantity != 1 {
		t.Fatalf("%+v", o)
	}
	// Same shop and reference: refreshed, not duplicated.
	e.do(t, "POST", "/api/orders", `{"merchant":"Walmart.ca","orderRef":"W-1","orderedOn":"2026-03-01","totalCents":3000,"items":[{"name":"Rice","totalCents":1000},{"name":"Soap","totalCents":2000}]}`, 201, &o)
	var page OrderPage
	e.do(t, "GET", "/api/orders", "", 200, &page)
	if len(page.Orders) != 1 || page.Orders[0].Items[0].CategoryId == nil {
		t.Fatalf("%+v", page) // and the item's category survived the refresh
	}
	// The charge is 33.34 (a tip nobody wrote down); the shop is not listed by name, but the order's shop counts.
	charge := e.txn(t, e.hh, e.card, "2026-03-04", -3334, "WALMART SUPERCENTRE 1234")
	e.run(t)
	if c := e.chargeOf(t, "open", charge); c == nil || len(c.Matches) != 0 {
		t.Fatalf("%+v", c)
	}
	var out OrderCharge
	e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, o.Id), 200, &out)
	sp := out.Txn.Splits
	if len(sp) != 2 || sp[0].AmountCents+sp[1].AmountCents != -3334 || sp[0].AmountCents != -1111 || sp[1].AmountCents != -2223 {
		t.Fatalf("%+v", sp)
	}
	// A shipment the order does not have.
	e.problem(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s","shipment":"nope"}`, charge, o.Id), 400, "invalid_value")
	// Credits are not purchases.
	credit := e.txn(t, e.hh, e.card, "2026-03-05", 500, "WALMART REFUND")
	e.problem(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, credit, o.Id), 400, "invalid_value")
	// Bad input.
	e.problem(t, "POST", "/api/orders", `{"merchant":"","orderRef":"x","orderedOn":"2026-03-01","totalCents":1}`, 400, "invalid_value")
	e.problem(t, "POST", "/api/orders", fmt.Sprintf(`{"merchant":"A","orderRef":"x","orderedOn":"2026-03-01","totalCents":1,"items":[{"name":"i","totalCents":1,"categoryId":"%s"}]}`, e.other.category), 400, "invalid_value")
}

func TestOrdersAreScopedToTheHousehold(t *testing.T) {
	e := newOrderEnv(t)
	// The other household has an order, a charge and a match.
	order, match := uuid.New(), uuid.New()
	e.exec(t, `INSERT INTO online_order (id, household_id, source, merchant, order_ref, ordered_on, total_cents) VALUES ($1, $2, 'manual', 'Amazon.ca', 'X', '2026-03-01', 500)`, order, e.other.hh)
	theirs := &txnEnv{setupEnv: e.setupEnv, imp: map[uuid.UUID]uuid.UUID{}}
	charge := theirs.txn(t, e.other.hh, e.other.account, "2026-03-02", -500, "AMAZON.CA*THEIRS")
	e.exec(t, `INSERT INTO order_match (id, household_id, txn_id, order_id, shipment, source, status) VALUES ($1, $2, $3, $4, '', 'auto', 'suggested')`, match, e.other.hh, charge, order)

	mine := e.txn(t, e.hh, e.card, "2026-03-02", -500, "AMAZON.CA*MINE")
	e.run(t)
	if len(e.charges(t, "all")) != 1 {
		t.Fatalf("saw the other household's charge")
	}
	if c := e.chargeOf(t, "open", mine); c == nil || len(c.Matches) != 0 {
		t.Fatalf("matched to the other household's order: %+v", c)
	}
	var page OrderPage
	e.do(t, "GET", "/api/orders", "", 200, &page)
	if len(page.Orders) != 0 {
		t.Fatal("saw the other household's order")
	}
	e.problem(t, "PUT", "/api/order-matches/"+match.String(), `{"status":"confirmed"}`, 404, "not_found")
	e.problem(t, "PUT", "/api/order-matches/"+match.String(), `{"status":"rejected"}`, 404, "not_found")
	e.problem(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, mine, order), 404, "not_found")
	e.problem(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, order), 404, "not_found")
	var st string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT status FROM order_match WHERE id = $1`, match).Scan(&st); err != nil || st != "suggested" {
		t.Fatalf("%s %v", st, err)
	}
	// Item categories of another household are refused.
	e.do(t, "POST", "/api/orders", `{"merchant":"Amazon.ca","orderRef":"M-1","orderedOn":"2026-03-01","totalCents":500,"items":[{"name":"i","totalCents":500}]}`, 201, nil)
	e.run(t)
	c := e.chargeOf(t, "open", mine)
	e.problem(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), fmt.Sprintf(`{"status":"confirmed","apply":{"mode":"category","categoryId":"%s"}}`, e.other.category), 400, "invalid_value")
}

func TestConfirmedPartsWithoutACategoryTakeTheChargesAndStayInReviewOtherwise(t *testing.T) {
	e := newOrderEnv(t)
	e.importCSV(t, ordersCSV, 200, nil)
	beans := e.txn(t, e.hh, e.card, "2026-03-12", -1800, "AMAZON.CA*BEANS")
	e.run(t)
	c := e.chargeOf(t, "open", beans)
	if c.Txn.Review == nil {
		t.Fatalf("an unknown merchant must wait in Review: %+v", c.Txn)
	}
	e.do(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), `{"status":"confirmed"}`, 200, nil)
	x := e.txnOut(t, beans)
	if len(x.Splits) != 1 || x.Review == nil {
		t.Fatalf("uncategorised parts must leave the charge in Review: %+v", x)
	}
	// With a category on the charge, the parts take it and Review is done.
	groceries := e.cat("food.groceries")
	e.exec(t, `UPDATE txn SET category_id = $2, category_source = 'user' WHERE id = $1`, beans, groceries)
	e.do(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), `{"status":"confirmed"}`, 200, nil)
	x = e.txnOut(t, beans)
	if len(x.Splits) != 1 || x.Splits[0].CategoryId == nil || *x.Splits[0].CategoryId != groceries || x.Review != nil {
		t.Fatalf("%+v", x)
	}
	// Confirming again with none keeps the parts.
	e.do(t, "PUT", "/api/order-matches/"+c.Matches[0].Id.String(), `{"status":"confirmed","apply":{"mode":"none"}}`, 200, nil)
	if x = e.txnOut(t, beans); len(x.Splits) != 1 {
		t.Fatalf("%+v", x.Splits)
	}
}

func TestDeletingAnOrderTakesItsPartsBackAndLeavesTheCharge(t *testing.T) {
	e := newOrderEnv(t)
	charge := e.txn(t, e.hh, e.card, "2026-03-04", -3334, "WALMART SUPERCENTRE 1234")
	var o Order
	e.do(t, "POST", "/api/orders", fmt.Sprintf(`{"merchant":"Walmart.ca","orderRef":"W-1","orderedOn":"2026-03-01","totalCents":3334,
		"items":[{"name":"Rice","totalCents":1000,"categoryId":"%s"},{"name":"Soap","totalCents":2000,"categoryId":"%s"}]}`, e.cat("food.groceries"), e.cat("food.groceries")), 201, &o)
	var out OrderCharge
	e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, o.Id), 200, &out)
	if len(out.Txn.Splits) != 2 {
		t.Fatalf("%+v", out.Txn.Splits)
	}
	// Another household's order is not found, and nothing changed.
	other := uuid.New()
	e.exec(t, `INSERT INTO online_order (id, household_id, source, merchant, order_ref, ordered_on, total_cents) VALUES ($1, $2, 'manual', 'Amazon.ca', 'X', '2026-03-01', 500)`, other, e.other.hh)
	e.problem(t, "DELETE", "/api/orders/"+other.String(), "", 404, "not_found")

	e.do(t, "DELETE", "/api/orders/"+o.Id.String(), "", 204, nil)
	if got := e.txnOut(t, charge); len(got.Splits) != 0 || got.AmountCents != -3334 {
		t.Fatalf("%+v", got)
	}
	var n int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM online_order WHERE id = $1) + (SELECT count(*) FROM online_order_item WHERE order_id = $1) + (SELECT count(*) FROM order_match WHERE order_id = $1)`, o.Id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("left behind: %d %v", n, err)
	}
	e.problem(t, "DELETE", "/api/orders/"+o.Id.String(), "", 404, "not_found")
}

func TestUndoingASplitPutsAnUncategorisedChargeBackInReview(t *testing.T) {
	e := newOrderEnv(t)
	charge := e.txn(t, e.hh, e.card, "2026-03-04", -3000, "WALMART SUPERCENTRE 1234")
	e.exec(t, `UPDATE txn SET review = 'new_merchant', reviewed_at = NULL, category_id = NULL WHERE id = $1`, charge)
	groceries := e.cat("food.groceries")
	var o Order
	body := fmt.Sprintf(`{"merchant":"Walmart.ca","orderRef":"W-2","orderedOn":"2026-03-01","totalCents":3000,
		"items":[{"name":"Rice","totalCents":1000,"categoryId":"%s"},{"name":"Soap","totalCents":2000,"categoryId":"%s"}]}`, groceries, groceries)
	e.do(t, "POST", "/api/orders", body, 201, &o)
	var out OrderCharge
	e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, o.Id), 200, &out)
	if got := e.txnOut(t, charge); got.Review != nil || len(got.Splits) != 2 {
		t.Fatalf("a fully categorised split should finish the review: %+v", got)
	}
	e.do(t, "DELETE", "/api/orders/"+o.Id.String(), "", 204, nil)
	if got := e.txnOut(t, charge); got.Review == nil || len(got.Splits) != 0 {
		t.Fatalf("undoing must return the charge to Review: %+v", got)
	}

	// Rejecting a confirmed match does the same.
	e.do(t, "POST", "/api/orders", strings.Replace(body, "W-2", "W-3", 1), 201, &o)
	e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, o.Id), 200, &out)
	e.do(t, "PUT", "/api/order-matches/"+out.Matches[0].Id.String(), `{"status":"rejected"}`, 200, nil)
	if got := e.txnOut(t, charge); got.Review == nil {
		t.Fatalf("rejecting must return the charge to Review: %+v", got)
	}
}

func TestOneChargeIsFetchedByIDWhateverItsStateOrShop(t *testing.T) {
	e := newOrderEnv(t)
	charge := e.txn(t, e.hh, e.card, "2026-03-04", -3000, "SOME LOCAL SHOP")
	var o Order
	e.do(t, "POST", "/api/orders", `{"merchant":"Local","orderRef":"L-1","orderedOn":"2026-03-01","totalCents":3000,"items":[{"name":"A","totalCents":3000}]}`, 201, &o)
	e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, o.Id), 200, nil)
	var p OrderChargePage
	e.do(t, "GET", "/api/orders/charges?txn="+charge.String(), "", 200, &p)
	if len(p.Charges) != 1 || p.Charges[0].Txn.Id != charge || len(p.Charges[0].Matches) != 1 || p.Charges[0].Matches[0].Status != OrderMatchStatus("confirmed") {
		t.Fatalf("%+v", p)
	}
	e.problem(t, "GET", "/api/orders/charges?txn="+uuid.NewString(), "", 404, "not_found")
}

func TestASavedOrderKeepsACategoryOnlyForTheSameItem(t *testing.T) {
	e := newOrderEnv(t)
	groceries, dining := e.cat("food.groceries"), e.cat("food.dining_out")
	post := func(items string) Order {
		var o Order
		e.do(t, "POST", "/api/orders", `{"merchant":"Local","orderRef":"L-9","orderedOn":"2026-03-01","totalCents":3000,"items":[`+items+`]}`, 201, &o)
		return o
	}
	cat := func(o Order, i int) *uuid.UUID { return o.Items[i].CategoryId }
	_ = post(fmt.Sprintf(`{"name":"Rice","totalCents":1000,"categoryId":"%s"},{"name":"Soap","totalCents":2000,"categoryId":"%s"}`, groceries, groceries))
	// A category sent now wins.
	o := post(fmt.Sprintf(`{"name":"Rice","totalCents":1000,"categoryId":"%s"},{"name":"Soap","totalCents":2000}`, dining))
	if c := cat(o, 0); c == nil || *c != dining {
		t.Fatalf("the category sent must win: %v", c)
	}
	// None sent: kept for the same item, dropped when another item is in that place.
	if c := cat(o, 1); c == nil || *c != groceries {
		t.Fatalf("same item keeps its category: %v", c)
	}
	o = post(`{"name":"Pasta","totalCents":1000},{"name":"Soap","totalCents":2000}`)
	if cat(o, 0) != nil {
		t.Fatalf("a different item must not inherit the category: %v", cat(o, 0))
	}
	if c := cat(o, 1); c == nil || *c != groceries {
		t.Fatalf("same item keeps its category: %v", c)
	}
}

func TestChangingPartsByHandReleasesTheOrder(t *testing.T) {
	e := newOrderEnv(t)
	groceries := e.cat("food.groceries")
	charge := e.txn(t, e.hh, e.card, "2026-03-04", -3000, "WALMART SUPERCENTRE 1234")
	split := func() {
		var o Order
		e.do(t, "POST", "/api/orders", fmt.Sprintf(`{"merchant":"Walmart.ca","orderRef":"W-5","orderedOn":"2026-03-01","totalCents":3000,
			"items":[{"name":"Rice","totalCents":1000,"categoryId":"%s"},{"name":"Soap","totalCents":2000,"categoryId":"%s"}]}`, groceries, groceries), 201, &o)
		e.do(t, "POST", "/api/order-matches", fmt.Sprintf(`{"txnId":"%s","orderId":"%s"}`, charge, o.Id), 200, nil)
	}
	confirmed := func() int {
		var n int
		if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM order_match WHERE txn_id = $1 AND status = 'confirmed'`, charge).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	split()
	if confirmed() != 1 {
		t.Fatal("setup")
	}
	e.do(t, "PUT", "/api/transactions/"+charge.String()+"/splits", `{"splits":[{"amountCents":-1500},{"amountCents":-1500}]}`, 200, nil)
	if confirmed() != 0 {
		t.Fatal("replacing the parts must release the order")
	}
	// Removing the parts, and turning the charge into a transfer, do too.
	e.do(t, "PUT", "/api/transactions/"+charge.String()+"/splits", `{"splits":[]}`, 200, nil)
	split()
	e.do(t, "PUT", "/api/transactions/"+charge.String()+"/splits", `{"splits":[]}`, 200, nil)
	if confirmed() != 0 {
		t.Fatal("removing the parts must release the order")
	}
	split()
	e.do(t, "PATCH", "/api/transactions/"+charge.String(), `{"kind":"transfer"}`, 200, nil)
	if confirmed() != 0 {
		t.Fatal("a transfer is explained by no order")
	}
}

// Confirming a match must take the charge's lock before the match's, as the
// ledger's split edits do. With the charge locked by someone else, Decide
// waits on it without holding the match row; holding the match row while
// waiting is what deadlocked against SetSplits.
func TestDecideLocksTheChargeBeforeTheMatch(t *testing.T) {
	e := newOrderEnv(t)
	e.importCSV(t, ordersCSV, 200, nil)
	big := e.txn(t, e.hh, e.card, "2026-03-03", -6780, "AMAZON.CA*1A2B3C4D")
	e.run(t)
	c := e.chargeOf(t, "open", big)
	if c == nil || len(c.Matches) != 1 {
		t.Fatalf("%+v", c)
	}
	match := c.Matches[0].Id

	ctx := t.Context()
	holder, err := e.a.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(context.Background()) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM txn WHERE id = $1 FOR UPDATE`, big); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.do(t, "PUT", "/api/order-matches/"+match.String(), `{"status":"rejected"}`, 200, nil)
	}()
	// Wait until the request is blocked on a lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var n int
		if err := e.a.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the request never waited on the charge")
		}
		time.Sleep(20 * time.Millisecond)
	}
	probe, err := e.a.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_, err = probe.Exec(ctx, `SELECT 1 FROM order_match WHERE id = $1 FOR UPDATE NOWAIT`, match)
	_ = probe.Rollback(ctx)
	if err != nil {
		t.Fatalf("the waiting request holds the match row: %v", err)
	}
	if err := holder.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	<-done
}
