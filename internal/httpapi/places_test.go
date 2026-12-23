package httpapi

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/recurring"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

type placesBody struct {
	Places []Place `json:"places"`
}

func (e *txnEnv) merchantOf(t *testing.T, txn uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `SELECT merchant_id FROM txn WHERE id = $1`, txn).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *txnEnv) name(t *testing.T, merchant uuid.UUID, body string, want int) Place {
	t.Helper()
	var p Place
	e.do(t, "PATCH", "/api/places/"+merchant.String(), body, want, &p)
	return p
}

func TestNamingAPlaceKeepsItOutOfTheLLMAndLeavesNoNameInAudit(t *testing.T) {
	e := newTxnEnv(t)
	dining := e.cat("food.dining_out")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "SQ *XK77 LTD TORONTO")
	e.txn(t, e.hh, e.card, "2026-03-09", -1500, "SQ *XK77 LTD TORONTO")
	m := e.merchantOf(t, a)

	var list placesBody
	e.do(t, "GET", "/api/places", "", 200, &list)
	if len(list.Places) != 1 || list.Places[0].Named || list.Places[0].TxnCount != 2 || list.Places[0].SpentCents != 2500 ||
		!strings.Contains(list.Places[0].Sample, "XK77") {
		t.Fatalf("unnamed list = %+v", list)
	}

	p := e.name(t, m, fmt.Sprintf(`{"name":"  Joe's   Coffee ","categoryId":"%s"}`, dining), 200)
	if p.Name != "Joe's Coffee" || !p.Named || p.Id != m || p.CategoryId != nil && *p.CategoryId != dining {
		// The category lands on transactions through the pipeline; the rule exists now.
		t.Fatalf("named = %+v", p)
	}
	if e.userRules(t) != 1 {
		t.Fatalf("expected one user rule, got %d", e.userRules(t))
	}
	if e.pipelineJobs(t) == 0 {
		t.Fatal("naming did not queue the pipeline")
	}
	e.categorise(t)
	var x Txn
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, &x)
	if x.Merchant != "Joe's Coffee" || x.CategoryId == nil || *x.CategoryId != dining {
		t.Fatalf("txn after naming = %+v", x)
	}

	// Not unnamed any more, and never a candidate for the LLM.
	e.do(t, "GET", "/api/places", "", 200, fresh(&list))
	if len(list.Places) != 0 {
		t.Fatalf("still listed as unnamed: %+v", list)
	}
	e.do(t, "GET", "/api/places?filter=named", "", 200, fresh(&list))
	if len(list.Places) != 1 {
		t.Fatalf("named list = %+v", list)
	}
	pending, err := dbq.New(e.a.pool).LlmPendingMerchants(t.Context(), dbq.LlmPendingMerchantsParams{HouseholdID: e.hh, SkipPattern: "^$", MaxRows: 50})
	if err != nil || len(pending) != 0 {
		t.Fatalf("LLM candidates = %v (%v)", pending, err)
	}
	var leaked int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE after::text ILIKE '%joe%' OR before::text ILIKE '%joe%'`).Scan(&leaked); err != nil || leaked != 0 {
		t.Fatalf("a typed name reached the audit trail (%d, %v)", leaked, err)
	}
}

func TestNamePlaceValidationAndScoping(t *testing.T) {
	e := newTxnEnv(t)
	m := e.merchantOf(t, e.txn(t, e.hh, e.card, "2026-03-03", -1000, "CORNER CAFE #1"))
	for _, body := range []string{
		`{"name":""}`, `{"name":"   "}`, fmt.Sprintf(`{"name":"%s"}`, strings.Repeat("x", 81)),
		fmt.Sprintf(`{"name":"Ok","categoryId":"%s"}`, uuid.New()), `{"name":"Ok","extra":1}`,
		`{"name":"Bad\u0007name"}`,
	} {
		e.name(t, m, body, 400)
	}
	e.name(t, uuid.New(), `{"name":"Ok"}`, 404)
	// Another household's merchant is not found, and its places are not listed.
	var foreign uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, 'FOREIGN', 'Foreign') RETURNING id`,
		uuid.New(), e.other.hh).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	e.name(t, foreign, `{"name":"Mine now"}`, 404)
	var list placesBody
	e.do(t, "GET", "/api/places?filter=all", "", 200, &list)
	if len(list.Places) != 1 {
		t.Fatalf("places = %+v", list)
	}
	e.do(t, "GET", "/api/places?filter=bogus", "", 400, nil)
}

