package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

// setupEnv is a household with its first member signed in, plus a second
// household whose rows must stay out of reach.
type setupEnv struct {
	a     *app
	hh    uuid.UUID
	me    uuid.UUID // the member's person
	other otherHousehold
}

type otherHousehold struct {
	hh       uuid.UUID
	person   uuid.UUID
	account  uuid.UUID
	category uuid.UUID
	rule     uuid.UUID
}

func newSetupEnv(t *testing.T) *setupEnv {
	t.Helper()
	a := newApp(t)
	a.idp.id = alexID
	a.signIn(t, "/")
	if rec := a.call(t, "POST", "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	e := &setupEnv{a: a}
	ctx := t.Context()
	if err := a.pool.QueryRow(ctx, `SELECT id FROM household`).Scan(&e.hh); err != nil {
		t.Fatal(err)
	}
	if err := a.pool.QueryRow(ctx, `SELECT id FROM person WHERE household_id = $1`, e.hh).Scan(&e.me); err != nil {
		t.Fatal(err)
	}
	e.other = seedOtherHousehold(t, a)
	return e
}

func seedOtherHousehold(t *testing.T, a *app) otherHousehold {
	t.Helper()
	o := otherHousehold{hh: uuid.New(), person: uuid.New(), account: uuid.New(), rule: uuid.New()}
	ctx := t.Context()
	err := pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error {
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO household (id, name) VALUES ($1, 'Other')`, []any{o.hh}},
			{`INSERT INTO person (id, household_id, display_name) VALUES ($1, $2, 'Stranger')`, []any{o.person, o.hh}},
			{`INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, 'Theirs', 'chequing')`, []any{o.account, o.hh}},
			{`INSERT INTO account_holder (account_id, person_id, role) VALUES ($1, $2, 'primary')`, []any{o.account, o.person}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		if err := ledger.EnsureDefaults(ctx, tx, o.hh); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM category WHERE household_id = $1 AND key = 'food.groceries'`, o.hh).Scan(&o.category); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO rule (id, household_id, source, priority, match_type, pattern, set_category_id)
			VALUES ($1, $2, 'user', 100, 'contains', 'THEIRS ONLY', $3)`, o.rule, o.hh, o.category)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func (e *setupEnv) do(t *testing.T, method, path, body string, wantStatus int, out any) *httptest.ResponseRecorder {
	t.Helper()
	rec := e.a.call(t, method, path, body)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s: %d (want %d) %s", method, path, rec.Code, wantStatus, rec.Body)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, rec.Body)
		}
	}
	return rec
}

// problem asserts a problem answer with the given status and code.
func (e *setupEnv) problem(t *testing.T, method, path, body string, status int, code string) {
	t.Helper()
	rec := e.a.call(t, method, path, body)
	if rec.Code != status || problemCode(t, rec) != code {
		t.Fatalf("%s %s %s: got %d %s, want %d %s", method, path, body, rec.Code, rec.Body, status, code)
	}
}

func (e *setupEnv) categories(t *testing.T) []Category {
	t.Helper()
	var out struct{ Categories []Category }
	e.do(t, "GET", "/api/categories", "", 200, &out)
	return out.Categories
}

func categoryByKey(cs []Category, key string) Category {
	for _, c := range cs {
		if c.Key != nil && *c.Key == key {
			return c
		}
	}
	panic("no category " + key)
}

func (e *setupEnv) rules(t *testing.T) []Rule {
	t.Helper()
	var out struct{ Rules []Rule }
	e.do(t, "GET", "/api/rules", "", 200, &out)
	return out.Rules
}

func TestSeedsAtHouseholdCreation(t *testing.T) {
	e := newSetupEnv(t)
	cs := e.categories(t)
	food := categoryByKey(cs, "food")
	groc := categoryByKey(cs, "food.groceries")
	if food.ParentId != nil || groc.ParentId == nil || *groc.ParentId != food.Id || groc.Kind != CategoryKindSpend || groc.ColorSlot != food.ColorSlot {
		t.Fatalf("food %+v groceries %+v", food, groc)
	}
	if sal := categoryByKey(cs, "income.salary"); sal.Kind != CategoryKindIncome {
		t.Fatalf("salary %+v", sal)
	}
	if len(cs) != 10+5+4+6+4+3+3+3+2+4+5+3+3+2+3 {
		t.Fatalf("%d categories", len(cs))
	}
	rs := e.rules(t)
	if len(rs) != 9 {
		t.Fatalf("%d seed rules", len(rs))
	}
	for _, r := range rs {
		if r.Source != RuleSourceSeed {
			t.Fatalf("rule %+v is not a seed", r)
		}
	}
	// Another household's seeds are not here.
	for _, c := range cs {
		if c.Id == e.other.category {
			t.Fatal("saw the other household's category")
		}
	}
}

func TestEnsureDefaultsIsIdempotentAndRespectsTheUser(t *testing.T) {
	e := newSetupEnv(t)
	ctx := t.Context()
	counts := func() (cats, rules int) {
		_ = e.a.pool.QueryRow(ctx, `SELECT count(*) FROM category WHERE household_id = $1`, e.hh).Scan(&cats)
		_ = e.a.pool.QueryRow(ctx, `SELECT count(*) FROM rule WHERE household_id = $1`, e.hh).Scan(&rules)
		return
	}
	c0, r0 := counts()
	svc := ledger.New(ledger.Config{Pool: e.a.pool})
	for range 2 {
		if err := svc.EnsureAllDefaults(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if c1, r1 := counts(); c1 != c0 || r1 != r0 {
		t.Fatalf("seeding twice changed %d/%d to %d/%d", c0, r0, c1, r1)
	}

	// The user renames one, archives another, deletes a seed rule and edits one.
	cs := e.categories(t)
	coffee := categoryByKey(cs, "food.coffee")
	e.do(t, "PUT", "/api/categories/"+coffee.Id.String(), `{"name":"Cafés","kind":"spend","parentId":"`+coffee.ParentId.String()+`"}`, 200, nil)
	gifts := categoryByKey(cs, "other.gifts")
	e.do(t, "DELETE", "/api/categories/"+gifts.Id.String(), "", 204, nil)
	var payroll, atm Rule
	for _, r := range e.rules(t) {
		switch r.Pattern {
		case "PAYROLL":
			payroll = r
		case "ATM WITHDRAWAL":
			atm = r
		}
	}
	e.do(t, "DELETE", "/api/rules/"+atm.Id.String(), "", 204, nil)
	e.do(t, "PUT", "/api/rules/"+payroll.Id.String(), `{"matchType":"contains","pattern":"PAYROLL","kind":"income","applyToPast":false}`, 200, nil)
	cAfter, rAfter := counts()

	if err := svc.EnsureAllDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if c, r := counts(); c != cAfter || r != rAfter {
		t.Fatalf("re-seeding brought back %d categories and %d rules", c-cAfter, r-rAfter)
	}
	cs = e.categories(t)
	if c := categoryByKey(cs, "food.coffee"); c.Name != "Cafés" {
		t.Fatalf("rename undone: %q", c.Name)
	}
	if c := categoryByKey(cs, "other.gifts"); !c.Archived {
		t.Fatal("archive undone")
	}
}

func TestPersons(t *testing.T) {
	e := newSetupEnv(t)
	var list struct{ Persons []Person }
	e.do(t, "GET", "/api/persons", "", 200, &list)
	if len(list.Persons) != 1 || !list.Persons[0].HasLogin || list.Persons[0].DisplayName != "Alex" {
		t.Fatalf("%+v", list.Persons)
	}
	var kid Person
	e.do(t, "POST", "/api/persons", `{"displayName":"  Sam  "}`, 201, &kid)
	if kid.DisplayName != "Sam" || kid.HasLogin {
		t.Fatalf("%+v", kid)
	}
	e.problem(t, "POST", "/api/persons", `{"displayName":"sam"}`, 409, "conflict")
	e.problem(t, "POST", "/api/persons", `{"displayName":"alex"}`, 409, "conflict") // a member's name counts
	e.problem(t, "POST", "/api/persons", `{"displayName":"   "}`, 400, "invalid_value")
	e.problem(t, "POST", "/api/persons", `{"displayName":"`+strings.Repeat("x", 81)+`"}`, 400, "bad_request")
	e.do(t, "PATCH", "/api/persons/"+kid.Id.String(), `{"displayName":"Sam"}`, 200, nil) // own name is fine
	e.do(t, "PATCH", "/api/persons/"+kid.Id.String(), `{"displayName":"Samira"}`, 200, &kid)
	if kid.DisplayName != "Samira" {
		t.Fatalf("%+v", kid)
	}
	e.problem(t, "PATCH", "/api/persons/"+e.other.person.String(), `{"displayName":"Hacked"}`, 404, "not_found")
	e.problem(t, "PATCH", "/api/persons/"+uuid.NewString(), `{"displayName":"Nobody"}`, 404, "not_found")
	var name string
	_ = e.a.pool.QueryRow(t.Context(), `SELECT display_name FROM person WHERE id = $1`, e.other.person).Scan(&name)
	if name != "Stranger" {
		t.Fatalf("other household's person is now %q", name)
	}
	// The same name may exist in another household.
	e.do(t, "POST", "/api/persons", `{"displayName":"Stranger"}`, 201, nil)
}

func TestDeletePerson(t *testing.T) {
	e := newSetupEnv(t)
	ctx := t.Context()
	var shiva, sam Person
	e.do(t, "POST", "/api/persons", `{"displayName":"Shiva"}`, 201, &shiva)
	e.do(t, "POST", "/api/persons", `{"displayName":"Sam"}`, 201, &sam)

	// Someone with nothing attached just goes.
	e.do(t, "DELETE", "/api/persons/"+sam.Id.String(), "", 204, nil)
	e.problem(t, "DELETE", "/api/persons/"+sam.Id.String(), "", 404, "not_found")
	e.problem(t, "DELETE", "/api/persons/"+e.other.person.String(), "", 404, "not_found")
	// A person with a login can't be deleted.
	e.problem(t, "DELETE", "/api/persons/"+e.me.String(), "", 409, "person_has_login")

	// Shiva is primary of one account and joint on another that Alex also holds; she has spending, a split and a rule.
	var solo, joint Account
	e.do(t, "POST", "/api/accounts", accountBody("Solo", "chequing", holder(shiva.Id, "primary")), 201, &solo)
	e.do(t, "POST", "/api/accounts", accountBody("Joint", "credit", holder(e.me, "primary"), holder(shiva.Id, "joint")), 201, &joint)
	var both Account
	e.do(t, "POST", "/api/accounts", accountBody("Both", "credit", holder(shiva.Id, "primary"), holder(e.me, "joint")), 201, &both)
	if _, err := e.a.pool.Exec(ctx, `UPDATE account_holder SET card_last4 = '4242', statement_name = 'SHIVA' WHERE account_id = $1 AND person_id = $2`, joint.Id, shiva.Id); err != nil {
		t.Fatal(err)
	}
	tx := insertTxn(t, e, solo.Id, "COFFEE", -500, nil)
	if _, err := e.a.pool.Exec(ctx, `UPDATE txn SET person_id = $2 WHERE id = $1`, tx, shiva.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.pool.Exec(ctx, `INSERT INTO txn_split (id, txn_id, amount_cents, person_id, source) VALUES ($1, $2, -500, $3, 'user')`, uuid.New(), tx, shiva.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.pool.Exec(ctx, `INSERT INTO rule (id, household_id, source, priority, match_type, pattern, set_person_id)
		VALUES ($1, $2, 'user', 100, 'contains', 'SHIVA', $3)`, uuid.New(), e.hh, shiva.Id); err != nil {
		t.Fatal(err)
	}
	var list struct{ Persons []Person }
	e.do(t, "GET", "/api/persons", "", 200, &list)
	for _, p := range list.Persons {
		if p.Id == shiva.Id && (p.Accounts != 3 || p.Transactions != 2 || p.Rules != 1) {
			t.Fatalf("usage = %+v", p)
		}
	}

	// In use: needs a successor, who must be in the household and someone else.
	e.problem(t, "DELETE", "/api/persons/"+shiva.Id.String(), "", 409, "person_in_use")
	e.problem(t, "DELETE", "/api/persons/"+shiva.Id.String()+"?reassignTo="+shiva.Id.String(), "", 400, "invalid_value")
	e.problem(t, "DELETE", "/api/persons/"+shiva.Id.String()+"?reassignTo="+e.other.person.String(), "", 400, "invalid_value")
	var n int
	_ = e.a.pool.QueryRow(ctx, `SELECT count(*) FROM person WHERE id = $1`, shiva.Id).Scan(&n)
	if n != 1 {
		t.Fatal("a refused delete removed the person")
	}

	e.do(t, "DELETE", "/api/persons/"+shiva.Id.String()+"?reassignTo="+e.me.String(), "", 204, nil)
	count := func(q string, args ...any) (n int) {
		t.Helper()
		if err := e.a.pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(`SELECT count(*) FROM person WHERE id = $1`, shiva.Id) != 0 {
		t.Fatal("person still exists")
	}
	if count(`SELECT count(*) FROM txn WHERE person_id = $1`, e.me) != 1 || count(`SELECT count(*) FROM txn_split WHERE person_id = $1`, e.me) != 1 || count(`SELECT count(*) FROM rule WHERE set_person_id = $1`, e.me) != 1 {
		t.Fatal("spending or rule not reassigned")
	}
	if count(`SELECT count(*) FROM account_holder WHERE account_id = $1 AND card_last4 = '4242' AND statement_name = 'SHIVA'`, joint.Id) != 1 {
		t.Fatal("the dropped holder's statement details were lost")
	}
	// Every account keeps exactly one primary; Alex is a single holder row on each.
	for id, wantPrimary := range map[uuid.UUID]uuid.UUID{solo.Id: e.me, joint.Id: e.me, both.Id: e.me} {
		if count(`SELECT count(*) FROM account_holder WHERE account_id = $1 AND person_id = $2 AND role = 'primary'`, id, wantPrimary) != 1 ||
			count(`SELECT count(*) FROM account_holder WHERE account_id = $1`, id) != 1 {
			t.Fatalf("holders of %s are wrong", id)
		}
	}
}

func accountBody(name, kind string, holders ...string) string {
	return fmt.Sprintf(`{"name":%q,"kind":%q,"institution":"Test Bank","last4":"1234","holders":[%s]}`, name, kind, strings.Join(holders, ","))
}

func holder(person uuid.UUID, role string) string {
	return fmt.Sprintf(`{"personId":"%s","role":"%s"}`, person, role)
}

func TestAccountsCRUD(t *testing.T) {
	e := newSetupEnv(t)
	var sam Person
	e.do(t, "POST", "/api/persons", `{"displayName":"Sam"}`, 201, &sam)

	var acc Account
	body := accountBody("Everyday", "chequing", holder(e.me, "primary"), holder(sam.Id, "joint"))
	e.do(t, "POST", "/api/accounts", body, 201, &acc)
	if acc.Kind != AccountKindChequing || len(acc.Holders) != 2 || acc.Holders[0].Role != HolderRolePrimary || acc.Last4 != "1234" || acc.Archived || acc.BalanceCents != nil {
		t.Fatalf("%+v", acc)
	}

	// A card with a cardholder section and a csv profile.
	var card Account
	e.do(t, "POST", "/api/accounts",
		`{"name":"Card","kind":"credit","cycleDay":15,"holders":[{"personId":"`+e.me.String()+`","role":"primary","cardLast4":"4321","statementName":"CARDMEMBER ONE"},{"personId":"`+sam.Id.String()+`","role":"authorized","cardLast4":"8765"}],
		 "csvProfile":{"dateColumn":0,"descriptionColumn":1,"amountColumn":2,"dateFormat":"2006-01-02","hasHeader":true}}`, 201, &card)
	if card.CycleDay == nil || *card.CycleDay != 15 || card.CsvProfile == nil || card.CsvProfile.DateFormat != "2006-01-02" ||
		card.Holders[0].StatementName == nil || *card.Holders[0].StatementName != "CARDMEMBER ONE" || *card.Holders[1].CardLast4 != "8765" {
		t.Fatalf("%+v", card)
	}

	// Replace: new primary, fewer holders.
	e.do(t, "PUT", "/api/accounts/"+acc.Id.String(), accountBody("Renamed", "savings", holder(sam.Id, "primary")), 200, &acc)
	if acc.Name != "Renamed" || acc.Kind != AccountKindSavings || len(acc.Holders) != 1 || acc.Holders[0].PersonId != sam.Id {
		t.Fatalf("%+v", acc)
	}

	var list struct{ Accounts []Account }
	e.do(t, "GET", "/api/accounts", "", 200, &list)
	if len(list.Accounts) != 2 {
		t.Fatalf("%d accounts", len(list.Accounts))
	}

	e.do(t, "DELETE", "/api/accounts/"+acc.Id.String(), "", 204, nil)
	e.do(t, "DELETE", "/api/accounts/"+acc.Id.String(), "", 204, nil) // idempotent
	e.do(t, "GET", "/api/accounts", "", 200, &list)
	if len(list.Accounts) != 2 || !list.Accounts[1].Archived || list.Accounts[0].Archived {
		t.Fatalf("archived account should list last: %+v", list.Accounts)
	}
}

func TestAccountValidation(t *testing.T) {
	e := newSetupEnv(t)
	me := holder(e.me, "primary")
	stranger := holder(e.other.person, "primary")
	for name, body := range map[string]string{
		"no holders":        accountBody("A", "chequing"),
		"no primary":        accountBody("A", "chequing", holder(e.me, "joint")),
		"two primaries":     accountBody("A", "chequing", me, `{"personId":"`+uuid.NewString()+`","role":"primary"}`),
		"same person twice": accountBody("A", "chequing", me, holder(e.me, "joint")),
		"bad role":          accountBody("A", "chequing", holder(e.me, "boss")),
		"other household":   accountBody("A", "chequing", stranger),
		"unknown person":    accountBody("A", "chequing", holder(uuid.New(), "primary")),
		"blank name":        accountBody("  ", "chequing", me),
		"bad cycle day":     `{"name":"A","kind":"chequing","cycleDay":32,"holders":[` + me + `]}`,
		"bad csv, no amt":   `{"name":"A","kind":"chequing","holders":[` + me + `],"csvProfile":{"dateColumn":0,"descriptionColumn":1,"dateFormat":"2006-01-02"}}`,
		"bad csv, both":     `{"name":"A","kind":"chequing","holders":[` + me + `],"csvProfile":{"dateColumn":0,"descriptionColumn":1,"amountColumn":2,"debitColumn":3,"creditColumn":4,"dateFormat":"2006-01-02"}}`,
		"bad csv, layout":   `{"name":"A","kind":"chequing","holders":[` + me + `],"csvProfile":{"dateColumn":0,"descriptionColumn":1,"amountColumn":2,"dateFormat":"yyyy-mm-dd"}}`,
	} {
		rec := e.a.call(t, "POST", "/api/accounts", body)
		if rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A 400 from the other household's person must not say whether it exists.
	rec1 := e.a.call(t, "POST", "/api/accounts", accountBody("A", "chequing", stranger))
	rec2 := e.a.call(t, "POST", "/api/accounts", accountBody("A", "chequing", holder(uuid.New(), "primary")))
	var p1, p2 Problem
	_ = json.Unmarshal(rec1.Body.Bytes(), &p1)
	_ = json.Unmarshal(rec2.Body.Bytes(), &p2)
	if rec1.Code != rec2.Code || deref(p1.Detail) != deref(p2.Detail) {
		t.Errorf("other household's person is distinguishable: %v vs %v", p1, p2)
	}
	var list struct{ Accounts []Account }
	e.do(t, "GET", "/api/accounts", "", 200, &list)
	if len(list.Accounts) != 0 {
		t.Fatalf("a refused account was stored: %+v", list.Accounts)
	}
}

func TestAccountsAreHouseholdScoped(t *testing.T) {
	e := newSetupEnv(t)
	me := holder(e.me, "primary")
	e.problem(t, "PUT", "/api/accounts/"+e.other.account.String(), accountBody("Mine now", "chequing", me), 404, "not_found")
	e.problem(t, "DELETE", "/api/accounts/"+e.other.account.String(), "", 404, "not_found")
	var list struct{ Accounts []Account }
	e.do(t, "GET", "/api/accounts", "", 200, &list)
	if len(list.Accounts) != 0 {
		t.Fatalf("saw the other household's account: %+v", list.Accounts)
	}
	var name string
	var archived bool
	_ = e.a.pool.QueryRow(t.Context(), `SELECT name, archived_at IS NOT NULL FROM account WHERE id = $1`, e.other.account).Scan(&name, &archived)
	if name != "Theirs" || archived {
		t.Fatalf("other household's account changed: %q archived=%v", name, archived)
	}
}

func TestAccountBalanceComesFromTheLatestCommittedImport(t *testing.T) {
	e := newSetupEnv(t)
	var acc Account
	e.do(t, "POST", "/api/accounts", accountBody("Card", "credit", holder(e.me, "primary")), 201, &acc)
	ctx := t.Context()
	add := func(sha, status, end string, opening, lines, closing int64) {
		t.Helper()
		file, imp := uuid.New(), uuid.New()
		if _, err := e.a.pool.Exec(ctx, `INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'application/pdf', 1, 'web')`,
			file, e.hh, strings.Repeat(sha, 64)); err != nil {
			t.Fatal(err)
		}
		committed := "NULL"
		if status == "committed" {
			committed = "now()"
		}
		if _, err := e.a.pool.Exec(ctx, fmt.Sprintf(`INSERT INTO import (id, household_id, file_id, account_id, status, period_start, period_end, opening_cents, lines_cents, closing_cents, committed_at)
			VALUES ($1, $2, $3, $4, $5, $6::date - 30, $6::date, $7, $8, $9, %s)`, committed), imp, e.hh, file, acc.Id, status, end, opening, lines, closing); err != nil {
			t.Fatal(err)
		}
	}
	add("a", "committed", "2026-10-31", 0, -10000, -10000)
	add("b", "committed", "2026-11-30", -10000, -2550, -12550)
	add("c", "needs_input", "2026-12-31", -12550, -100, -12650) // not committed: ignored
	var list struct{ Accounts []Account }
	e.do(t, "GET", "/api/accounts", "", 200, &list)
	got := list.Accounts[0]
	if got.BalanceCents == nil || *got.BalanceCents != -12550 || got.BalanceOn == nil || got.BalanceOn.Format("2006-01-02") != "2026-11-30" {
		t.Fatalf("balance %v on %v", got.BalanceCents, got.BalanceOn)
	}
}

func TestCategoryTree(t *testing.T) {
	e := newSetupEnv(t)
	cs := e.categories(t)
	food := categoryByKey(cs, "food")
	income := categoryByKey(cs, "income")

	// A new top-level category takes the first unused colour; seeds use 1..8,
	// so the next is the catch-all 0.
	var top Category
	e.do(t, "POST", "/api/categories", `{"name":"Garden","kind":"spend"}`, 201, &top)
	if top.ParentId != nil || top.ColorSlot != 0 || top.Icon != "dots" {
		t.Fatalf("%+v", top)
	}

	// A child inherits kind and colour whatever it asks for.
	var kid Category
	e.do(t, "POST", "/api/categories", `{"name":"Vet","kind":"income","colorSlot":5,"parentId":"`+food.Id.String()+`"}`, 201, &kid)
	if kid.Kind != CategoryKindSpend || kid.ColorSlot != food.ColorSlot {
		t.Fatalf("%+v", kid)
	}

	// Depth: food > Vet > a > b is level 4; one more is refused.
	var a, b Category
	e.do(t, "POST", "/api/categories", `{"name":"A","kind":"spend","parentId":"`+kid.Id.String()+`"}`, 201, &a)
	e.do(t, "POST", "/api/categories", `{"name":"B","kind":"spend","parentId":"`+a.Id.String()+`"}`, 201, &b)
	e.problem(t, "POST", "/api/categories", `{"name":"C","kind":"spend","parentId":"`+b.Id.String()+`"}`, 400, "invalid_value")

	// Cycles and self-parenting.
	e.problem(t, "PUT", "/api/categories/"+food.Id.String(), `{"name":"Food","kind":"spend","parentId":"`+b.Id.String()+`"}`, 400, "invalid_value")
	e.problem(t, "PUT", "/api/categories/"+food.Id.String(), `{"name":"Food","kind":"spend","parentId":"`+food.Id.String()+`"}`, 400, "invalid_value")

	// Moving a deep subtree under a deep parent would exceed the depth.
	e.problem(t, "PUT", "/api/categories/"+kid.Id.String(), `{"name":"Vet","kind":"spend","parentId":"`+b.Id.String()+`"}`, 400, "invalid_value")

	// Duplicate sibling name; the same name elsewhere is fine.
	e.do(t, "POST", "/api/categories", `{"name":"vet","kind":"spend","parentId":"`+food.Id.String()+`"}`, 201, nil) // case differs: allowed by the schema
	e.problem(t, "POST", "/api/categories", `{"name":"Vet","kind":"spend","parentId":"`+food.Id.String()+`"}`, 409, "conflict")
	e.do(t, "POST", "/api/categories", `{"name":"Vet","kind":"spend"}`, 201, nil)

	// Moving into income re-kinds and recolours the whole subtree.
	e.do(t, "PUT", "/api/categories/"+kid.Id.String(), `{"name":"Vet","kind":"spend","parentId":"`+income.Id.String()+`"}`, 200, &kid)
	if kid.Kind != CategoryKindIncome || kid.ColorSlot != income.ColorSlot {
		t.Fatalf("%+v", kid)
	}
	for _, c := range e.categories(t) {
		if c.Id == b.Id && (c.Kind != CategoryKindIncome || c.ColorSlot != income.ColorSlot) {
			t.Fatalf("grandchild did not follow: %+v", c)
		}
	}

	// Recolouring a top-level category recolours its children; omitting the
	// colour keeps it.
	e.do(t, "PUT", "/api/categories/"+food.Id.String(), `{"name":"Food","kind":"spend","colorSlot":7,"icon":"star"}`, 200, &top)
	groc := categoryByKey(e.categories(t), "food.groceries")
	if top.ColorSlot != 7 || top.Icon != "star" || groc.ColorSlot != 7 {
		t.Fatalf("food %+v groceries %+v", top, groc)
	}
	e.do(t, "PUT", "/api/categories/"+food.Id.String(), `{"name":"Food & drink","kind":"spend"}`, 200, &top)
	if top.ColorSlot != 7 || top.Name != "Food & drink" {
		t.Fatalf("%+v", top)
	}

	e.problem(t, "POST", "/api/categories", `{"name":"X","kind":"spend","colorSlot":9}`, 400, "bad_request")
	e.problem(t, "POST", "/api/categories", `{"name":"X","kind":"other"}`, 400, "bad_request")
}

func TestCategoriesAreHouseholdScoped(t *testing.T) {
	e := newSetupEnv(t)
	e.problem(t, "POST", "/api/categories", `{"name":"Sneaky","kind":"spend","parentId":"`+e.other.category.String()+`"}`, 400, "invalid_value")
	e.problem(t, "PUT", "/api/categories/"+e.other.category.String(), `{"name":"Hacked","kind":"spend"}`, 404, "not_found")
	e.problem(t, "DELETE", "/api/categories/"+e.other.category.String(), "", 404, "not_found")
	mine := categoryByKey(e.categories(t), "food.coffee")
	e.problem(t, "PUT", "/api/categories/"+mine.Id.String(), `{"name":"Coffee","kind":"spend","parentId":"`+e.other.category.String()+`"}`, 400, "invalid_value")
	var name string
	_ = e.a.pool.QueryRow(t.Context(), `SELECT name FROM category WHERE id = $1`, e.other.category).Scan(&name)
	if name != "Groceries" {
		t.Fatalf("other household's category is now %q", name)
	}
}

func TestArchiveCategory(t *testing.T) {
	e := newSetupEnv(t)
	cs := e.categories(t)
	food := categoryByKey(cs, "food")
	coffee := categoryByKey(cs, "food.coffee")

	// A live child blocks it.
	e.problem(t, "DELETE", "/api/categories/"+food.Id.String(), "", 409, "category_in_use")

	// A rule that sets the category blocks it.
	var rule Rule
	e.do(t, "POST", "/api/rules", `{"matchType":"merchant","pattern":"Blue Bottle","categoryId":"`+coffee.Id.String()+`","applyToPast":false}`, 201, &rule)
	e.problem(t, "DELETE", "/api/categories/"+coffee.Id.String(), "", 409, "category_in_use")
	e.do(t, "DELETE", "/api/rules/"+rule.Id.String(), "", 204, nil)
	e.do(t, "DELETE", "/api/categories/"+coffee.Id.String(), "", 204, nil)
	e.do(t, "DELETE", "/api/categories/"+coffee.Id.String(), "", 204, nil) // idempotent

	// Existing transactions keep an archived category.
	var acc Account
	e.do(t, "POST", "/api/accounts", accountBody("Card", "credit", holder(e.me, "primary")), 201, &acc)
	txn := insertTxn(t, e, acc.Id, "BLUE BOTTLE", -450, &coffee.Id)
	var catID *uuid.UUID
	_ = e.a.pool.QueryRow(t.Context(), `SELECT category_id FROM txn WHERE id = $1`, txn).Scan(&catID)
	if catID == nil || *catID != coffee.Id {
		t.Fatalf("archiving dropped a transaction's category: %v", catID)
	}

	// An archived category cannot be picked by a new rule.
	e.problem(t, "POST", "/api/rules", `{"matchType":"merchant","pattern":"Other","categoryId":"`+coffee.Id.String()+`"}`, 400, "invalid_value")
	// Archive the children, then the parent.
	for _, c := range e.categories(t) {
		if c.ParentId != nil && *c.ParentId == food.Id && !c.Archived {
			e.do(t, "DELETE", "/api/categories/"+c.Id.String(), "", 204, nil)
		}
	}
	e.do(t, "DELETE", "/api/categories/"+food.Id.String(), "", 204, nil)
}

// insertTxn adds a committed-looking transaction straight into the database
// (the import pipeline is another task's). It returns the transaction id.
func insertTxn(t *testing.T, e *setupEnv, account uuid.UUID, descriptor string, cents int64, category *uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	key, display := ledger.NormaliseMerchant(descriptor)
	var merchant uuid.UUID
	if err := e.a.pool.QueryRow(ctx, `INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, $3, $4)
		ON CONFLICT (household_id, key) DO UPDATE SET display_name = EXCLUDED.display_name RETURNING id`, uuid.New(), e.hh, key, display).Scan(&merchant); err != nil {
		t.Fatal(err)
	}
	file, imp, id := uuid.New(), uuid.New(), uuid.New()
	if _, err := e.a.pool.Exec(ctx, `INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'text/csv', 1, 'web')`,
		file, e.hh, strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", "")[:64]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.pool.Exec(ctx, `INSERT INTO import (id, household_id, file_id, account_id, status) VALUES ($1, $2, $3, $4, 'queued')`, imp, e.hh, file, account); err != nil {
		t.Fatal(err)
	}
	kind := "spend"
	if cents > 0 {
		kind = "income"
	}
	if _, err := e.a.pool.Exec(ctx, `INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, category_id)
		VALUES ($1, $2, $3, $4, $5, '2026-11-02', $6, $7, $8, $9, $10)`, id, e.hh, account, imp, id.String(), cents, descriptor, merchant, kind, category); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRulesCRUDAndOrder(t *testing.T) {
	e := newSetupEnv(t)
	cs := e.categories(t)
	coffee := categoryByKey(cs, "food.coffee")
	dining := categoryByKey(cs, "food.dining_out")
	var acc Account
	e.do(t, "POST", "/api/accounts", accountBody("Card", "credit", holder(e.me, "primary")), 201, &acc)

	var merchant, contains, regex Rule
	e.do(t, "POST", "/api/rules", `{"matchType":"contains","pattern":"  bean  bar ","categoryId":"`+dining.Id.String()+`","applyToPast":false}`, 201, &contains)
	e.do(t, "POST", "/api/rules", `{"matchType":"merchant","pattern":"Bean Bar #12 Toronto ON","categoryId":"`+coffee.Id.String()+`","personId":"`+e.me.String()+`","accountId":"`+acc.Id.String()+`","direction":"out","minAbsCents":100,"maxAbsCents":5000,"kind":"spend","applyToPast":false}`, 201, &merchant)
	e.do(t, "POST", "/api/rules", `{"matchType":"regex","pattern":"^bean","kind":"refund","applyToPast":false}`, 201, &regex)
	if contains.Pattern != "bean bar" || merchant.Pattern != "BEAN BAR" || merchant.Source != RuleSourceUser {
		t.Fatalf("patterns are normalised on write: %q %q", contains.Pattern, merchant.Pattern)
	}
	if merchant.AccountId == nil || *merchant.AccountId != acc.Id || *merchant.Direction != DirectionOut || *merchant.MinAbsCents != 100 || *merchant.MaxAbsCents != 5000 ||
		*merchant.Kind != TxnKindSpend || *merchant.PersonId != e.me {
		t.Fatalf("%+v", merchant)
	}

	// User rules run first: merchant, then contains, then regex, then the seeds.
	rs := e.rules(t)
	if len(rs) != 12 || rs[0].Id != merchant.Id || rs[1].Id != contains.Id || rs[2].Id != regex.Id {
		t.Fatalf("order: %v", ruleIDs(rs))
	}
	for _, r := range rs[3:] {
		if r.Source != RuleSourceSeed {
			t.Fatalf("seeds should follow user rules: %+v", r)
		}
	}

	// Editing a seed rule makes it a user rule, which then runs first.
	var seed Rule
	for _, r := range rs {
		if r.Pattern == "MONTHLY FEE" {
			seed = r
		}
	}
	var edited Rule
	e.do(t, "PUT", "/api/rules/"+seed.Id.String(), `{"matchType":"contains","pattern":"MONTHLY FEE","kind":"fee","applyToPast":false}`, 200, &edited)
	if edited.Source != RuleSourceUser || edited.Id != seed.Id {
		t.Fatalf("%+v", edited)
	}
	if rs = e.rules(t); rs[0].Id != merchant.Id || rs[1].Id != seed.Id { // contains rules: longer pattern first
		t.Fatalf("edited seed should sort among user rules: %v", ruleIDs(rs))
	}
	e.do(t, "DELETE", "/api/rules/"+regex.Id.String(), "", 204, nil)
	e.problem(t, "DELETE", "/api/rules/"+regex.Id.String(), "", 404, "not_found")
}

func ruleIDs(rs []Rule) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.Pattern + "/" + string(r.Source)
	}
	return out
}

func TestRuleValidation(t *testing.T) {
	e := newSetupEnv(t)
	coffee := categoryByKey(e.categories(t), "food.coffee")
	c := coffee.Id.String()
	for name, body := range map[string]string{
		"sets nothing":       `{"matchType":"contains","pattern":"X"}`,
		"bad regex":          `{"matchType":"regex","pattern":"(open","kind":"fee"}`,
		"lookahead":          `{"matchType":"regex","pattern":"a(?=b)","kind":"fee"}`,
		"blank pattern":      `{"matchType":"contains","pattern":"   ","kind":"fee"}`,
		"min above max":      `{"matchType":"contains","pattern":"X","kind":"fee","minAbsCents":10,"maxAbsCents":5}`,
		"negative min":       `{"matchType":"contains","pattern":"X","kind":"fee","minAbsCents":-1}`,
		"other's category":   `{"matchType":"contains","pattern":"X","categoryId":"` + e.other.category.String() + `"}`,
		"unknown category":   `{"matchType":"contains","pattern":"X","categoryId":"` + uuid.NewString() + `"}`,
		"other's account":    `{"matchType":"contains","pattern":"X","categoryId":"` + c + `","accountId":"` + e.other.account.String() + `"}`,
		"other's person":     `{"matchType":"contains","pattern":"X","personId":"` + e.other.person.String() + `"}`,
		"merchant that is x": `{"matchType":"merchant","pattern":"","kind":"fee"}`,
	} {
		for _, path := range []string{"POST /api/rules", "POST /api/rules/preview"} {
			parts := strings.Fields(path)
			if name == "sets nothing" && strings.HasSuffix(path, "preview") {
				continue // a preview may run before a setter is chosen
			}
			rec := e.a.call(t, parts[0], parts[1], body)
			if rec.Code != 400 {
				t.Errorf("%s %s: %d %s", name, path, rec.Code, rec.Body)
			}
		}
	}
	for _, rs := range [][]Rule{e.rules(t)} {
		if len(rs) != 9 {
			t.Fatalf("a refused rule was stored: %v", ruleIDs(rs))
		}
	}
}

func TestRulesAreHouseholdScoped(t *testing.T) {
	e := newSetupEnv(t)
	body := `{"matchType":"contains","pattern":"X","kind":"fee"}`
	e.problem(t, "PUT", "/api/rules/"+e.other.rule.String(), body, 404, "not_found")
	e.problem(t, "DELETE", "/api/rules/"+e.other.rule.String(), "", 404, "not_found")
	for _, r := range e.rules(t) {
		if r.Id == e.other.rule {
			t.Fatal("saw the other household's rule")
		}
	}
	var pattern string
	if err := e.a.pool.QueryRow(t.Context(), `SELECT pattern FROM rule WHERE id = $1`, e.other.rule).Scan(&pattern); err != nil || pattern != "THEIRS ONLY" {
		t.Fatalf("other household's rule: %q %v", pattern, err)
	}
}

func TestRuleApplyToPastEnqueuesThePipeline(t *testing.T) {
	e := newSetupEnv(t)
	cat := categoryByKey(e.categories(t), "food.coffee").Id.String()
	jobsOfKind := func() int {
		var n int
		_ = e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'pipeline.after_import' AND args->>'household_id' = $1`, e.hh.String()).Scan(&n)
		return n
	}
	var r Rule
	e.do(t, "POST", "/api/rules", `{"matchType":"merchant","pattern":"A","categoryId":"`+cat+`","applyToPast":false}`, 201, &r)
	if jobsOfKind() != 0 {
		t.Fatal("applyToPast=false enqueued a pass")
	}
	e.do(t, "POST", "/api/rules", `{"matchType":"merchant","pattern":"B","categoryId":"`+cat+`"}`, 201, nil) // default is true
	if jobsOfKind() != 1 {
		t.Fatalf("%d passes after a default create", jobsOfKind())
	}
	e.do(t, "PUT", "/api/rules/"+r.Id.String(), `{"matchType":"merchant","pattern":"A2","categoryId":"`+cat+`","applyToPast":true}`, 200, nil)
	if jobsOfKind() != 2 { // each change queues its own pass; a running pass cancels the others
		t.Fatalf("%d passes", jobsOfKind())
	}
	// A refused rule must not enqueue anything.
	var before int
	_ = e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job`).Scan(&before)
	e.problem(t, "POST", "/api/rules", `{"matchType":"regex","pattern":"(","kind":"fee"}`, 400, "invalid_value")
	var after int
	_ = e.a.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job`).Scan(&after)
	if before != after {
		t.Fatal("a refused rule enqueued a job")
	}
}

