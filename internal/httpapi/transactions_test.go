package httpapi

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/categorise"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// txnEnv is a household with a chequing account, a card and some transactions.
type txnEnv struct {
	*setupEnv
	cheq, card uuid.UUID
	imp        map[uuid.UUID]uuid.UUID
	n          int
	cat        func(key string) uuid.UUID
}

func newTxnEnv(t *testing.T) *txnEnv {
	t.Helper()
	e := &txnEnv{setupEnv: newSetupEnv(t), imp: map[uuid.UUID]uuid.UUID{}}
	e.cheq = e.account(t, e.hh, "Chequing", "chequing", e.me)
	e.card = e.account(t, e.hh, "Card", "credit", e.me)
	e.cat = func(key string) uuid.UUID {
		var id uuid.UUID
		if err := e.a.pool.QueryRow(t.Context(), `SELECT id FROM category WHERE household_id = $1 AND key = $2`, e.hh, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	return e
}

func (e *txnEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.a.pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *txnEnv) account(t *testing.T, hh uuid.UUID, name, kind string, holder uuid.UUID) uuid.UUID {
	t.Helper()
	id, file, imp := uuid.New(), uuid.New(), uuid.New()
	e.exec(t, `INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, $3, $4)`, id, hh, name, kind)
	e.exec(t, `INSERT INTO account_holder (account_id, person_id, role) VALUES ($1, $2, 'primary')`, id, holder)
	e.exec(t, `INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'text/plain', 1, 'web')`, file, hh, fmt.Sprintf("%064x", id.ID()))
	e.exec(t, `INSERT INTO import (id, household_id, file_id, account_id) VALUES ($1, $2, $3, $4)`, imp, hh, file, id)
	e.imp[id] = imp
	return id
}

// txn inserts one transaction on a day of 2026-03 (or the given date).
func (e *txnEnv) txn(t *testing.T, hh, account uuid.UUID, day string, cents int64, desc string) uuid.UUID {
	t.Helper()
	key, display := ledger.NormaliseMerchant(desc)
	var merchant uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, $3, $4)
		ON CONFLICT (household_id, key) DO UPDATE SET key = EXCLUDED.key RETURNING id`, uuid.New(), hh, key, display).Scan(&merchant); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.imp[account]; !ok {
		file, imp := uuid.New(), uuid.New()
		e.exec(t, `INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'text/plain', 1, 'web')`, file, hh, fmt.Sprintf("%064x", account.ID()))
		e.exec(t, `INSERT INTO import (id, household_id, file_id, account_id) VALUES ($1, $2, $3, $4)`, imp, hh, file, account)
		e.imp[account] = imp
	}
	e.n++
	id := uuid.New()
	kind := "spend"
	if cents > 0 {
		kind = "income"
	}
	e.exec(t, `INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, id, hh, account, e.imp[account], fmt.Sprint(id), day, cents, desc, merchant, kind)
	return id
}