func TestSameNameGroupsDescriptors(t *testing.T) {
	e := newTxnEnv(t)
	dining, coffee := e.cat("food.dining_out"), e.cat("food.coffee")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "JOES COFFEE #12 TORONTO ON")
	b := e.txn(t, e.hh, e.card, "2026-03-09", -1500, "SQ *JOES DOWNTOWN")
	ma, mb := e.merchantOf(t, a), e.merchantOf(t, b)
	if ma == mb {
		t.Fatal("setup: expected two merchants")
	}
	e.name(t, ma, fmt.Sprintf(`{"name":"Joe's Coffee","categoryId":"%s"}`, coffee), 200)
	// A rule on the second descriptor, which the first one's rule must outrank after the merge.
	e.do(t, "PATCH", "/api/transactions/"+b.String(), fmt.Sprintf(`{"categoryId":"%s","rule":{"category":true}}`, dining), 200, nil)

	p := e.name(t, mb, `{"name":"joe's coffee"}`, 200)
	if p.Name != "Joe's Coffee" {
		t.Fatalf("merge renamed the kept place: %q", p.Name)
	}
	if p.Id != ma || p.TxnCount != 2 || p.AliasCount != 1 || p.SpentCents != 2500 {
		t.Fatalf("merged = %+v", p)
	}
	if e.merchantOf(t, a) != ma || e.merchantOf(t, b) != ma {
		t.Fatal("transactions did not follow the kept merchant")
	}
	var n int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM merchant WHERE id = $1`, mb).Scan(&n); err != nil || n != 0 {
		t.Fatalf("folded merchant remains (%d, %v)", n, err)
	}
	// One plain user rule is left for the kept merchant: the second was dropped, not duplicated.
	var rules int
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM rule WHERE household_id = $1 AND match_type = 'merchant'`, e.hh).Scan(&rules); err != nil || rules != 1 {
		t.Fatalf("merchant rules = %d (%v)", rules, err)
	}
	var list placesBody
	e.do(t, "GET", "/api/places?filter=all", "", 200, &list)
	if len(list.Places) != 1 {
		t.Fatalf("places = %+v", list)
	}
	// Re-running the pipeline keeps what the user set on the transaction.
	e.categorise(t)
	var x Txn
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, &x)
	if x.CategoryId == nil || *x.CategoryId != dining || *x.CategorySource != "user" {
		t.Fatalf("user's choice lost: %+v", x)
	}
}