func TestRulePreview(t *testing.T) {
	e := newSetupEnv(t)
	var chq, card Account
	e.do(t, "POST", "/api/accounts", accountBody("Chequing", "chequing", holder(e.me, "primary")), 201, &chq)
	e.do(t, "POST", "/api/accounts", accountBody("Card", "credit", holder(e.me, "primary")), 201, &card)
	insertTxn(t, e, card.Id, "BLUE BOTTLE COFFEE #12 TORONTO ON", -450, nil)
	insertTxn(t, e, card.Id, "BLUE BOTTLE COFFEE #99", -520, nil)
	insertTxn(t, e, chq.Id, "BLUE BOTTLE COFFEE REFUND", 450, nil)
	insertTxn(t, e, card.Id, "SOMETHING ELSE", -100, nil)
	// The other household has matching rows too; they must not count.
	other := &setupEnv{a: e.a, hh: e.other.hh}
	insertTxn(t, other, e.other.account, "BLUE BOTTLE COFFEE", -300, nil)

	preview := func(body string) (int, []Txn) {
		var out struct {
			Matches int
			Sample  []Txn
		}
		e.do(t, "POST", "/api/rules/preview", body, 200, &out)
		return out.Matches, out.Sample
	}
	if n, s := preview(`{"matchType":"contains","pattern":"blue bottle","kind":"fee"}`); n != 3 || len(s) != 3 || s[0].Splits == nil || s[0].Links == nil {
		t.Fatalf("contains: %d %+v", n, s)
	}
	if n, _ := preview(`{"matchType":"contains","pattern":"blue bottle"}`); n != 3 { // no setter yet: still previewable
		t.Fatalf("no setter: %d", n)
	}
	if n, _ := preview(`{"matchType":"prefix","pattern":"blue bottle coffee #","kind":"fee"}`); n != 2 {
		t.Fatalf("prefix: %d", n)
	}
	if n, _ := preview(`{"matchType":"merchant","pattern":"Blue Bottle Coffee","kind":"fee"}`); n != 2 {
		t.Fatalf("merchant key: %d", n) // the refund row has a different key
	}
	if n, _ := preview(`{"matchType":"regex","pattern":"refund$","kind":"fee"}`); n != 1 {
		t.Fatalf("regex: %d", n)
	}
	if n, _ := preview(`{"matchType":"contains","pattern":"blue bottle","direction":"in","kind":"fee"}`); n != 1 {
		t.Fatalf("direction: %d", n)
	}
	if n, _ := preview(`{"matchType":"contains","pattern":"blue bottle","accountId":"` + card.Id.String() + `","kind":"fee"}`); n != 2 {
		t.Fatalf("account: %d", n)
	}
	if n, _ := preview(`{"matchType":"contains","pattern":"blue bottle","minAbsCents":500,"kind":"fee"}`); n != 1 {
		t.Fatalf("min amount: %d", n)
	}
	if n, s := preview(`{"matchType":"contains","pattern":"nothing like this","kind":"fee"}`); n != 0 || s == nil || len(s) != 0 {
		t.Fatalf("none: %d %v", n, s)
	}
	// Preview saves nothing.
	if len(e.rules(t)) != 9 {
		t.Fatal("preview stored a rule")
	}
}