func (e *txnEnv) categorise(t *testing.T) {
	t.Helper()
	st, err := settings.NewStore(e.a.pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := categorise.New(categorise.Config{Pool: e.a.pool, Settings: st}).Run(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
}

func (e *txnEnv) list(t *testing.T, query string) TxnPage {
	t.Helper()
	var p TxnPage
	e.do(t, "GET", "/api/transactions?"+query, "", 200, &p)
	return p
}

func ids(p TxnPage) []uuid.UUID {
	out := make([]uuid.UUID, len(p.Transactions))
	for i, x := range p.Transactions {
		out[i] = x.Id
	}
	return out
}

func contains(p TxnPage, id uuid.UUID) bool {
	for _, x := range ids(p) {
		if x == id {
			return true
		}
	}
	return false
}

func TestListPagesNewestFirstWithoutGapsOrRepeats(t *testing.T) {
	e := newTxnEnv(t)
	for i := range 23 {
		// Several share a day, so the id tiebreak matters.
		e.txn(t, e.hh, e.card, fmt.Sprintf("2026-03-%02d", 1+i/4), int64(-100*(i+1)), fmt.Sprintf("SHOP %d", i))
	}
	e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "THEIR SHOP")

	seen := map[uuid.UUID]bool{}
	cursor := ""
	var total int64
	pages := 0
	var last time.Time
	for {
		p := e.list(t, "limit=5&cursor="+url.QueryEscape(cursor))
		pages++
		if p.Count != 23 || p.SumCents != -100*(23*24/2) {
			t.Fatalf("count %d sum %d", p.Count, p.SumCents)
		}
		for _, x := range p.Transactions {
			if seen[x.Id] {
				t.Fatalf("repeat %s", x.Id)
			}
			seen[x.Id] = true
			total += x.AmountCents
			if !last.IsZero() && x.PostedOn.After(last) {
				t.Fatalf("not newest first: %s after %s", x.PostedOn, last)
			}
			last = x.PostedOn.Time
			if x.Splits == nil || x.Links == nil {
				t.Fatal("splits and links must be arrays")
			}
		}
		if p.NextCursor == nil {
			break
		}
		cursor = *p.NextCursor
	}
	if len(seen) != 23 || pages != 5 || total != -100*(23*24/2) {
		t.Fatalf("%d seen in %d pages, total %d", len(seen), pages, total)
	}
	e.problem(t, "GET", "/api/transactions?cursor=garbage", "", 400, "invalid_value")
}

func TestListSumLeavesOutMoneyBetweenOwnAccounts(t *testing.T) {
	e := newTxnEnv(t)
	e.txn(t, e.hh, e.card, "2026-03-03", -1000, "GROCERY MART")
	pay := e.txn(t, e.hh, e.card, "2026-03-05", 5000, "PAYMENT THANK YOU")
	e.exec(t, `UPDATE txn SET kind = 'card_payment' WHERE id = $1`, pay)
	if p := e.list(t, ""); p.Count != 2 || p.SumCents != -1000 {
		t.Fatalf("all kinds: count %d sum %d, want 2 and -1000", p.Count, p.SumCents)
	}
	if p := e.list(t, "kind=card_payment"); p.Count != 1 || p.SumCents != 5000 {
		t.Fatalf("card payments: count %d sum %d, want 1 and 5000", p.Count, p.SumCents)
	}
}

func TestListFilters(t *testing.T) {
	e := newTxnEnv(t)
	groceries, food := e.cat("food.groceries"), e.cat("food")
	dining := e.cat("food.dining_out")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "GROCERY MART")
	b := e.txn(t, e.hh, e.card, "2026-03-10", -2000, "DINER")
	c := e.txn(t, e.hh, e.cheq, "2026-04-02", -3000, "100% LEGIT_STORE")
	d := e.txn(t, e.hh, e.cheq, "2026-04-20", 50000, "ACME PAYROLL")
	split := e.txn(t, e.hh, e.card, "2026-04-21", -4000, "BIG BOX")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "GROCERY MART")
	e.exec(t, `UPDATE txn SET category_id = $2, category_source = 'user', person_id = $3 WHERE id = $1`, a, groceries, e.me)
	e.exec(t, `UPDATE txn SET category_id = $2, category_source = 'user', review = 'unsure' WHERE id = $1`, b, dining)
	e.exec(t, `UPDATE txn SET kind = 'transfer' WHERE id = $1`, d)
	e.exec(t, `INSERT INTO txn_split (id, txn_id, amount_cents, category_id, person_id, source) VALUES ($1, $2, -1000, $3, NULL, 'user'), ($4, $2, -3000, NULL, $5, 'user')`,
		uuid.New(), split, dining, uuid.New(), e.me)

	check := func(name, query string, in []uuid.UUID, out ...uuid.UUID) {
		t.Helper()
		p := e.list(t, query)
		for _, x := range in {
			if !contains(p, x) {
				t.Errorf("%s: missing %s in %v", name, x, ids(p))
			}
		}
		for _, x := range out {
			if contains(p, x) {
				t.Errorf("%s: unexpected %s", name, x)
			}
		}
		if len(p.Transactions) != len(in) || p.Count != len(in) {
			t.Errorf("%s: %d listed, count %d, want %d", name, len(p.Transactions), p.Count, len(in))
		}
		if contains(p, theirs) {
			t.Errorf("%s: saw the other household", name)
		}
	}
	check("month", "month=2026-03", []uuid.UUID{a, b}, c, d, split)
	check("from/to", "from=2026-03-10&to=2026-04-02", []uuid.UUID{b, c}, a, d)
	check("month and range", "month=2026-04&to=2026-04-02", []uuid.UUID{c}, a, b)
	check("account", "accountId="+e.cheq.String(), []uuid.UUID{c, d}, a)
	check("other household's account", "accountId="+e.other.account.String(), nil, a, b, c)
	check("category", "categoryId="+groceries.String(), []uuid.UUID{a}, b)
	check("category includes descendants", "categoryId="+food.String(), []uuid.UUID{a, b, split}, c)
	check("split category counts", "categoryId="+dining.String(), []uuid.UUID{b, split}, a)
	check("person", "personId="+e.me.String(), []uuid.UUID{a, split}, b, c)
	check("kind", "kind=transfer", []uuid.UUID{d}, a)
	check("review", "review=true", []uuid.UUID{b}, a)
	check("uncategorised", "uncategorised=true", []uuid.UUID{c, split}, a, b, d) // transfers need no category; a split with an open part counts
	check("text in merchant", "q=grocery", []uuid.UUID{a}, b)
	check("text in descriptor, case-insensitive", "q=BIG%20bOx", []uuid.UUID{split}, a)
	// LIKE wildcards are literal.
	check("percent is literal", "q="+url.QueryEscape("100%"), []uuid.UUID{c})
	check("underscore is literal", "q="+url.QueryEscape("LEG_T"), nil, c)
	check("no match", "q=zzz", nil)

	var m struct{ Merchant string }
	var one Txn
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, &one)
	_ = m
	check("merchant", "merchantId="+one.MerchantId.String(), []uuid.UUID{a}, b)

	e.problem(t, "GET", "/api/transactions?categoryId="+e.other.category.String(), "", 400, "invalid_value")
	e.problem(t, "GET", "/api/transactions?month=2026-13", "", 400, "bad_request")
}

