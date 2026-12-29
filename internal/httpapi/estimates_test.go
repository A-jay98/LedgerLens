package httpapi

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/orders"
)

// estimator is the orders service the way the pipeline runs it, with a clock
// that makes the March receipts recent.
func (e *orderEnv) estimator() *orders.Service {
	return orders.New(orders.Config{Pool: e.a.pool, Settings: e.st, Now: func() time.Time { return time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC) }})
}

// history saves n receipts of the same trip: 20.98 of groceries and 16.80 of household goods each.
func (e *orderEnv) history(t *testing.T, n int) { e.historyFrom(t, 0, n) }

func (e *orderEnv) historyFrom(t *testing.T, from, n int) {
	t.Helper()
	for i := from; i < n; i++ {
		if r := e.read(t, costcoTrip+strings.Repeat("\n", i), ""); r.Status != "done" {
			t.Fatalf("receipt %d: %s", i, r.Status)
		}
	}
}

func (e *orderEnv) sources(t *testing.T, txn uuid.UUID) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, s := range e.txnOut(t, txn).Splits {
		out[string(s.Source)]++
	}
	return out
}

func TestTripWithoutAReceiptIsEstimatedFromThePast(t *testing.T) {
	e := newOrderEnv(t)
	e.history(t, 3)
	trip := e.txn(t, e.hh, e.card, "2026-04-05", -10001, "COSTCO WHOLESALE W999")
	other := e.txn(t, e.hh, e.card, "2026-04-05", -10001, "CORNER CAFE")
	small := e.txn(t, e.hh, e.card, "2026-04-06", -450, "COSTCO WHOLESALE W999")
	est := e.estimator()
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	food, home := e.cat("food.groceries"), e.cat("shopping.household")
	got := e.splitsByCategory(t, trip)
	// 2098 : 1680 of 3778, to the cent.
	if len(got) != 2 || got[food]+got[home] != -10001 || got[food] > -5500 || got[food] < -5600 {
		t.Fatalf("estimate = %v", got)
	}
	if s := e.sources(t, trip); s["estimate"] != 2 || len(s) != 1 {
		t.Fatalf("sources = %v", s)
	}
	if len(e.txnOut(t, other).Splits) != 0 || len(e.txnOut(t, small).Splits) != 0 {
		t.Fatal("only a big enough charge at a shop with receipts is estimated")
	}

	// Month figure: the whole trip is an estimate; the other charge is not.
	var sum EstimateSummary
	e.do(t, "GET", "/api/insights/estimates?month=2026-04", "", 200, &sum)
	if sum.EstimatedCents != 10001 || sum.SpentCents != 10001+10001+450 || sum.Charges != 1 || sum.Share < 0.48 || sum.Share > 0.50 {
		t.Fatalf("summary = %+v", sum)
	}

	// Running again changes nothing.
	before := e.splitsByCategory(t, trip)
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if again := e.splitsByCategory(t, trip); fmt.Sprint(again) != fmt.Sprint(before) {
		t.Fatalf("%v then %v", before, again)
	}

	// A person can remove it, and it stays removed.
	e.do(t, "DELETE", "/api/transactions/"+trip.String()+"/estimate", "", 204, nil)
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := len(e.txnOut(t, trip).Splits); n != 0 {
		t.Fatalf("%d parts came back", n)
	}
	e.do(t, "GET", "/api/insights/estimates?month=2026-04", "", 200, &sum)
	if sum.EstimatedCents != 0 || sum.Share != 0 {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestEstimateWaitsForEnoughHistory(t *testing.T) {
	e := newOrderEnv(t)
	e.history(t, 2)
	trip := e.txn(t, e.hh, e.card, "2026-04-05", -10001, "COSTCO WHOLESALE W999")
	est := e.estimator()
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := len(e.txnOut(t, trip).Splits); n != 0 {
		t.Fatalf("guessed from 2 receipts: %d parts", n)
	}
	// The third receipt makes it due; losing history (the lookback) takes it away again.
	e.historyFrom(t, 2, 3)
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if e.sources(t, trip)["estimate"] != 2 {
		t.Fatalf("not estimated: %v", e.sources(t, trip))
	}
	e.exec(t, `UPDATE online_order SET ordered_on = ordered_on - 400`)
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := len(e.txnOut(t, trip).Splits); n != 0 {
		t.Fatalf("estimate outlived its history: %d parts", n)
	}
}

func TestEstimateYieldsToAPersonAndToTheSwitch(t *testing.T) {
	e := newOrderEnv(t)
	e.history(t, 3)
	chosen := e.txn(t, e.hh, e.card, "2026-04-05", -10001, "COSTCO WHOLESALE W999")
	split := e.txn(t, e.hh, e.card, "2026-04-06", -9000, "COSTCO WHOLESALE W999")
	auto := e.txn(t, e.hh, e.card, "2026-04-07", -8000, "COSTCO WHOLESALE W999")
	food, home := e.cat("food.groceries"), e.cat("shopping.household")
	e.do(t, "PATCH", "/api/transactions/"+chosen.String(), fmt.Sprintf(`{"categoryId":%q}`, home), 200, nil)
	e.do(t, "PUT", "/api/transactions/"+split.String()+"/splits",
		fmt.Sprintf(`{"splits":[{"amountCents":-6000,"categoryId":%q},{"amountCents":-3000,"categoryId":%q}]}`, food, home), 200, nil)
	est := e.estimator()
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := len(e.txnOut(t, chosen).Splits); n != 0 {
		t.Errorf("a category a person chose was split: %d parts", n)
	}
	if s := e.sources(t, split); s["user"] != 2 || len(s) != 1 {
		t.Errorf("a person's parts were touched: %v", s)
	}
	if e.sources(t, auto)["estimate"] != 2 {
		t.Fatalf("the untouched charge was not estimated: %v", e.sources(t, auto))
	}

	// A person who then splits it themselves replaces the estimate, and it never returns.
	e.do(t, "PUT", "/api/transactions/"+auto.String()+"/splits",
		fmt.Sprintf(`{"splits":[{"amountCents":-8000,"categoryId":%q}]}`, food), 200, nil)
	e.do(t, "PUT", "/api/transactions/"+auto.String()+"/splits", `{"splits":[]}`, 200, nil)
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := len(e.txnOut(t, auto).Splits); n != 0 {
		t.Fatalf("%d parts came back after a person cleared them", n)
	}

	// Off removes what is left.
	other := e.txn(t, e.hh, e.card, "2026-04-08", -7000, "COSTCO WHOLESALE W999")
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if e.sources(t, other)["estimate"] != 2 {
		t.Fatal("not estimated")
	}
	if err := e.st.Set(t.Context(), "estimates.enabled", []byte("false"), nil); err != nil {
		t.Fatal(err)
	}
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := len(e.txnOut(t, other).Splits); n != 0 {
		t.Fatalf("estimates stayed after turning them off: %d parts", n)
	}
}

func TestARealReceiptReplacesTheEstimate(t *testing.T) {
	e := newOrderEnv(t)
	e.history(t, 3)
	// The same trip as costcoTrip but 1.00 dearer, charged on its own day.
	trip := e.txn(t, e.hh, e.card, "2026-03-12", -3878, "COSTCO WHOLESALE W999")
	est := e.estimator()
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if e.sources(t, trip)["estimate"] != 2 {
		t.Fatalf("not estimated: %v", e.sources(t, trip))
	}
	dearer := strings.Replace(strings.Replace(costcoTrip, "18.99", "19.99", 1), "37.78", "38.78", 1)
	dearer = strings.Replace(dearer, "SUBTOTAL 35.98", "SUBTOTAL 36.98", 1)
	if r := e.read(t, dearer, ""); r.Status != "done" || r.Txn == nil || r.Txn.Id != trip {
		t.Fatalf("receipt = %+v", r)
	}
	if s := e.sources(t, trip); s["order"] != 2 || len(s) != 1 {
		t.Fatalf("sources after the receipt = %v", s)
	}
	if err := est.RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if s := e.sources(t, trip); s["order"] != 2 || len(s) != 1 {
		t.Fatalf("sources after another pass = %v", s)
	}
}

func TestACategoryChosenAfterTheEstimateReplacesIt(t *testing.T) {
	e := newOrderEnv(t)
	e.history(t, 3)
	trip := e.txn(t, e.hh, e.card, "2026-04-05", -10001, "COSTCO WHOLESALE W999")
	if err := e.estimator().RunEstimates(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if e.sources(t, trip)["estimate"] != 2 {
		t.Fatal("not estimated")
	}
	e.do(t, "PATCH", "/api/transactions/"+trip.String(), fmt.Sprintf(`{"categoryId":%q}`, e.cat("food.groceries")), 200, nil)
	if n := len(e.txnOut(t, trip).Splits); n != 0 {
		t.Fatalf("%d estimate parts outlived the person's category", n)
	}
}
