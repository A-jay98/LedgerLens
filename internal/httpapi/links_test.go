package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/categorise"
	"github.com/a-jay98/ledgerlens/internal/links"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// linkEnv is a txnEnv with a savings account and the real link and categorise steps.
type linkEnv struct {
	*txnEnv
	sav uuid.UUID
	run func(t *testing.T)
}

func newLinkEnv(t *testing.T) *linkEnv {
	t.Helper()
	e := &linkEnv{txnEnv: newTxnEnv(t)}
	e.sav = e.account(t, e.hh, "Savings", "savings", e.me)
	st, err := settings.NewStore(e.a.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	cat := categorise.New(categorise.Config{Pool: e.a.pool, Settings: st})
	ln := links.New(links.Config{Pool: e.a.pool, Settings: st, Categorise: cat.Run})
	e.run = func(t *testing.T) {
		t.Helper()
		if err := cat.Run(t.Context(), e.hh); err != nil {
			t.Fatal(err)
		}
		if err := ln.Run(t.Context(), e.hh); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e *linkEnv) get(t *testing.T, id uuid.UUID) Txn {
	t.Helper()
	var x Txn
	e.do(t, "GET", "/api/transactions/"+id.String(), "", 200, &x)
	return x
}

// spending is what the household spent in 2026-03 as the totals see it, and
// income what came in.
func (e *linkEnv) totals(t *testing.T) (spent, income int64) {
	t.Helper()
	err := e.a.pool.QueryRow(t.Context(), `
		SELECT COALESCE(-sum(amount_cents) FILTER (WHERE flow = 'out'), 0)::bigint,
		       COALESCE(sum(amount_cents) FILTER (WHERE flow = 'in'), 0)::bigint
		FROM txn_part WHERE household_id = $1`, e.hh).Scan(&spent, &income)
	if err != nil {
		t.Fatal(err)
	}
	return spent, income
}

func (e *linkEnv) linkCount(t *testing.T, status string) int {
	t.Helper()
	var n int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM txn_link WHERE household_id = $1 AND status = $2`, e.hh, status).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTransferLinksAutomaticallyAndTotalsDropIt(t *testing.T) {
	e := newLinkEnv(t)
	out := e.txn(t, e.hh, e.cheq, "2026-03-03", -50000, "ONLINE BANKING TRANSFER")
	in := e.txn(t, e.hh, e.sav, "2026-03-04", 50000, "TRANSFER IN")
	e.run(t)
	if spent, income := e.totals(t); spent != 0 || income != 0 {
		t.Fatalf("a transfer must vanish from totals: spent %d income %d", spent, income)
	}
	for _, id := range []uuid.UUID{out, in} {
		x := e.get(t, id)
		if x.Kind != "transfer" || len(x.Links) != 1 || x.Links[0].Status != "auto" {
			t.Fatalf("%+v", x)
		}
	}
	// A second pass changes nothing.
	e.run(t)
	if n := e.linkCount(t, "auto"); n != 1 {
		t.Fatalf("%d auto links after a re-run", n)
	}
}

func TestIdenticalTransfersOnOneDayAreSuggestedThenDecided(t *testing.T) {
	e := newLinkEnv(t)
	o1 := e.txn(t, e.hh, e.cheq, "2026-03-03", -50000, "TRANSFER OUT A")
	o2 := e.txn(t, e.hh, e.cheq, "2026-03-03", -50000, "TRANSFER OUT B")
	i1 := e.txn(t, e.hh, e.sav, "2026-03-03", 50000, "TRANSFER IN A")
	_ = e.txn(t, e.hh, e.sav, "2026-03-03", 50000, "TRANSFER IN B")
	e.run(t)
	if n := e.linkCount(t, "auto"); n != 0 {
		t.Fatalf("ambiguous transfers were linked: %d", n)
	}
	if n := e.linkCount(t, "suggested"); n != 4 {
		t.Fatalf("%d suggestions", n)
	}
	x := e.get(t, i1)
	if x.Kind == "transfer" || len(x.Links) != 2 {
		t.Fatalf("suggestions must not change the kind: %+v", x)
	}
	var link TxnLink
	for _, l := range x.Links {
		if l.TxnId == o1 {
			link = l
		}
	}
	e.do(t, "PUT", "/api/links/"+link.Id.String(), `{"status":"confirmed"}`, 204, nil)
	if x = e.get(t, i1); x.Kind != "transfer" || len(x.Links) != 1 || x.Links[0].Status != "confirmed" {
		t.Fatalf("confirming keeps one link and sets the kind: %+v", x)
	}
	// o2 now has one candidate left (the other income): the rival suggestions on o1 and i1 are gone.
	if y := e.get(t, o2); y.Kind == "transfer" {
		t.Fatalf("o2 must stay untouched until decided: %+v", y)
	}
	e.run(t)
	if n := e.linkCount(t, "auto"); n != 1 {
		t.Fatalf("o2 and the other income now form a unique pair: %d auto", n)
	}
	// Reject it: both go back to normal and the pair is not proposed again.
	var auto uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `SELECT id FROM txn_link WHERE status = 'auto'`).Scan(&auto); err != nil {
		t.Fatal(err)
	}
	e.do(t, "PUT", "/api/links/"+auto.String(), `{"status":"rejected"}`, 204, nil)
	e.run(t)
	if n := e.linkCount(t, "auto"); n != 0 {
		t.Fatalf("rejected pair came back: %d", n)
	}
	if y := e.get(t, o2); y.Kind != "spend" || len(y.Links) != 0 {
		t.Fatalf("a rejected link must free the transaction: %+v", y)
	}
}

func TestCardPaymentUsesTheCreditSideAndLeavesSpendingAlone(t *testing.T) {
	e := newLinkEnv(t)
	e.exec(t, `INSERT INTO rule (id, household_id, source, priority, match_type, pattern, set_kind)
		VALUES ($1, $2, 'user', 1, 'contains', 'CARD PAYMENT', 'card_payment')`, uuid.New(), e.hh)
	groceries := e.txn(t, e.hh, e.card, "2026-03-02", -12000, "GROCER ONE")
	pay := e.txn(t, e.hh, e.cheq, "2026-03-10", -12000, "CARD PAYMENT")
	credit := e.txn(t, e.hh, e.card, "2026-03-11", 12000, "PAYMENT RECEIVED")
	e.run(t)
	if spent, income := e.totals(t); spent != 12000 || income != 0 {
		t.Fatalf("only the groceries count as spending: %d %d", spent, income)
	}
	if x := e.get(t, credit); x.Kind != "card_payment" || len(x.Links) != 1 || x.Links[0].TxnId != pay {
		t.Fatalf("%+v", x)
	}
	if x := e.get(t, groceries); x.Kind != "spend" {
		t.Fatalf("%+v", x)
	}
}

func TestRefundFollowsItsPurchase(t *testing.T) {
	e := newLinkEnv(t)
	dining := e.cat("food.dining_out")
	p := e.txn(t, e.hh, e.card, "2026-03-02", -4599, "SHOPCO 123")
	r := e.txn(t, e.hh, e.card, "2026-03-20", 4599, "SHOPCO 456")
	e.run(t)
	if x := e.get(t, r); x.Review == nil {
		t.Fatalf("a refund of an uncategorised purchase still waits in Review: %+v", x)
	}
	e.do(t, "PATCH", "/api/transactions/"+p.String(), fmt.Sprintf(`{"categoryId":"%s"}`, dining), 200, nil)
	e.run(t)
	x := e.get(t, r)
	if x.Kind != "refund" || x.CategoryId == nil || *x.CategoryId != dining || *x.CategorySource != "link" || x.Review != nil {
		t.Fatalf("%+v", x)
	}
	if spent, _ := e.totals(t); spent != 0 {
		t.Fatalf("refund must net the purchase: %d", spent)
	}
	// What the user sets on the refund wins.
	groceries := e.cat("food.groceries")
	e.do(t, "PATCH", "/api/transactions/"+r.String(), fmt.Sprintf(`{"categoryId":"%s"}`, groceries), 200, nil)
	e.run(t)
	if x = e.get(t, r); *x.CategoryId != groceries || *x.CategorySource != "user" {
		t.Fatalf("%+v", x)
	}
}

func TestRejectedRefundGoesBackToReview(t *testing.T) {
	e := newLinkEnv(t)
	e.txn(t, e.hh, e.card, "2026-03-02", -4599, "SHOPCO 123")
	r := e.txn(t, e.hh, e.card, "2026-03-20", 4599, "SHOPCO 456")
	e.run(t)
	x := e.get(t, r)
	if len(x.Links) != 1 || x.Links[0].Status != "auto" {
		t.Fatalf("%+v", x)
	}
	e.do(t, "PUT", "/api/links/"+x.Links[0].Id.String(), `{"status":"rejected"}`, 204, nil)
	y := e.get(t, r)
	if len(y.Links) != 0 || y.Review == nil {
		t.Fatalf("%+v", y)
	}
	e.run(t)
	if y = e.get(t, r); len(y.Links) != 0 {
		t.Fatalf("%+v", y)
	}
}

func TestManualLinkValidationAndHouseholdScoping(t *testing.T) {
	e := newLinkEnv(t)
	p := e.txn(t, e.hh, e.card, "2026-03-02", -10000, "SHOPCO")
	r := e.txn(t, e.hh, e.card, "2026-03-20", 2500, "GIFT CREDIT")
	body := func(kind string, from, to uuid.UUID) string {
		return fmt.Sprintf(`{"kind":"%s","fromId":"%s","toId":"%s"}`, kind, from, to)
	}
	e.problem(t, "POST", "/api/links", body("refund", p, r), http.StatusBadRequest, "invalid_value")
	e.problem(t, "POST", "/api/links", body("refund", r, r), http.StatusBadRequest, "invalid_value")
	e.problem(t, "POST", "/api/links", body("transfer", r, p), http.StatusBadRequest, "invalid_value")
	e.problem(t, "POST", "/api/links", body("refund", r, uuid.New()), http.StatusNotFound, "not_found")

	// A transaction of another household is not found.
	foreign := e.txn(t, e.other.hh, e.other.account, "2026-03-01", -10000, "SHOPCO")
	e.problem(t, "POST", "/api/links", body("refund", r, foreign), http.StatusNotFound, "not_found")

	var x Txn
	e.do(t, "POST", "/api/links", body("refund", r, p), 201, &x)
	if x.Id != r || x.Kind != "refund" || len(x.Links) != 1 || x.Links[0].Status != "confirmed" {
		t.Fatalf("%+v", x)
	}
	// The refund is taken.
	r2 := e.txn(t, e.hh, e.card, "2026-03-21", 2500, "GIFT CREDIT 2")
	e.problem(t, "POST", "/api/links", body("refund", r, p), http.StatusConflict, "conflict")
	e.do(t, "POST", "/api/links", body("refund", r2, p), 201, nil)
	// A third refund would exceed the purchase.
	r3 := e.txn(t, e.hh, e.card, "2026-03-22", 6000, "GIFT CREDIT 3")
	e.problem(t, "POST", "/api/links", body("refund", r3, p), http.StatusConflict, "conflict")

	// Deciding a foreign link is not found.
	var foreignLink uuid.UUID
	fp := e.txn(t, e.other.hh, e.other.account, "2026-03-05", -700, "SHOPX")
	fr := e.txn(t, e.other.hh, e.other.account, "2026-03-06", 700, "SHOPX")
	foreignLink = uuid.New()
	e.exec(t, `INSERT INTO txn_link (id, household_id, from_txn, to_txn, kind, status) VALUES ($1, $2, $3, $4, 'refund', 'suggested')`, foreignLink, e.other.hh, fr, fp)
	e.problem(t, "PUT", "/api/links/"+foreignLink.String(), `{"status":"confirmed"}`, http.StatusNotFound, "not_found")
}

func TestStepNeverTouchesAnotherHousehold(t *testing.T) {
	e := newLinkEnv(t)
	e.txn(t, e.other.hh, e.other.account, "2026-03-05", -700, "SHOPX")
	e.txn(t, e.other.hh, e.other.account, "2026-03-06", 700, "SHOPX")
	e.run(t)
	var n int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM txn_link`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("links appeared for a household that was not run: %d", n)
	}
}