func TestGetTransactionShowsSplitsLinksAndSuggestion(t *testing.T) {
	e := newTxnEnv(t)
	dining := e.cat("food.dining_out")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "DINER")
	b := e.txn(t, e.hh, e.card, "2026-03-09", 1000, "DINER")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "THEIR SHOP")
	e.exec(t, `UPDATE merchant SET suggested_category_id = $2, suggested_confidence = 0.7, suggested_at = now() WHERE household_id = $1 AND key = 'DINER'`, e.hh, dining)
	e.exec(t, `INSERT INTO txn_link (id, household_id, from_txn, to_txn, kind, status) VALUES ($1, $2, $3, $4, 'refund', 'auto')`, uuid.New(), e.hh, b, a)

	var x Txn
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.SuggestedCategoryId == nil || *x.SuggestedCategoryId != dining || x.SuggestedConfidence == nil || *x.SuggestedConfidence < 0.69 {
		t.Fatalf("suggestion: %+v", x)
	}
	if len(x.Links) != 1 || x.Links[0].TxnId != b || x.Links[0].Kind != LinkKindRefund || x.Links[0].AmountCents != 1000 || x.Links[0].Status != LinkStatusAuto {
		t.Fatalf("links from the original: %+v", x.Links)
	}
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, fresh(&x))
	if len(x.Links) != 1 || x.Links[0].TxnId != a {
		t.Fatalf("links from the refund: %+v", x.Links)
	}
	e.problem(t, "GET", "/api/transactions/"+theirs.String(), "", 404, "not_found")
	e.problem(t, "GET", "/api/transactions/"+uuid.NewString(), "", 404, "not_found")
}