func TestSeedRulesClassifyTheirWordings(t *testing.T) {
	e := newSetupEnv(t)
	ctx := t.Context()
	cats := map[string]uuid.UUID{}
	rows, err := e.a.pool.Query(ctx, `SELECT key, id FROM category WHERE household_id = $1 AND key IS NOT NULL`, e.hh)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		var id uuid.UUID
		if err := rows.Scan(&k, &id); err != nil {
			t.Fatal(err)
		}
		cats[k] = id
	}
	rows.Close()
	rr, err := e.a.pool.Query(ctx, `SELECT id, source, priority, match_type, pattern, coalesce(account_kind, ''), coalesce(direction, ''), set_category_id, coalesce(set_kind, '')
		FROM rule WHERE household_id = $1`, e.hh)
	if err != nil {
		t.Fatal(err)
	}
	var stored []ledger.Rule
	for rr.Next() {
		var r ledger.Rule
		if err := rr.Scan(&r.ID, &r.Source, &r.Priority, &r.MatchType, &r.Pattern, &r.AccountKind, &r.Direction, &r.SetCategory, &r.SetKind); err != nil {
			t.Fatal(err)
		}
		stored = append(stored, r)
	}
	rr.Close()
	set, err := ledger.Compile(stored)
	if err != nil {
		t.Fatal(err)
	}
	decide := func(desc, accountKind string, cents int64) (kind string, category uuid.UUID) {
		for _, r := range set.Matching(ledger.Subject{Descriptor: desc, MerchantKey: strings.ToUpper(desc), AmountCents: cents, AccountKind: accountKind}) {
			if kind == "" {
				kind = r.SetKind
			}
			if category == uuid.Nil && r.SetCategory != nil {
				category = *r.SetCategory
			}
		}
		return
	}
	for name, tc := range map[string]struct {
		desc, account string
		cents         int64
		kind          string
		category      uuid.UUID
	}{
		"card payment":            {"PAYMENT RECEIVED - THANK YOU", "credit", 50000, "card_payment", uuid.Nil},
		"card payment, dash":      {"Payment - Thank You", "credit", 50000, "card_payment", uuid.Nil},
		"card payment, no dash":   {"PAYMENT  THANK YOU", "credit", 50000, "card_payment", uuid.Nil},
		"payment words on cheque": {"PAYMENT RECEIVED", "chequing", 50000, "", uuid.Nil},
		"outgoing on a card":      {"PAYMENT RECEIVED", "credit", -50000, "", uuid.Nil},
		"payroll":                 {"PAYROLL DEPOSIT ACME CORP", "chequing", 300000, "income", cats["income.salary"]},
		"payroll on a card":       {"PAYROLL", "credit", 300000, "", uuid.Nil},
		"monthly fee":             {"MONTHLY FEE", "chequing", -1500, "fee", cats["other.bank_fees"]},
		"service charge":          {"SERVICE CHARGE - E-TRANSFER", "savings", -150, "fee", cats["other.bank_fees"]},
		"fee credited back":       {"MONTHLY FEE REBATE", "chequing", 1500, "", uuid.Nil},
		"interest":                {"INTEREST CHARGE PURCHASES", "credit", -2310, "interest", uuid.Nil},
		"interest paid":           {"INTEREST PAID", "savings", 120, "interest", uuid.Nil},
		"interest inside a name":  {"BLUE INTEREST CAFE", "credit", -500, "", uuid.Nil},
		"atm":                     {"ATM WITHDRAWAL 4412", "chequing", -6000, "", cats["other.cash"]},
		"abm":                     {"ABM WITHDRAWAL", "chequing", -2000, "", cats["other.cash"]},
		"unknown":                 {"SOME SHOP", "credit", -999, "", uuid.Nil},
	} {
		kind, cat := decide(tc.desc, tc.account, tc.cents)
		if kind != tc.kind || cat != tc.category {
			t.Errorf("%s: kind %q category %v, want %q %v", name, kind, cat, tc.kind, tc.category)
		}
	}
}

