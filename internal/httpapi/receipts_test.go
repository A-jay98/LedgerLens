package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/orders"
	"github.com/a-jay98/ledgerlens/internal/receipt"
)

// textReceipts reads a "PDF" that is plain text after its first line. VIEW as
// the second line gives it a page picture.
type textReceipts struct{}

func (textReceipts) Read(_ context.Context, data []byte) (receipt.Result, error) {
	_, body, _ := strings.Cut(string(data), "\n")
	if strings.HasPrefix(body, "BAD") {
		return receipt.Result{}, receipt.ErrUnreadable
	}
	if strings.HasPrefix(body, "PANIC") {
		panic("made to")
	}
	body, view := strings.CutPrefix(body, "VIEW\n")
	var ls []receipt.Line
	for _, l := range strings.Split(body, "\n") {
		ls = append(ls, receipt.Line{Text: l})
	}
	r := receipt.Result{Receipt: receipt.Parse(ls)}
	if view {
		r.View = []byte("picture of " + body)
	}
	return r, nil
}

const costcoTrip = `COSTCO WHOLESALE
Exampletown #999
111 BANANAS 1.99
222 KS BACON 18.99
333 PAPER TWL 20.00 GP
1444 TPD/333 5.00-GP
SUBTOTAL 35.98
TAX 1.80
**** TOTAL 37.78
2026/03/10 14:02
(G)GST 5% 0.75
(P)PST 7% 1.05
`