func (e *txnEnv) userRules(t *testing.T) (n int) {
	t.Helper()
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM rule WHERE household_id = $1 AND source = 'user'`, e.hh).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *txnEnv) pipelineJobs(t *testing.T) (n int) {
	t.Helper()
	if err := e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'pipeline.after_import'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestUpdateIsTheUsersChoiceAndCanBecomeARule(t *testing.T) {
	e := newTxnEnv(t)
	dining, groceries := e.cat("food.dining_out"), e.cat("food.groceries")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "CORNER CAFE #1")
	b := e.txn(t, e.hh, e.card, "2026-03-09", -1500, "CORNER CAFE #2")
	e.categorise(t)
	var x Txn
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.Review == nil || *x.Review != ReviewReasonNewMerchant {
		t.Fatalf("setup: %+v", x)
	}

	// Without a rule: only this one.
	jobs := e.pipelineJobs(t)
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"categoryId":"%s","note":" lunch "}`, dining), 200, fresh(&x))
	if x.CategoryId == nil || *x.CategoryId != dining || *x.CategorySource != CategorySourceUser || x.Review != nil || x.Note != "lunch" {
		t.Fatalf("%+v", x)
	}
	if e.userRules(t) != 0 || e.pipelineJobs(t) != jobs {
		t.Fatal("a plain update must not make a rule or run the pipeline")
	}
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, fresh(&x))
	if x.CategoryId != nil || x.Review == nil {
		t.Fatalf("the other one must be untouched: %+v", x)
	}

	// With a rule: the merchant is remembered, the pipeline asked, the sibling follows.
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"categoryId":"%s","rule":{"category":true}}`, groceries), 200, fresh(&x))
	if *x.CategoryId != groceries {
		t.Fatalf("%+v", x)
	}
	if e.userRules(t) != 1 || e.pipelineJobs(t) != jobs+1 {
		t.Fatalf("rules %d jobs %d (was %d)", e.userRules(t), e.pipelineJobs(t), jobs)
	}
	var key, pattern string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT match_type, pattern FROM rule WHERE household_id = $1 AND source = 'user'`, e.hh).Scan(&key, &pattern); err != nil || key != "merchant" || pattern != "CORNER CAFE" {
		t.Fatalf("rule %q %q %v", key, pattern, err)
	}
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, fresh(&x))
	if x.CategoryId == nil || *x.CategoryId != groceries || *x.CategorySource != CategorySourceRule || x.Review != nil {
		t.Fatalf("sibling should follow the rule: %+v", x)
	}
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if *x.CategoryId != groceries || *x.CategorySource != CategorySourceUser {
		t.Fatalf("the user's own stays user: %+v", x)
	}

	// Another rule request replaces the same rule and keeps what it already decided.
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"personId":"%s","rule":{"person":true}}`, e.me), 200, fresh(&x))
	if e.userRules(t) != 1 {
		t.Fatalf("rules %d", e.userRules(t))
	}
	var cat, person *uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `SELECT set_category_id, set_person_id FROM rule WHERE household_id = $1 AND source = 'user'`, e.hh).Scan(&cat, &person); err != nil || cat == nil || *cat != groceries || person == nil || *person != e.me {
		t.Fatalf("rule merge: %v %v %v", cat, person, err)
	}
}

func TestNoteOnlyUpdateLeavesReview(t *testing.T) {
	e := newTxnEnv(t)
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "MYSTERY SHOP 4417")
	e.categorise(t)
	var x Txn
	e.do(t, "PATCH", "/api/transactions/"+a.String(), `{"note":"ask Jo"}`, 200, fresh(&x))
	if x.Note != "ask Jo" || x.Review == nil {
		t.Fatalf("a note alone must keep it in Review: %+v", x)
	}
	if p := e.list(t, "review=true"); !contains(p, a) {
		t.Fatal("still listed in Review")
	}
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"personId":"%s","note":"done"}`, e.me), 200, fresh(&x))
	if x.Review != nil {
		t.Fatalf("answering clears Review: %+v", x)
	}
}

func TestUpdateValidation(t *testing.T) {
	e := newTxnEnv(t)
	dining := e.cat("food.dining_out")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "CAFE")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "THEIR SHOP")
	patch := func(id uuid.UUID, body string, status int, code string) {
		t.Helper()
		e.problem(t, "PATCH", "/api/transactions/"+id.String(), body, status, code)
	}
	patch(theirs, fmt.Sprintf(`{"categoryId":"%s"}`, dining), 404, "not_found")
	patch(a, fmt.Sprintf(`{"categoryId":"%s"}`, e.other.category), 400, "invalid_value")
	patch(a, fmt.Sprintf(`{"personId":"%s"}`, e.other.person), 400, "invalid_value")
	patch(a, `{"note":"`+strings.Repeat("x", 501)+`"}`, 400, "bad_request")
	patch(a, `{"rule":{"category":true}}`, 400, "invalid_value") // nothing to remember
	patch(a, fmt.Sprintf(`{"kind":"transfer","categoryId":"%s"}`, dining), 400, "invalid_value")

	// Archived categories cannot be chosen.
	e.do(t, "DELETE", "/api/categories/"+e.cat("food.coffee").String(), "", 204, nil)
	patch(a, fmt.Sprintf(`{"categoryId":"%s"}`, e.cat("food.coffee")), 400, "invalid_value")

	// Nothing leaked in: the other household's transaction is unchanged.
	var cat *uuid.UUID
	if err := e.a.pool.QueryRow(t.Context(), `SELECT category_id FROM txn WHERE id = $1`, theirs).Scan(&cat); err != nil || cat != nil {
		t.Fatalf("%v %v", cat, err)
	}
}