func TestEditedSeedRuleDropsHiddenAccountKind(t *testing.T) {
	e := newSetupEnv(t)
	var payroll Rule
	for _, r := range e.rules(t) {
		if r.Pattern == "PAYROLL" {
			payroll = r
		}
	}
	e.do(t, "PUT", "/api/rules/"+payroll.Id.String(), `{"matchType":"contains","pattern":"PAYROLL","kind":"income","applyToPast":false}`, 200, nil)
	var kind *string
	_ = e.a.pool.QueryRow(t.Context(), `SELECT account_kind FROM rule WHERE id = $1`, payroll.Id).Scan(&kind)
	if kind != nil {
		t.Fatalf("account_kind still %q", *kind)
	}
}

func TestEditingUnderAnArchivedParentOrCategoryStillWorks(t *testing.T) {
	e := newSetupEnv(t)
	cs := e.categories(t)
	coffee := categoryByKey(cs, "food.coffee")
	var r Rule
	e.do(t, "POST", "/api/rules", `{"matchType":"merchant","pattern":"X","categoryId":"`+coffee.Id.String()+`","applyToPast":false}`, 201, &r)
	// Archive the category's rule-free siblings and parent chain is not needed:
	// archive coffee after dropping the rule's use is impossible, so archive in SQL.
	if _, err := e.a.pool.Exec(t.Context(), `UPDATE category SET archived_at = now() WHERE id = $1`, coffee.Id); err != nil {
		t.Fatal(err)
	}
	e.do(t, "PUT", "/api/rules/"+r.Id.String(), `{"matchType":"merchant","pattern":"Y","categoryId":"`+coffee.Id.String()+`","applyToPast":false}`, 200, nil)
	e.do(t, "PUT", "/api/categories/"+coffee.Id.String(), `{"name":"Cafés","kind":"spend","parentId":"`+coffee.ParentId.String()+`"}`, 200, nil)
}

