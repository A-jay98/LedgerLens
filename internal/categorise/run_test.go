package categorise

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// house is a household with two people, a chequing account, a card and a
// joint card, plus a second household whose rows must stay out of reach.
type house struct {
	t        *testing.T
	pool     *pgxpool.Pool
	st       *settings.Store
	svc      *Service
	hh       uuid.UUID
	p1, p2   uuid.UUID
	chequing uuid.UUID
	card     uuid.UUID
	joint    uuid.UUID
	imp      map[uuid.UUID]uuid.UUID // account → import
	n        int
}

func newHouse(t *testing.T) *house {
	t.Helper()
	pool := testdb.New(t)
	st, err := settings.NewStore(pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	h := &house{t: t, pool: pool, st: st, imp: map[uuid.UUID]uuid.UUID{}}
	h.svc = New(Config{Pool: pool, Settings: st})
	h.hh, h.p1, h.p2 = h.household("Home")
	h.chequing = h.account(h.hh, "Chequing", "chequing", h.p1, "primary", "", "")
	h.card = h.account(h.hh, "Card", "credit", h.p1, "primary", "", "")
	h.joint = h.account(h.hh, "Joint card", "credit", h.p1, "primary", "1111", "CARDMEMBER ONE")
	h.exec(`INSERT INTO account_holder (account_id, person_id, role, card_last4, statement_name) VALUES ($1, $2, 'joint', '2222', 'CARDMEMBER TWO')`, h.joint, h.p2)
	return h
}

func (h *house) exec(sql string, args ...any) {
	h.t.Helper()
	if _, err := h.pool.Exec(h.t.Context(), sql, args...); err != nil {
		h.t.Fatalf("%s: %v", sql, err)
	}
}

func (h *house) household(name string) (hh, p1, p2 uuid.UUID) {
	h.t.Helper()
	hh, p1, p2 = uuid.New(), uuid.New(), uuid.New()
	err := pgx.BeginFunc(h.t.Context(), h.pool, func(tx pgx.Tx) error {
		for _, q := range []string{
			fmt.Sprintf(`INSERT INTO household (id, name) VALUES ('%s', '%s')`, hh, name),
			fmt.Sprintf(`INSERT INTO person (id, household_id, display_name) VALUES ('%s', '%s', 'Person One')`, p1, hh),
			fmt.Sprintf(`INSERT INTO person (id, household_id, display_name) VALUES ('%s', '%s', 'Person Two')`, p2, hh),
		} {
			if _, err := tx.Exec(h.t.Context(), q); err != nil {
				return err
			}
		}
		return ledger.EnsureDefaults(h.t.Context(), tx, hh)
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return hh, p1, p2
}

func (h *house) account(hh uuid.UUID, name, kind string, holder uuid.UUID, role, last4, stmt string) uuid.UUID {
	h.t.Helper()
	id := uuid.New()
	h.exec(`INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, $3, $4)`, id, hh, name, kind)
	h.exec(`INSERT INTO account_holder (account_id, person_id, role, card_last4, statement_name) VALUES ($1, $2, $3, $4, $5)`, id, holder, role, last4, stmt)
	file := uuid.New()
	h.exec(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'text/plain', 1, 'web')`,
		file, hh, fmt.Sprintf("%064x", id.ID()))
	imp := uuid.New()
	h.exec(`INSERT INTO import (id, household_id, file_id, account_id) VALUES ($1, $2, $3, $4)`, imp, hh, file, id)
	h.imp[id] = imp
	return id
}

func (h *house) cat(hh uuid.UUID, key string) uuid.UUID {
	h.t.Helper()
	var id uuid.UUID
	if err := h.pool.QueryRow(h.t.Context(), `SELECT id FROM category WHERE household_id = $1 AND key = $2`, hh, key).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

type line struct {
	desc       string
	cents      int64
	hint       string // statement category hint
	kindHint   string
	cardholder string
}

// add commits one line the way an import does: staged line, merchant, transaction.
func (h *house) add(hh, account uuid.UUID, l line) uuid.UUID {
	h.t.Helper()
	h.n++
	day := time.Date(2026, 3, 1+h.n%27, 0, 0, 0, 0, time.UTC)
	imp := h.imp[account]
	key, display := ledger.NormaliseMerchant(l.desc)
	var kh *string
	if l.kindHint != "" {
		kh = &l.kindHint
	}
	h.exec(`INSERT INTO import_line (import_id, line_no, posted_on, amount_cents, description, cardholder, category_hint, kind_hint)
	        VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, imp, h.n, day, l.cents, l.desc, l.cardholder, l.hint, kh)
	var merchant uuid.UUID
	if err := h.pool.QueryRow(h.t.Context(), `INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, $3, $4)
	        ON CONFLICT (household_id, key) DO UPDATE SET key = EXCLUDED.key RETURNING id`, uuid.New(), hh, key, display).Scan(&merchant); err != nil {
		h.t.Fatal(err)
	}
	id := uuid.New()
	kind, src := "spend", "default"
	if l.kindHint != "" {
		kind, src = l.kindHint, "statement"
	} else if l.cents > 0 {
		kind = "income"
	}
	h.exec(`INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, kind_source, category_hint)
	        VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`, id, hh, account, imp, id.String(), day, l.cents, l.desc, merchant, kind, src, l.hint)
	return id
}

func (h *house) run() {
	h.t.Helper()
	if err := h.svc.Run(h.t.Context(), h.hh); err != nil {
		h.t.Fatal(err)
	}
}

type got struct {
	Kind, KindSource                 string
	Category                         *uuid.UUID
	CategorySource, Person, PersonBy *string
	Review                           *string
	Rule                             *uuid.UUID
	Updated                          time.Time
}

func (h *house) get(id uuid.UUID) (g got) {
	h.t.Helper()
	err := h.pool.QueryRow(h.t.Context(), `SELECT kind, kind_source, category_id, category_source, person_id::text, person_source, review, rule_id, updated_at FROM txn WHERE id = $1`, id).
		Scan(&g.Kind, &g.KindSource, &g.Category, &g.CategorySource, &g.Person, &g.PersonBy, &g.Review, &g.Rule, &g.Updated)
	if err != nil {
		h.t.Fatal(err)
	}
	return g
}

func s(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (h *house) set(key string, v any) {
	h.t.Helper()
	raw, _ := json.Marshal(v)
	if err := h.st.Set(context.Background(), key, raw, nil); err != nil {
		h.t.Fatal(err)
	}
}

func TestRunCascadesAHousehold(t *testing.T) {
	h := newHouse(t)
	groceries, salary := h.cat(h.hh, "food.groceries"), h.cat(h.hh, "income.salary")
	payment := h.add(h.hh, h.card, line{desc: "PAYMENT RECEIVED - THANK YOU", cents: 20000})
	paymentOnChequing := h.add(h.hh, h.chequing, line{desc: "PAYMENT RECEIVED", cents: 100}) // seed rule is for cards only
	payroll := h.add(h.hh, h.chequing, line{desc: "ACME PAYROLL", cents: 300000})
	etransfer := h.add(h.hh, h.chequing, line{desc: "E-TRANSFER FROM FRIEND", cents: 5000})
	cafe := h.add(h.hh, h.card, line{desc: "CORNER CAFE #12", cents: -450})
	mart := h.add(h.hh, h.card, line{desc: "GROCERY MART", cents: -5000, hint: "Groceries"})
	second := h.add(h.hh, h.joint, line{desc: "TOY SHOP", cents: -2500, cardholder: "CARDMEMBER TWO"})
	first := h.add(h.hh, h.joint, line{desc: "HARDWARE", cents: -900, cardholder: "•••• 1111"})
	fee := h.add(h.hh, h.chequing, line{desc: "MONTHLY FEE", cents: -1500})
	h.run()

	if g := h.get(payment); g.Kind != "card_payment" || g.KindSource != "rule" || g.Category != nil || g.Review != nil {
		t.Fatalf("payment %+v", g)
	}
	if g := h.get(paymentOnChequing); g.Kind != "income" || s(g.Review) != "money_in" {
		t.Fatalf("seed rule must not reach a chequing account: %+v", g)
	}
	if g := h.get(payroll); g.Kind != "income" || g.Category == nil || *g.Category != salary || s(g.CategorySource) != "rule" || g.Review != nil {
		t.Fatalf("payroll %+v", g)
	}
	if g := h.get(etransfer); s(g.Review) != "money_in" || g.Category != nil {
		t.Fatalf("e-transfer %+v", g)
	}
	if g := h.get(cafe); s(g.Review) != "new_merchant" || s(g.PersonBy) != "primary" || s(g.Person) != h.p1.String() {
		t.Fatalf("cafe %+v", g)
	}
	if g := h.get(mart); g.Category == nil || *g.Category != groceries || s(g.CategorySource) != "statement" || g.Review != nil {
		t.Fatalf("mart %+v", g)
	}
	if g := h.get(second); s(g.PersonBy) != "cardholder" || s(g.Person) != h.p2.String() {
		t.Fatalf("second cardholder %+v", g)
	}
	if g := h.get(first); s(g.PersonBy) != "cardholder" || s(g.Person) != h.p1.String() {
		t.Fatalf("first cardholder %+v", g)
	}
	if g := h.get(fee); g.Kind != "fee" || g.Category == nil || s(g.CategorySource) != "rule" || g.Rule == nil {
		t.Fatalf("fee %+v", g)
	}

	// A second pass changes nothing, not even updated_at.
	before := map[uuid.UUID]time.Time{}
	for _, id := range []uuid.UUID{payment, payroll, cafe, mart, second, fee} {
		before[id] = h.get(id).Updated
	}
	h.run()
	for id, at := range before {
		if !h.get(id).Updated.Equal(at) {
			t.Fatalf("pass 2 rewrote %s", id)
		}
	}
}

func TestRunNeverTouchesWhatTheUserDecided(t *testing.T) {
	h := newHouse(t)
	dining := h.cat(h.hh, "food.dining_out")
	salary := h.cat(h.hh, "income.salary")
	a := h.add(h.hh, h.chequing, line{desc: "MY PAYROLL", cents: 100000})
	b := h.add(h.hh, h.card, line{desc: "NEW PLACE", cents: -1000})
	c := h.add(h.hh, h.card, line{desc: "OTHER PLACE", cents: -1000})
	h.run()
	if s(h.get(b).Review) != "new_merchant" {
		t.Fatalf("setup: %+v", h.get(b))
	}

	// The user moves payroll to Dining out as a spend and sets a person; marks b reviewed with nothing else.
	h.exec(`UPDATE txn SET kind = 'spend', kind_source = 'user', category_id = $2, category_source = 'user', person_id = $3, person_source = 'user' WHERE id = $1`, a, dining, h.p2)
	h.exec(`UPDATE txn SET review = NULL, reviewed_at = now() WHERE id = $1`, b)
	// A user rule exists for OTHER PLACE, and a weak LLM answer for NEW PLACE.
	h.exec(`INSERT INTO rule (id, household_id, source, priority, match_type, pattern, set_category_id) VALUES ($1, $2, 'user', 100, 'merchant', 'OTHER PLACE', $3)`, uuid.New(), h.hh, salary)
	h.exec(`UPDATE merchant SET suggested_category_id = $2, suggested_confidence = 0.95, suggested_at = now() WHERE household_id = $1 AND key = 'NEW PLACE'`, h.hh, dining)
	h.run()

	if g := h.get(a); g.Kind != "spend" || g.KindSource != "user" || *g.Category != dining || s(g.CategorySource) != "user" || s(g.Person) != h.p2.String() || s(g.PersonBy) != "user" {
		t.Fatalf("user's transaction changed: %+v", g)
	}
	if g := h.get(b); g.Review != nil || g.Category == nil || s(g.CategorySource) != "llm" {
		t.Fatalf("reviewed stays out of Review even as the suggestion arrives: %+v", g)
	}
	if g := h.get(c); g.Category == nil || *g.Category != salary || g.Review != nil {
		t.Fatalf("user rule not applied: %+v", g)
	}
	// Deleting the rule gives the category back to the cascade.
	h.exec(`DELETE FROM rule WHERE household_id = $1 AND source = 'user'`, h.hh)
	h.run()
	if g := h.get(c); g.Category != nil || s(g.Review) != "new_merchant" {
		t.Fatalf("rule removed: %+v", g)
	}
	if g := h.get(a); *g.Category != dining || g.KindSource != "user" {
		t.Fatalf("user's transaction changed after rule removal: %+v", g)
	}
}

func TestRunSuggestionsFollowTheSettings(t *testing.T) {
	h := newHouse(t)
	dining := h.cat(h.hh, "food.dining_out")
	h.set("categorise.auto_accept", false)
	hi := h.add(h.hh, h.card, line{desc: "BISTRO ONE", cents: -3000})
	lo := h.add(h.hh, h.card, line{desc: "BISTRO TWO", cents: -3000})
	h.exec(`UPDATE merchant SET suggested_category_id = $2, suggested_confidence = 0.9, suggested_at = now() WHERE household_id = $1 AND key = 'BISTRO ONE'`, h.hh, dining)
	h.exec(`UPDATE merchant SET suggested_category_id = $2, suggested_confidence = 0.6, suggested_at = now() WHERE household_id = $1 AND key = 'BISTRO TWO'`, h.hh, dining)
	h.run()
	if g := h.get(hi); *g.Category != dining || s(g.CategorySource) != "llm" || s(g.Review) != "new_merchant" {
		t.Fatalf("confident: %+v", g)
	}
	if g := h.get(lo); g.Category != nil || s(g.Review) != "unsure" {
		t.Fatalf("weak: %+v", g)
	}
	h.set("categorise.confident_at", 50)
	h.run()
	if g := h.get(lo); *g.Category != dining || s(g.Review) != "new_merchant" {
		t.Fatalf("lower threshold: %+v", g)
	}
	h.set("categorise.auto_accept", true)
	h.run()
	if g := h.get(hi); *g.Category != dining || g.Review != nil {
		t.Fatalf("auto accept: %+v", g)
	}
	if g := h.get(lo); *g.Category != dining || s(g.Review) != "new_merchant" {
		t.Fatalf("auto accept needs auto_accept_at, not only confident_at: %+v", g)
	}
	h.set("categorise.auto_accept_at", 60)
	h.run()
	if g := h.get(lo); g.Review != nil {
		t.Fatalf("auto_accept_at moves the line: %+v", g)
	}
	h.set("categorise.auto_accept_max_cents", 2000)
	h.run()
	if g := h.get(hi); s(g.Review) != "new_merchant" {
		t.Fatalf("a large charge is still asked about: %+v", g)
	}
	h.set("categorise.ask_person", true)
	j := h.add(h.hh, h.joint, line{desc: "BISTRO ONE", cents: -100})
	h.run()
	if g := h.get(j); s(g.Review) != "" && s(g.Review) != "person" {
		t.Fatalf("joint: %+v", g)
	}
}

func TestRunStaysInsideItsHousehold(t *testing.T) {
	h := newHouse(t)
	hh2, p21, _ := h.household("Other")
	acct := h.account(hh2, "Theirs", "chequing", p21, "primary", "", "")
	theirs := h.add(hh2, acct, line{desc: "ACME PAYROLL", cents: 100000})
	mine := h.add(h.hh, h.chequing, line{desc: "ACME PAYROLL", cents: 100000})
	h.run()
	if g := h.get(theirs); g.Category != nil || g.PersonBy != nil || g.Review != nil {
		t.Fatalf("other household touched: %+v", g)
	}
	if g := h.get(mine); g.Category == nil {
		t.Fatalf("mine not categorised: %+v", g)
	}
	// A rule of theirs does not apply to me.
	h.exec(`INSERT INTO rule (id, household_id, source, priority, match_type, pattern, set_category_id) VALUES ($1, $2, 'user', 100, 'contains', 'CAFE', $3)`, uuid.New(), hh2, h.cat(hh2, "food.dining_out"))
	mine = h.add(h.hh, h.card, line{desc: "THE CAFE", cents: -100})
	h.run()
	if g := h.get(mine); g.Category != nil {
		t.Fatalf("other household's rule applied: %+v", g)
	}
}

func TestRunPagesThroughLargeHouseholds(t *testing.T) {
	h := newHouse(t)
	h.exec(`INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, 'BULK', 'Bulk')`, uuid.New(), h.hh)
	// pageSize+500 rows in one statement.
	n := pageSize + 500
	if _, err := h.pool.Exec(t.Context(), `
		INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, kind_source)
		SELECT gen_random_uuid(), $1, $2, $3, 'bulk' || g, DATE '2026-01-01' + (g % 60), -100 - g, 'BULK', m.id, 'spend', 'default'
		FROM generate_series(1, $4::int) g, merchant m WHERE m.household_id = $1 AND m.key = 'BULK'`,
		h.hh, h.card, h.imp[h.card], n); err != nil {
		t.Fatal(err)
	}
	h.run()
	var left int
	if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM txn WHERE household_id = $1 AND (person_id IS NULL OR review IS NULL)`, h.hh).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d rows were not reached", left)
	}
}