func TestKindChangeToTransferDropsSplitsAndCategory(t *testing.T) {
	e := newTxnEnv(t)
	dining, groceries := e.cat("food.dining_out"), e.cat("food.groceries")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "SHOP")
	var x Txn
	e.do(t, "PUT", "/api/transactions/"+a.String()+"/splits", fmt.Sprintf(`{"splits":[{"amountCents":-600,"categoryId":"%s"},{"amountCents":-400,"categoryId":"%s"}]}`, dining, groceries), 200, fresh(&x))
	if len(x.Splits) != 2 {
		t.Fatalf("%+v", x)
	}
	e.do(t, "PATCH", "/api/transactions/"+a.String(), `{"kind":"card_payment"}`, 200, fresh(&x))
	if x.Kind != TxnKindCardPayment || len(x.Splits) != 0 || x.CategoryId != nil {
		t.Fatalf("%+v", x)
	}
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.Kind != TxnKindCardPayment || x.Review != nil {
		t.Fatalf("a card payment never waits in Review: %+v", x)
	}
	e.problem(t, "PUT", "/api/transactions/"+a.String()+"/splits", `{"splits":[{"amountCents":-1000}]}`, 400, "invalid_value")
}

func TestSplits(t *testing.T) {
	e := newTxnEnv(t)
	dining, groceries := e.cat("food.dining_out"), e.cat("food.groceries")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "SUPERSTORE")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "THEIR SHOP")
	e.exec(t, `UPDATE txn SET review = 'new_merchant' WHERE id = $1`, a)
	put := func(id uuid.UUID, body string, status int, code string) {
		t.Helper()
		e.problem(t, "PUT", "/api/transactions/"+id.String()+"/splits", body, status, code)
	}
	put(a, `{"splits":[{"amountCents":-600},{"amountCents":-300}]}`, 400, "invalid_value")
	put(a, `{"splits":[{"amountCents":-1000},{"amountCents":0}]}`, 400, "invalid_value")
	put(a, fmt.Sprintf(`{"splits":[{"amountCents":-1000,"categoryId":"%s"}]}`, e.other.category), 400, "invalid_value")
	put(a, fmt.Sprintf(`{"splits":[{"amountCents":-1000,"personId":"%s"}]}`, e.other.person), 400, "invalid_value")
	put(theirs, `{"splits":[{"amountCents":-999}]}`, 404, "not_found")

	var x Txn
	body := fmt.Sprintf(`{"splits":[{"amountCents":-700,"categoryId":"%s","label":"food"},{"amountCents":-300,"categoryId":"%s","personId":"%s"}]}`, groceries, dining, e.me)
	e.do(t, "PUT", "/api/transactions/"+a.String()+"/splits", body, 200, fresh(&x))
	if len(x.Splits) != 2 || x.Review != nil || x.Splits[0].Source != SplitSourceUser {
		t.Fatalf("%+v", x)
	}
	var sum int64
	for _, s := range x.Splits {
		sum += s.AmountCents
	}
	if sum != -1000 {
		t.Fatalf("sum %d", sum)
	}
	// Totals read the parts: groceries has 700, dining 300.
	var byCat int64
	if err := e.a.pool.QueryRow(t.Context(), `SELECT sum(amount_cents) FROM txn_part WHERE household_id = $1 AND category_id = $2`, e.hh, groceries).Scan(&byCat); err != nil || byCat != -700 {
		t.Fatalf("groceries part %d %v", byCat, err)
	}
	// Replacing, not adding.
	e.do(t, "PUT", "/api/transactions/"+a.String()+"/splits", fmt.Sprintf(`{"splits":[{"amountCents":-1000,"categoryId":"%s"}]}`, dining), 200, fresh(&x))
	if len(x.Splits) != 1 {
		t.Fatalf("%+v", x)
	}
	// The pipeline leaves splits alone.
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if len(x.Splits) != 1 || x.Review != nil {
		t.Fatalf("after pipeline %+v", x)
	}
	e.do(t, "PUT", "/api/transactions/"+a.String()+"/splits", `{"splits":[]}`, 200, fresh(&x))
	if len(x.Splits) != 0 {
		t.Fatalf("%+v", x)
	}
}