// A household created before a seed category existed gets it at the next start,
// and a category the user made by hand with the same name is left alone.
func TestEnsureDefaultsAddsNewSeedsWithoutCollisions(t *testing.T) {
	e := newSetupEnv(t)
	ctx := t.Context()
	// Make the household look older than the personal-care and pets seeds.
	for _, k := range []string{"personal_care", "pets"} {
		if _, err := e.a.pool.Exec(ctx, `DELETE FROM category WHERE household_id = $1 AND key LIKE $2`, e.hh, k+".%"); err != nil {
			t.Fatal(err)
		}
		if _, err := e.a.pool.Exec(ctx, `DELETE FROM category WHERE household_id = $1 AND key = $2`, e.hh, k); err != nil {
			t.Fatal(err)
		}
	}
	e.do(t, "POST", "/api/categories", `{"name":"Pets","kind":"spend","colorSlot":3}`, 201, nil)
	if err := ledger.New(ledger.Config{Pool: e.a.pool}).EnsureAllDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	cs := e.categories(t)
	if c := categoryByKey(cs, "personal_care.beauty_cosmetics"); c.Name != "Beauty & cosmetics" {
		t.Fatalf("beauty seed missing: %+v", c)
	}
	var pets int
	for _, c := range cs {
		if c.Name == "Pets" && c.ParentId == nil {
			pets++
		}
	}
	if pets != 1 {
		t.Fatalf("%d top-level Pets categories", pets)
	}
}