func (e *orderEnv) addReceipt(t *testing.T, text, query string, want int) Receipt {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/api/receipts"+query, strings.NewReader("%PDF-fake\n"+text))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "https://ledgerlens.test")
	for k, v := range e.a.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	e.a.h.ServeHTTP(rec, req)
	if rec.Code != want {
		t.Fatalf("upload: %d (want %d) %s", rec.Code, want, rec.Body)
	}
	var r Receipt
	if want == http.StatusAccepted {
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (e *orderEnv) receipt(t *testing.T, id uuid.UUID) Receipt {
	t.Helper()
	var r Receipt
	e.do(t, "GET", "/api/receipts/"+id.String(), "", 200, &r)
	return r
}

// read uploads and runs the reading job.
func (e *orderEnv) read(t *testing.T, text, query string) Receipt {
	t.Helper()
	r := e.addReceipt(t, text, query, http.StatusAccepted)
	if r.Status != "reading" {
		t.Fatalf("status after upload = %s", r.Status)
	}
	if err := e.a.orders.ReadReceipt(t.Context(), e.hh, r.Id); err != nil {
		t.Fatal(err)
	}
	return e.receipt(t, r.Id)
}

func write(r Receipt, edit func(i int, it *ReceiptItem) uuid.UUID) string {
	b := ReceiptWrite{Merchant: r.Merchant, TaxCents: r.TaxCents, TotalCents: r.TotalCents, PurchasedOn: *r.PurchasedOn}
	m := map[string]any{"merchant": b.Merchant, "purchasedOn": b.PurchasedOn, "taxCents": b.TaxCents, "totalCents": b.TotalCents}
	var items []map[string]any
	for i := range r.Items {
		it := r.Items[i]
		c := edit(i, &it)
		items = append(items, map[string]any{"id": it.Id, "name": it.Name, "netCents": it.NetCents, "categoryId": c})
	}
	m["items"] = items
	s, _ := json.Marshal(m)
	return string(s)
}

func (e *orderEnv) splitsByCategory(t *testing.T, txn uuid.UUID) map[uuid.UUID]int64 {
	t.Helper()
	out := map[uuid.UUID]int64{}
	for _, s := range e.txnOut(t, txn).Splits {
		if s.CategoryId != nil {
			out[*s.CategoryId] += s.AmountCents
		} else {
			out[uuid.Nil] += s.AmountCents
		}
	}
	return out
}

func TestReceiptSplitsItsChargeWithoutAsking(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	r := e.read(t, costcoTrip, "")
	if r.Status != "done" || r.Txn == nil || r.Txn.Id != txn || len(r.Items) != 3 {
		t.Fatalf("receipt = %+v", r)
	}
	// All the tax is on the paper towels: food carries none.
	got := e.splitsByCategory(t, txn)
	if got[e.cat("food.groceries")] != -2098 || got[e.cat("shopping.household")] != -1680 || len(got) != 2 {
		t.Fatalf("splits = %v", got)
	}
	if x := e.txnOut(t, txn); x.Review != nil {
		t.Errorf("still in review: %v", *x.Review)
	}

	// Removing it takes the parts back.
	e.do(t, "DELETE", "/api/receipts/"+r.Id.String(), "", 204, nil)
	if x := e.txnOut(t, txn); len(x.Splits) != 0 {
		t.Errorf("parts left: %+v", x.Splits)
	}
	e.problem(t, "GET", "/api/receipts/"+r.Id.String(), "", 404, "not_found")
}

func TestReceiptWaitsForItsCharge(t *testing.T) {
	e := newOrderEnv(t)
	r := e.read(t, costcoTrip, "")
	if r.Status != "done" || r.Txn != nil {
		t.Fatalf("receipt = %+v", r)
	}
	txn := e.txn(t, e.hh, e.card, "2026-03-12", -3778, "COSTCO WHOLESALE W999")
	e.run(t)
	if got := e.splitsByCategory(t, txn); len(got) != 2 {
		t.Fatalf("splits = %v", got)
	}
	e.run(t) // again: nothing changes
	if r = e.receipt(t, r.Id); r.Txn == nil || r.Txn.Id != txn {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestReceiptAsksWhenItsChargeHasAnotherName(t *testing.T) {
	e := newOrderEnv(t)
	r := e.read(t, costcoTrip, "")
	open := func() []Receipt {
		t.Helper()
		var l struct{ Receipts []Receipt }
		e.do(t, "GET", "/api/receipts?open=true", "", 200, &l)
		return l.Receipts
	}
	if len(open()) != 0 {
		t.Fatal("a receipt that waits for its charge needs nobody")
	}
	txn := e.txn(t, e.hh, e.card, "2026-03-12", -3778, "SOME OTHER NAME")
	e.run(t)
	l := open()
	if len(l) != 1 || l[0].Txn != nil || len(l[0].Candidates) != 1 || l[0].Candidates[0].Id != txn || len(e.txnOut(t, txn).Splits) != 0 {
		t.Fatalf("open = %+v", l)
	}
	body := strings.Replace(write(r, func(_ int, it *ReceiptItem) uuid.UUID { return *it.CategoryId }), "{", fmt.Sprintf(`{"txnId":%q,`, txn), 1)
	e.do(t, "PUT", "/api/receipts/"+r.Id.String(), body, 200, &r)
	if r.Txn == nil || r.Txn.Id != txn || len(open()) != 0 {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestReceiptWithTwoPossibleChargesAsks(t *testing.T) {
	e := newOrderEnv(t)
	a := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	b := e.txn(t, e.hh, e.card, "2026-03-12", -3778, "COSTCO WHOLESALE W999")
	r := e.read(t, costcoTrip, "")
	if r.Txn != nil || len(r.Candidates) != 2 || len(e.txnOut(t, a).Splits)+len(e.txnOut(t, b).Splits) != 0 {
		t.Fatalf("receipt = %+v", r)
	}
	body := strings.Replace(write(r, func(_ int, it *ReceiptItem) uuid.UUID { return *it.CategoryId }), "{", fmt.Sprintf(`{"txnId":%q,`, b), 1)
	e.do(t, "PUT", "/api/receipts/"+r.Id.String(), body, 200, &r)
	if r.Txn == nil || r.Txn.Id != b || len(e.txnOut(t, b).Splits) != 2 {
		t.Fatalf("receipt = %+v", r)
	}
	// Changing one's mind moves the split.
	body = strings.Replace(body, b.String(), a.String(), 1)
	e.do(t, "PUT", "/api/receipts/"+r.Id.String(), body, 200, &r)
	if len(e.txnOut(t, a).Splits) != 2 || len(e.txnOut(t, b).Splits) != 0 {
		t.Fatal("the split did not move")
	}
}

func TestReceiptCorrectionsAreRemembered(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -3000, "COSTCO WHOLESALE W999")
	const trip = "COSTCO\n111 BANANAS 1.99\n555 QX ZORB 20.00 H\nSUBTOTAL 21.99\nTAX 8.01\nTOTAL 30.00\n2026/03/%d\n"
	r := e.read(t, fmt.Sprintf(trip, 10), "")
	if r.Status != "check" || r.Items[1].CategoryId != nil || r.Items[0].CategorySource != "guess" {
		t.Fatalf("an item nobody knows must be asked about: %+v", r)
	}
	if n := len(e.txnOut(t, txn).Splits); n != 0 {
		t.Fatalf("split before it was accepted: %d", n)
	}
	path := "/api/receipts/" + r.Id.String()
	pets := e.cat("pets.pet_food")
	keep := func(_ int, it *ReceiptItem) uuid.UUID {
		if it.CategoryId != nil {
			return *it.CategoryId
		}
		return pets
	}
	e.problem(t, "PUT", path, write(r, func(i int, it *ReceiptItem) uuid.UUID {
		it.NetCents++
		return keep(i, it)
	}), 400, "invalid_value")
	e.problem(t, "PUT", path, write(r, func(int, *ReceiptItem) uuid.UUID { return uuid.New() }), 400, "invalid_value")
	e.do(t, "PUT", path, write(r, keep), 200, &r)
	if r.Status != "done" || e.splitsByCategory(t, txn)[pets] != -2801 {
		t.Fatalf("receipt = %+v, splits %v", r, e.splitsByCategory(t, txn))
	}
	// Saving it again with another category splits the same charge again.
	home := e.cat("shopping.household")
	e.do(t, "PUT", path, write(r, func(i int, it *ReceiptItem) uuid.UUID {
		if i == 1 {
			return home
		}
		return *it.CategoryId
	}), 200, &r)
	if got := e.splitsByCategory(t, txn); got[home] != -2801 || got[pets] != 0 {
		t.Fatalf("splits = %v", got)
	}

	// The next trip needs no one.
	next := e.txn(t, e.hh, e.card, "2026-03-21", -3000, "COSTCO WHOLESALE W999")
	r = e.read(t, fmt.Sprintf(trip, 20), "")
	if r.Status != "done" || r.Items[1].CategorySource != "learned" || e.splitsByCategory(t, next)[home] != -2801 {
		t.Fatalf("second trip = %+v", r)
	}
}

func TestReceiptThatDoesNotAddUpIsNotUsed(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	r := e.read(t, strings.Replace(costcoTrip, "18.99", "13.99", 1), "?txn="+txn.String())
	if r.Status != "check" || r.Txn == nil || r.Txn.Id != txn || len(e.txnOut(t, txn).Splits) != 0 {
		t.Fatalf("receipt = %+v", r)
	}
	// Another amount than the charge it was added to: ask.
	other := e.txn(t, e.hh, e.card, "2026-03-11", -5000, "COSTCO WHOLESALE W999")
	if r = e.read(t, costcoTrip+"\n", "?txn="+other.String()); r.Status != "check" {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestReceiptLeavesPartsAPersonMade(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	food, home := e.cat("food.groceries"), e.cat("shopping.household")
	e.do(t, "PUT", "/api/transactions/"+txn.String()+"/splits",
		fmt.Sprintf(`{"splits":[{"amountCents":-3000,"categoryId":%q},{"amountCents":-778,"categoryId":%q}]}`, food, home), 200, nil)
	for i, q := range []string{"", "?txn=" + txn.String()} {
		r := e.read(t, costcoTrip+strings.Repeat("\n", i), q)
		if got := e.splitsByCategory(t, txn); got[food] != -3000 || got[home] != -778 {
			t.Fatalf("splits = %v", got)
		}
		var orders int
		if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM online_order`).Scan(&orders); err != nil || orders != 1 {
			t.Fatalf("%q: %d orders, %v; a refused receipt must leave none (%+v)", q, orders, err, r)
		}
	}
}

func TestRefundReceiptSplitsTheRefund(t *testing.T) {
	e := newOrderEnv(t)
	e.txn(t, e.hh, e.card, "2026-03-11", -2100, "COSTCO WHOLESALE W999") // a purchase of the same amount
	back := e.txn(t, e.hh, e.card, "2026-03-11", 2100, "COSTCO WHOLESALE W999")
	e.exec(t, `UPDATE txn SET kind = 'refund' WHERE id = $1`, back)
	r := e.read(t, "COSTCO\nREFUND\n333 PAPER TWL 20.00-G\nSUBTOTAL 20.00-\nTAX 1.00-\nTOTAL 21.00-\n2026/03/10\n", "")
	if !r.Refund || r.Status != "done" || r.Txn == nil || r.Txn.Id != back {
		t.Fatalf("receipt = %+v", r)
	}
	if got := e.splitsByCategory(t, back); got[e.cat("shopping.household")] != 2100 {
		t.Fatalf("splits = %v", got)
	}
}

func TestReceiptFilesAndHouseholds(t *testing.T) {
	e := newOrderEnv(t)
	r := e.read(t, "VIEW\n"+costcoTrip, "")
	path := "/api/receipts/" + r.Id.String()
	if rec := e.do(t, "GET", path+"/page", "", 200, nil); !r.HasPage || rec.Header().Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(rec.Body.String(), "picture") {
		t.Fatalf("page: %v %v", rec.Header(), rec.Body)
	}
	if again := e.addReceipt(t, "VIEW\n"+costcoTrip, "", http.StatusAccepted); again.Id != r.Id || again.Status != "done" {
		t.Fatalf("the same file made another receipt: %+v", again)
	}
	bad := e.read(t, "BAD", "")
	if bad.Status != "failed" || bad.Problem != "unreadable" {
		t.Fatalf("bad = %+v", bad)
	}
	if bad = e.addReceipt(t, "BAD", "", http.StatusAccepted); bad.Status != "reading" {
		t.Fatalf("a failed file is read again: %+v", bad)
	}
	var list struct{ Receipts []Receipt }
	e.do(t, "GET", "/api/receipts?open=true", "", 200, &list)
	if len(list.Receipts) != 1 || list.Receipts[0].Id != bad.Id {
		t.Fatalf("open = %+v", list)
	}

	// Another household's receipt does not exist here.
	e.exec(t, `UPDATE receipt SET household_id = $1 WHERE id = $2`, e.other.hh, r.Id)
	for _, m := range [][2]string{{"GET", path}, {"DELETE", path}, {"GET", path + "/page"}} {
		e.problem(t, m[0], m[1], "", 404, "not_found")
	}
	req := httptest.NewRequestWithContext(t.Context(), "POST", "/api/receipts", strings.NewReader("just text"))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "https://ledgerlens.test")
	for k, v := range e.a.jar {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	rec := httptest.NewRecorder()
	if e.a.h.ServeHTTP(rec, req); rec.Code != 400 {
		t.Fatalf("not a receipt: %d", rec.Code)
	}
}

// put saves a receipt as it stands, optionally for a charge.
func (e *orderEnv) put(t *testing.T, r Receipt, txn *uuid.UUID, want int) Receipt {
	t.Helper()
	body := write(r, func(_ int, it *ReceiptItem) uuid.UUID { return *it.CategoryId })
	if txn != nil {
		body = strings.Replace(body, "{", fmt.Sprintf(`{"txnId":%q,`, *txn), 1)
	}
	var out Receipt
	if want != 200 {
		e.problem(t, "PUT", "/api/receipts/"+r.Id.String(), body, want, map[int]string{409: "conflict"}[want])
		return out
	}
	e.do(t, "PUT", "/api/receipts/"+r.Id.String(), body, want, &out)
	return out
}

func (e *orderEnv) open(t *testing.T) []Receipt {
	t.Helper()
	var l struct{ Receipts []Receipt }
	e.do(t, "GET", "/api/receipts?open=true", "", 200, &l)
	return l.Receipts
}

func TestReceiptSplitAPersonUndidStaysUndone(t *testing.T) {
	for name, parts := range map[string]string{
		"removed":  `{"splits":[]}`,
		"replaced": `{"splits":[{"amountCents":-3000},{"amountCents":-778}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newOrderEnv(t)
			txn := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
			r := e.read(t, costcoTrip, "")
			if r.Txn == nil {
				t.Fatalf("receipt = %+v", r)
			}
			e.do(t, "PUT", "/api/transactions/"+txn.String()+"/splits", parts, 200, nil)
			before := len(e.txnOut(t, txn).Splits)
			e.run(t)
			if n := len(e.txnOut(t, txn).Splits); n != before {
				t.Errorf("the receipt split it again: %d parts, had %d", n, before)
			}
			if l := e.open(t); len(l) != 0 {
				t.Errorf("asked about again: %+v", l)
			}
			// Adding the receipt to the charge again is how to have it back.
			if name == "removed" {
				if x := e.addReceipt(t, costcoTrip, "?txn="+txn.String(), 202); x.Status != "check" {
					t.Fatalf("receipt = %+v", x)
				}
				if x := e.put(t, r, nil, 200); x.Txn == nil || len(e.txnOut(t, txn).Splits) != 2 {
					t.Errorf("receipt = %+v", x)
				}
			}
		})
	}
}

func TestReceiptWithAWrongDayCanBeAddedToItsCharge(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	trip := strings.Replace(costcoTrip, "2026/03/10", "2026/01/10", 1)
	r := e.read(t, trip, "")
	if r.Status != "done" || r.Txn != nil || len(r.Candidates) != 0 {
		t.Fatalf("receipt = %+v", r)
	}
	r = e.addReceipt(t, trip, "?txn="+txn.String(), 202)
	if r.Status != "check" || r.Txn == nil || r.Txn.Id != txn {
		t.Fatalf("receipt = %+v", r)
	}
	if r = e.put(t, r, nil, 200); r.Status != "done" || r.Txn == nil || len(e.txnOut(t, txn).Splits) != 2 {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestTheChosenChargeSaysWhichWayTheMoneyWent(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -500, "SHOP")
	r := e.read(t, "SHOP\nREFUND\n111 MILK 5.00\nTOTAL 5.00\n2026/03/10\n", "?txn="+txn.String())
	if !r.Refund || r.Status != "check" {
		t.Fatalf("receipt = %+v", r)
	}
	if r = e.put(t, r, nil, 200); r.Refund || r.Status != "done" || r.Txn == nil {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestReceiptReclaimsPartsItLeftBehind(t *testing.T) {
	e := newOrderEnv(t)
	txn := e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	r := e.read(t, costcoTrip, "")
	// What migrating down and up again leaves: the parts, and nothing they came from.
	e.exec(t, `DELETE FROM receipt WHERE id = $1`, r.Id)
	e.exec(t, `DELETE FROM online_order WHERE source = 'receipt'`)
	if r = e.read(t, costcoTrip, ""); r.Txn == nil || len(e.txnOut(t, txn).Splits) != 2 {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestRemovingARefundReceiptPutsTheRefundBackInReview(t *testing.T) {
	e := newOrderEnv(t)
	back := e.txn(t, e.hh, e.card, "2026-03-11", 2100, "COSTCO WHOLESALE W999")
	e.exec(t, `UPDATE txn SET kind = 'refund', review = 'unsure' WHERE id = $1`, back)
	r := e.read(t, "COSTCO\nREFUND\n333 PAPER TWL 20.00-G\nSUBTOTAL 20.00-\nTAX 1.00-\nTOTAL 21.00-\n2026/03/10\n", "")
	if e.txnOut(t, back).Review != nil {
		t.Fatal("still in review after the split")
	}
	e.do(t, "DELETE", "/api/receipts/"+r.Id.String(), "", 204, nil)
	if e.txnOut(t, back).Review == nil {
		t.Error("nobody will look at the refund again")
	}
}

func TestReceiptWorthLessThanNothingIsAskedAbout(t *testing.T) {
	e := newOrderEnv(t)
	if r := e.read(t, "SHOP\n111 MILK 5.00\n222 JEANS 9.00-\n2026/03/10\n", ""); r.Status != "check" || r.TotalCents != 0 {
		t.Fatalf("receipt = %+v", r)
	}
}

func TestReceiptDoesNotListItsShopsOtherCharges(t *testing.T) {
	e := newOrderEnv(t)
	e.txn(t, e.hh, e.card, "2026-03-01", -9999, "COSTCO WHOLESALE W999")
	e.txn(t, e.hh, e.card, "2026-03-11", -3778, "COSTCO WHOLESALE W999")
	if r := e.read(t, costcoTrip, ""); r.Txn == nil {
		t.Fatalf("receipt = %+v", r)
	}
	if l := e.charges(t, "open"); len(l) != 0 {
		t.Errorf("%d charges listed to split", len(l))
	}
}

func TestStuckReceiptIsReadAgain(t *testing.T) {
	e := newOrderEnv(t)
	jobs := func() (n int) {
		t.Helper()
		if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'receipt.read'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	r := e.addReceipt(t, costcoTrip, "", 202)
	e.addReceipt(t, costcoTrip, "", 202)
	if jobs() != 1 {
		t.Fatalf("%d jobs for a receipt being read", jobs())
	}
	e.exec(t, `UPDATE receipt SET created_at = now() - interval '1 hour' WHERE id = $1`, r.Id)
	e.addReceipt(t, costcoTrip, "", 202)
	if jobs() != 2 {
		t.Fatalf("%d jobs after it got stuck", jobs())
	}
}

func TestAReaderThatPanicsOrRunsOutOfTimeFailsTheReceipt(t *testing.T) {
	e := newOrderEnv(t)
	run := orders.NewReceiptRunner()
	run.Bind(e.a.orders)
	r := e.addReceipt(t, "PANIC", "", 202)
	if err := run.Read(t.Context(), orders.ReceiptArgs{HouseholdID: e.hh, ReceiptID: r.Id}, false); err == nil {
		t.Fatal("no error")
	}
	if r = e.receipt(t, r.Id); r.Status != "failed" {
		t.Errorf("after a panic: %s", r.Status)
	}
	r = e.addReceipt(t, costcoTrip, "", 202)
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run.Read(ended, orders.ReceiptArgs{HouseholdID: e.hh, ReceiptID: r.Id}, true); err == nil {
		t.Fatal("no error")
	}
	if r = e.receipt(t, r.Id); r.Status != "failed" {
		t.Errorf("after the time ran out: %s", r.Status)
	}
}