func TestAcceptSuggestions(t *testing.T) {
	e := newTxnEnv(t)
	dining := e.cat("food.dining_out")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "BISTRO #1")
	b := e.txn(t, e.hh, e.card, "2026-03-04", -1200, "BISTRO #2")
	plain := e.txn(t, e.hh, e.card, "2026-03-05", -500, "NO IDEA")
	theirs := e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "THEIR SHOP")
	e.exec(t, `UPDATE merchant SET suggested_category_id = $2, suggested_confidence = 0.6, suggested_at = now() WHERE household_id = $1 AND key = 'BISTRO'`, e.hh, dining)
	e.categorise(t)
	var x Txn
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.Review == nil || *x.Review != ReviewReasonUnsure || x.CategoryId != nil {
		t.Fatalf("setup: %+v", x)
	}

	// A foreign id fails the whole request.
	jobs := e.pipelineJobs(t)
	e.problem(t, "POST", "/api/review/accept", fmt.Sprintf(`{"ids":["%s","%s"]}`, a, theirs), 404, "not_found")
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if x.CategoryId != nil || e.userRules(t) != 0 || e.pipelineJobs(t) != jobs {
		t.Fatal("a refused request must change nothing")
	}

	var out struct{ Accepted int }
	e.do(t, "POST", "/api/review/accept", fmt.Sprintf(`{"ids":["%s","%s"]}`, a, plain), 200, &out)
	if out.Accepted != 1 {
		t.Fatalf("accepted %d (nothing to accept for the one without a suggestion)", out.Accepted)
	}
	e.do(t, "GET", "/api/transactions/"+a.String(), "", 200, fresh(&x))
	if *x.CategoryId != dining || *x.CategorySource != CategorySourceUser || x.Review != nil {
		t.Fatalf("%+v", x)
	}
	if e.userRules(t) != 1 || e.pipelineJobs(t) != jobs+1 {
		t.Fatalf("rules %d jobs %d", e.userRules(t), e.pipelineJobs(t))
	}
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, fresh(&x))
	if x.CategoryId == nil || *x.CategoryId != dining || *x.CategorySource != CategorySourceRule || x.Review != nil {
		t.Fatalf("same merchant follows: %+v", x)
	}
	e.do(t, "GET", "/api/transactions/"+plain.String(), "", 200, fresh(&x))
	if x.Review == nil {
		t.Fatalf("untouched: %+v", x)
	}
	// A transaction the user already categorised is not overwritten by a stale accept.
	own := e.txn(t, e.hh, e.card, "2026-03-06", -700, "BISTRO #3")
	e.do(t, "PATCH", "/api/transactions/"+own.String(), fmt.Sprintf(`{"categoryId":"%s"}`, e.cat("food.groceries")), 200, nil)
	e.do(t, "POST", "/api/review/accept", fmt.Sprintf(`{"ids":["%s"]}`, own), 200, fresh(&out))
	e.do(t, "GET", "/api/transactions/"+own.String(), "", 200, fresh(&x))
	if out.Accepted != 0 || *x.CategoryId != e.cat("food.groceries") {
		t.Fatalf("user's category overwritten: accepted %d %+v", out.Accepted, x)
	}
	e.problem(t, "POST", "/api/review/accept", `{"ids":[]}`, 400, "bad_request")
}