func TestGroupedDescriptorsFormOneRecurringSeries(t *testing.T) {
	e := newTxnEnv(t)
	// Monthly, the descriptor alternating: neither half repeats monthly alone.
	var first, second uuid.UUID
	for i, day := range []string{"2025-11-05", "2025-12-05", "2026-01-05", "2026-02-05", "2026-03-05", "2026-04-05"} {
		desc := "STREAMCO PLUS"
		if i%2 == 1 {
			desc = "STREAMCO ONLINE"
		}
		id := e.txn(t, e.hh, e.card, day, -1599, desc)
		switch i {
		case 0:
			first = e.merchantOf(t, id)
		case 1:
			second = e.merchantOf(t, id)
		}
	}
	st, err := settings.NewStore(e.a.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec := recurring.New(recurring.Config{Pool: e.a.pool, Settings: st, Now: func() time.Time { return time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC) }})
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := e.a.pool.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := rec.Run(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM recurring_series WHERE household_id = $1 AND cadence = 'monthly'`, e.hh); n != 0 {
		t.Fatalf("setup: %d monthly series before grouping", n)
	}
	e.name(t, first, `{"name":"StreamCo"}`, 200)
	e.name(t, second, `{"name":"StreamCo"}`, 200)
	if err := rec.Run(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if n := count(`SELECT count(*) FROM recurring_series WHERE household_id = $1 AND cadence = 'monthly' AND merchant_id = $2 AND occurrences = 6`, e.hh, first); n != 1 {
		t.Fatalf("grouped history did not become one monthly series (%d)", n)
	}
	if n := count(`SELECT count(*) FROM recurring_series WHERE household_id = $1`, e.hh); n != 1 {
		t.Fatalf("%d series, want 1", n)
	}
}

func TestRefundLinksAcrossGroupedDescriptors(t *testing.T) {
	e := newLinkEnv(t)
	dining := e.cat("food.dining_out")
	p := e.txn(t, e.hh, e.card, "2026-03-02", -4599, "SHOPCO ONLINE")
	r := e.txn(t, e.hh, e.card, "2026-03-20", 4599, "SHOPCO STORE")
	e.do(t, "PATCH", "/api/transactions/"+p.String(), fmt.Sprintf(`{"categoryId":"%s"}`, dining), 200, nil)
	e.run(t)
	if x := e.get(t, r); x.Kind == "refund" && len(x.Links) > 0 {
		t.Fatalf("setup: linked before grouping: %+v", x)
	}
	e.name(t, e.merchantOf(t, p), `{"name":"ShopCo"}`, 200)
	e.name(t, e.merchantOf(t, r), `{"name":"ShopCo"}`, 200)
	e.run(t)
	x := e.get(t, r)
	if x.Kind != "refund" || len(x.Links) != 1 || x.CategoryId == nil || *x.CategoryId != dining {
		t.Fatalf("refund after grouping: %+v", x)
	}
	if spent, _ := e.totals(t); spent != 0 {
		t.Fatalf("refund must net the purchase: %d", spent)
	}
}

func TestAliasChainsFollowTheKeptPlace(t *testing.T) {
	e := newTxnEnv(t)
	a := e.merchantOf(t, e.txn(t, e.hh, e.card, "2026-03-01", -100, "ALPHA CAFE"))
	b := e.merchantOf(t, e.txn(t, e.hh, e.card, "2026-03-02", -200, "BETA CAFE"))
	c := e.merchantOf(t, e.txn(t, e.hh, e.card, "2026-03-03", -300, "GAMMA CAFE"))
	e.name(t, b, `{"name":"Cafe"}`, 200)
	e.name(t, a, `{"name":"cafe"}`, 200) // a folds into b
	p := e.name(t, c, `{"name":"Cafe"}`, 200)
	if p.Id != b || p.TxnCount != 3 || p.AliasCount != 2 {
		t.Fatalf("chain: %+v", p)
	}
	// The same name on the kept place is a plain rename, not a merge into itself.
	if p := e.name(t, b, `{"name":"CAFE"}`, 200); p.Id != b || p.AliasCount != 2 || p.Name != "CAFE" {
		t.Fatalf("self rename: %+v", p)
	}
}

func TestMergingPlacesKeepsWhatTheUserDecidedAboutASeries(t *testing.T) {
	e := newLinkEnv(t)
	var a, b uuid.UUID
	for _, day := range []string{"2026-01-05", "2026-02-05", "2026-03-05", "2026-04-05"} {
		a = e.merchantOf(t, e.txn(t, e.hh, e.card, day, -1599, "STREAMCO PLUS"))
	}
	// The kept place has a series of its own for the same bill, which ended earlier.
	for _, day := range []string{"2025-10-15", "2025-11-15", "2025-12-15", "2026-01-15"} {
		b = e.merchantOf(t, e.txn(t, e.hh, e.card, day, -1599, "STREAMCO ONLINE"))
	}
	st, err := settings.NewStore(e.a.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	rec := recurring.New(recurring.Config{Pool: e.a.pool, Settings: st, Now: func() time.Time { return time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC) }})
	if err := rec.Run(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	e.exec(t, `UPDATE recurring_series SET status = 'dismissed' WHERE merchant_id = $1`, a)
	e.exec(t, `UPDATE recurring_series SET status = 'ended' WHERE merchant_id = $1`, b)
	e.name(t, b, `{"name":"StreamCo"}`, 200)
	e.name(t, a, `{"name":"StreamCo"}`, 200)
	var status string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT status FROM recurring_series WHERE household_id = $1 AND merchant_id = $2`, e.hh, b).Scan(&status); err != nil || status != "dismissed" {
		t.Fatalf("the dismissed series must survive the merge on the kept place: %q %v", status, err)
	}
	if err := rec.Run(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if err := e.a.pool.QueryRow(t.Context(), `SELECT status FROM recurring_series WHERE household_id = $1 AND merchant_id = $2`, e.hh, b).Scan(&status); err != nil || status != "dismissed" {
		t.Fatalf("the next pipeline run must keep it dismissed: %q %v", status, err)
	}
}

func TestRuleOnAFoldedDescriptorFollowsTheKeptPlace(t *testing.T) {
	e := newTxnEnv(t)
	coffee := e.cat("food.coffee")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "JOES COFFEE #12 TORONTO ON")
	b := e.txn(t, e.hh, e.card, "2026-03-09", -1500, "SQ *JOES DOWNTOWN")
	ma, mb := e.merchantOf(t, a), e.merchantOf(t, b)
	e.name(t, ma, `{"name":"Joe's Coffee"}`, 200)
	e.name(t, mb, `{"name":"Joe's Coffee"}`, 200)
	var folded string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT key FROM merchant_alias WHERE merchant_id = $1`, ma).Scan(&folded); err != nil {
		t.Fatal(err)
	}
	e.do(t, "POST", "/api/rules", fmt.Sprintf(`{"matchType":"merchant","pattern":%q,"categoryId":"%s"}`, folded, coffee), 201, nil)
	var pat string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT r.pattern FROM rule r WHERE r.household_id = $1 AND r.match_type = 'merchant' AND r.pattern = (SELECT key FROM merchant WHERE id = $2)`, e.hh, ma).Scan(&pat); err != nil {
		t.Fatalf("rule not on the kept key: %v", err)
	}
}