func TestConfidentSuggestionsAreFiledAutomaticallyAndCanBeCorrected(t *testing.T) {
	e := newTxnEnv(t)
	dining, groceries := e.cat("food.dining_out"), e.cat("food.groceries")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1000, "BISTRO #1")
	b := e.txn(t, e.hh, e.card, "2026-03-04", -1200, "BISTRO #2")
	big := e.txn(t, e.hh, e.card, "2026-03-05", -90000, "GALA #1")
	e.exec(t, `UPDATE merchant SET suggested_category_id = $2, suggested_confidence = 0.95, suggested_at = now() WHERE household_id = $1`, e.hh, dining)
	e.categorise(t)
	var page TxnPage
	e.do(t, "GET", "/api/transactions?auto=true", "", 200, &page)
	if len(page.Transactions) != 2 || page.Count != 2 {
		t.Fatalf("filed for you: %+v", page)
	}
	var x Txn
	e.do(t, "GET", "/api/transactions/"+big.String(), "", 200, fresh(&x))
	if x.Review == nil || *x.Review != ReviewReasonNewMerchant {
		t.Fatalf("a large charge is still asked about: %+v", x)
	}

	// Correcting one remembers the merchant and the other charge follows.
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"categoryId":"%s","rule":{"category":true}}`, groceries), 200, nil)
	e.categorise(t)
	e.do(t, "GET", "/api/transactions/"+b.String(), "", 200, fresh(&x))
	if x.CategoryId == nil || *x.CategoryId != groceries || *x.CategorySource != CategorySourceRule {
		t.Fatalf("same merchant follows the correction: %+v", x)
	}
	e.do(t, "GET", "/api/transactions?auto=true", "", 200, fresh(&page))
	if page.Count != 0 {
		t.Fatalf("nothing left to look at: %+v", page)
	}
}

func TestExportCSVIsDefusedAndFiltered(t *testing.T) {
	e := newTxnEnv(t)
	dining := e.cat("food.dining_out")
	a := e.txn(t, e.hh, e.card, "2026-03-03", -1234, "=HYPERLINK(\"http://evil\",\"x\")")
	b := e.txn(t, e.hh, e.card, "2026-03-04", 500, "+CMD REFUND")
	c := e.txn(t, e.hh, e.card, "2026-04-04", -100, "OTHER MONTH")
	e.txn(t, e.other.hh, e.other.account, "2026-03-05", -999, "THEIR SHOP")
	e.do(t, "PATCH", "/api/transactions/"+a.String(), fmt.Sprintf(`{"categoryId":"%s","note":"@SUM(A1)"}`, dining), 200, nil)
	_ = b
	_ = c

	rec := e.do(t, "GET", "/api/transactions/export?month=2026-03", "", 200, nil)
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("content type %q", ct)
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("%d rows: %v", len(rows), rows)
	}
	head := rows[0]
	col := func(r []string, name string) string {
		for i, h := range head {
			if h == name {
				return r[i]
			}
		}
		t.Fatalf("no column %s", name)
		return ""
	}
	// Newest first: the refund, then the formula.
	refund, formula := rows[1], rows[2]
	if col(formula, "description") != "'=HYPERLINK(\"http://evil\",\"x\")" || col(formula, "note") != "'@SUM(A1)" {
		t.Fatalf("formula not defused: %v", formula)
	}
	if col(refund, "description") != "'+CMD REFUND" {
		t.Fatalf("plus not defused: %v", refund)
	}
	if col(formula, "amount") != "-12.34" || col(refund, "amount") != "5.00" {
		t.Fatalf("amounts %q %q (numbers are not text)", col(formula, "amount"), col(refund, "amount"))
	}
	if col(formula, "category") != "Food > Dining out" || col(formula, "account") != "Card" || col(formula, "date") != "2026-03-03" {
		t.Fatalf("%v", formula)
	}
	if strings.Contains(rec.Body.String(), "THEIR") {
		t.Fatal("other household in the export")
	}
	e.problem(t, "GET", "/api/transactions/export?categoryId="+e.other.category.String(), "", 400, "invalid_value")
}

func TestTransactionsNeedASession(t *testing.T) {
	a := newApp(t)
	for _, p := range []string{"/api/transactions", "/api/transactions/export", "/api/transactions/" + uuid.NewString()} {
		if rec := a.call(t, "GET", p, ""); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", p, rec.Code)
		}
	}
}

// fresh clears a value before it is decoded into: omitted JSON fields would
// otherwise keep what the previous response left there.
func fresh[T any](p *T) *T {
	var zero T
	*p = zero
	return p
}
