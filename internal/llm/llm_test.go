package llm_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/riverqueue/river"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/llm"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

// fake is a provider that records every request body and answers by a script.
type fake struct {
	*httptest.Server
	mu     sync.Mutex
	bodies [][]byte
	auth   []string
	// reply decides the answer for request n (0-based): status and body.
	reply func(n int, req map[string]any) (int, string)
}

func newFake(t *testing.T, reply func(n int, req map[string]any) (int, string)) *fake {
	t.Helper()
	f := &fake{reply: reply}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		n := len(f.bodies)
		f.bodies = append(f.bodies, b)
		f.auth = append(f.auth, r.Header.Get("Authorization"))
		f.mu.Unlock()
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req map[string]any
		_ = json.Unmarshal(b, &req)
		code, body := f.reply(n, req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.bodies) }

// completion wraps a model answer in a chat-completions envelope.
func completion(content string) string {
	b, _ := json.Marshal(map[string]any{
		"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
		"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 20},
	})
	return string(b)
}

// userPayload decodes the user message of a captured request.
func userPayload(t *testing.T, body []byte) (cats []string, merchants []map[string]any) {
	t.Helper()
	var req struct {
		Messages []struct{ Role, Content string }
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatal(err)
	}
	var p struct {
		Categories []string
		Merchants  []map[string]any
	}
	if err := json.Unmarshal([]byte(req.Messages[1].Content), &p); err != nil {
		t.Fatal(err)
	}
	return p.Categories, p.Merchants
}

// answerBy builds a reply that categorises every asked merchant whose name
// has the given prefix as cat.
func answerAll(cat string) func(int, map[string]any) (int, string) {
	return func(_ int, req map[string]any) (int, string) {
		msgs := req["messages"].([]any)
		var p struct{ Merchants []struct{ ID int } }
		_ = json.Unmarshal([]byte(msgs[1].(map[string]any)["content"].(string)), &p)
		items := []string{}
		for _, m := range p.Merchants {
			items = append(items, fmt.Sprintf(`{"id":%d,"category":%q,"confidence":0.9}`, m.ID, cat))
		}
		return 200, completion(`{"items":[` + strings.Join(items, ",") + `]}`)
	}
}

type env struct {
	pool        *pgxpool.Pool
	st          *settings.Store
	hh          uuid.UUID
	acct        uuid.UUID
	imp         uuid.UUID
	categorised []uuid.UUID
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := testdb.New(t)
	st, err := settings.NewStore(pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := &env{pool: pool, st: st}
	e.hh, e.acct, e.imp = e.household(t, "Everyday Chequing 4321")
	return e
}

// household creates a seeded household with one account and one import.
func (e *env) household(t *testing.T, accountName string) (hh, acct, imp uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	hh, acct, imp, file := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	err := pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error {
		for _, s := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO household (id, name) VALUES ($1, 'Test household')`, []any{hh}},
			{`INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, $3, 'chequing')`, []any{acct, hh, accountName}},
			{
				`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'text/csv', 1, 'web')`,
				[]any{file, hh, strings.Repeat("a", 64)},
			},
			{`INSERT INTO import (id, household_id, file_id, account_id) VALUES ($1, $2, $3, $4)`, []any{imp, hh, file, acct}},
		} {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return err
			}
		}
		return ledger.EnsureDefaults(ctx, tx, hh)
	})
	if err != nil {
		t.Fatal(err)
	}
	return hh, acct, imp
}

// txn adds a merchant (by display name) and one transaction on it.
func (e *env) txn(t *testing.T, hh, acct, imp uuid.UUID, display, kind string, cents int64, desc string) uuid.UUID {
	t.Helper()
	ctx := t.Context()
	m, id := uuid.New(), uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, $3, $4)`,
		m, hh, strings.ToUpper(display), display); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind)
		VALUES ($1, $2, $3, $4, $5, '2026-11-14', $6, $7, $8, $9)`, id, hh, acct, imp, id.String(), cents, desc, m, kind); err != nil {
		t.Fatal(err)
	}
	return m
}

func (e *env) set(t *testing.T, key string, v any) {
	t.Helper()
	raw, _ := json.Marshal(v)
	if err := e.st.Set(t.Context(), key, raw, nil); err != nil {
		t.Fatal(err)
	}
}

func (e *env) svc(endpoints map[string]string) *llm.Service {
	return llm.New(llm.Config{
		Pool: e.pool, Settings: e.st, Endpoints: endpoints, HTTPClient: &http.Client{Timeout: 5 * time.Second},
		Categorise: func(_ context.Context, hh uuid.UUID) error { e.categorised = append(e.categorised, hh); return nil },
	})
}

type suggestion struct {
	Category *uuid.UUID
	Conf     *float32
	At       *time.Time
}

func (e *env) suggestion(t *testing.T, m uuid.UUID) (suggestion, string) {
	t.Helper()
	var s suggestion
	var name *string
	err := e.pool.QueryRow(t.Context(), `SELECT m.suggested_category_id, m.suggested_confidence, m.suggested_at, c.name
		FROM merchant m LEFT JOIN category c ON c.id = m.suggested_category_id WHERE m.id = $1`, m).
		Scan(&s.Category, &s.Conf, &s.At, &name)
	if err != nil {
		t.Fatal(err)
	}
	if name == nil {
		return s, ""
	}
	return s, *name
}

func (e *env) calls(t *testing.T) (total int, errs []string) {
	t.Helper()
	rows, err := e.pool.Query(t.Context(), `SELECT provider || ':' || error FROM llm_call ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		errs = append(errs, s)
	}
	return len(errs), errs
}

func TestNoKeyDoesNothing(t *testing.T) {
	e := newEnv(t)
	m := e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee", "spend", -450, "BLUE DOOR COFFEE")
	s := e.svc(nil)
	if err := s.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if sg, _ := e.suggestion(t, m); sg.At != nil {
		t.Fatal("merchant must stay waiting without a key")
	}
	if n, _ := e.calls(t); n != 0 {
		t.Fatalf("calls = %d", n)
	}
	if err := s.Enqueue(t.Context(), e.hh); err != nil { // no jobs client: must not be touched
		t.Fatal(err)
	}
	if err := s.RunNow(adminCtx(t)); err == nil {
		t.Fatal("run now without a provider must say so")
	}
}

// The privacy limit. The request body must hold exactly the masked merchant
// names and the category names, and none of the transaction data around them.
func TestRequestBodyHoldsOnlyWhatMayBeSent(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	// Data that must never leave: names, amounts, dates, accounts.
	if _, err := e.pool.Exec(ctx, `INSERT INTO person (id, household_id, display_name) VALUES ($1, $2, 'Dana Quillfeather')`, uuid.New(), e.hh); err != nil {
		t.Fatal(err)
	}
	ok1 := e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee 4417", "spend", -451299, "BLUE DOOR COFFEE 4417 TORONTO ON 2026-11-14 REF 8812734")
	ok2 := e.txn(t, e.hh, e.acct, e.imp, "Harbour Hardware", "spend", -777123, "HARBOUR HARDWARE")
	eTransfer := e.txn(t, e.hh, e.acct, e.imp, "INTERAC E-TRANSFER Maribel Oyelaran", "spend", -50000, "INTERAC E-TRANSFER SENT Maribel Oyelaran")
	incoming := e.txn(t, e.hh, e.acct, e.imp, "Payroll Zephyrtech Corp", "income", 312345, "PAYROLL ZEPHYRTECH CORP")
	transfer := e.txn(t, e.hh, e.acct, e.imp, "Transfer To Savings Jonquil", "transfer", -100000, "TRANSFER TO SAVINGS")
	payment := e.txn(t, e.hh, e.acct, e.imp, "Payment Thank You Glimmerbank", "card_payment", -90000, "PAYMENT THANK YOU")
	toPerson := e.txn(t, e.hh, e.acct, e.imp, "Payment To Brunhilda Okonkwo", "spend", -2500, "PAYMENT TO BRUNHILDA OKONKWO")
	cheque := e.txn(t, e.hh, e.acct, e.imp, "Cheque 0042 Rosalind Pemberton", "spend", -9000, "CHEQUE 0042 ROSALIND PEMBERTON")
	withEmail := e.txn(t, e.hh, e.acct, e.imp, "Pay jo.bloggs@example.org Cafe", "spend", -1500, "PAY")

	f := newFake(t, answerAll("Food > Coffee"))
	e.set(t, "llm.gemini_api_key", "secret-key-123")
	if err := e.svc(map[string]string{"gemini": f.URL}).Suggest(ctx, e.hh); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatalf("requests = %d, want 1", f.count())
	}
	body := f.bodies[0]
	if f.auth[0] != "Bearer secret-key-123" {
		t.Fatalf("auth header %q", f.auth[0])
	}

	// The whole body, parsed: only these top-level fields, the prompt, the
	// schema, and a user message of exactly categories and {id, name} pairs.
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		t.Fatal(err)
	}
	for k := range top {
		switch k {
		case "model", "messages", "temperature", "response_format":
		default:
			t.Fatalf("unexpected top-level field %q", k)
		}
	}
	cats, merchants := userPayload(t, body)
	var userRaw map[string]json.RawMessage
	var req struct{ Messages []struct{ Content string } }
	_ = json.Unmarshal(body, &req)
	_ = json.Unmarshal([]byte(req.Messages[1].Content), &userRaw)
	if len(userRaw) != 2 {
		t.Fatalf("user payload fields = %d, want categories and merchants", len(userRaw))
	}
	got := map[string]bool{}
	for _, m := range merchants {
		if len(m) != 2 {
			t.Fatalf("merchant item has fields %v, want id and name only", m)
		}
		got[m["name"].(string)] = true
	}
	want := map[string]bool{"Blue Door Coffee ####": true, "Harbour Hardware": true, "Pay Cafe": true}
	if len(got) != len(want) {
		t.Fatalf("merchants sent = %v, want %v", got, want)
	}
	for k := range want {
		if !got[k] {
			t.Fatalf("merchants sent = %v, want %v", got, want)
		}
	}
	for _, c := range cats {
		if strings.ContainsAny(c, "0123456789") {
			t.Fatalf("category %q", c)
		}
	}
	if !contains(cats, "Food > Coffee") {
		t.Fatalf("categories = %v", cats)
	}

	// And nothing else from the ledger appears anywhere in the bytes.
	for _, secret := range []string{
		"451299", "4512.99", "777123", "7771.23", "50000", "312345", "3123.45", // amounts
		"2026", "11-14", "REF 8812734", "8812734", "4417", // dates, refs, store numbers
		"Everyday Chequing", "4321", // account
		"Dana", "Quillfeather", "Brunhilda", "Okonkwo", "Rosalind", "Pemberton", "Maribel", "Oyelaran", "INTERAC", // people
		"Zephyrtech", "Jonquil", "Glimmerbank", "PAYROLL", // incoming, transfers, payments
		"jo.bloggs", "example.org", "TORONTO", e.hh.String(), e.acct.String(), // address, place, ids
		"secret-key-123",
	} {
		if strings.Contains(strings.ToLower(string(body)), strings.ToLower(secret)) {
			t.Errorf("request body contains %q", secret)
		}
	}

	// The merchants that must not be asked about stay waiting; the others are answered.
	for _, m := range []uuid.UUID{eTransfer, incoming, transfer, payment, toPerson, cheque} {
		if sg, _ := e.suggestion(t, m); sg.At != nil {
			t.Error("a merchant that must never be sent was marked as asked")
		}
	}
	for _, m := range []uuid.UUID{ok1, ok2, withEmail} {
		if sg, name := e.suggestion(t, m); sg.At == nil || name != "Coffee" {
			t.Errorf("suggestion = %v %q", sg, name)
		}
	}
	if len(e.categorised) != 1 || e.categorised[0] != e.hh {
		t.Fatalf("categorise step ran for %v", e.categorised)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestMaskName(t *testing.T) {
	for in, want := range map[string]string{
		"STORE 1234 CITY":        "STORE #### CITY",
		"a  b\tc":                "a b c",
		"mail me@x.org now":      "mail now",
		strings.Repeat("x", 100): strings.Repeat("x", 60),
		"CAFÉ 12":                "CAFÉ ##",
	} {
		if got := llm.MaskName(in); got != want {
			t.Errorf("MaskName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFallsBackThroughProviders(t *testing.T) {
	e := newEnv(t)
	m := e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee", "spend", -450, "x")
	gemini := newFake(t, func(int, map[string]any) (int, string) { return 429, `{"error":"quota for Blue Door Coffee"}` })
	groq := newFake(t, func(int, map[string]any) (int, string) { return 500, "boom" })
	custom := newFake(t, answerAll("Food > Groceries"))
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.groq_api_key", "q")
	e.set(t, "llm.custom_base_url", custom.URL)
	e.set(t, "llm.custom_model", "llama")
	s := e.svc(map[string]string{"gemini": gemini.URL, "groq": groq.URL})
	if err := s.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if sg, name := e.suggestion(t, m); sg.At == nil || name != "Groceries" {
		t.Fatalf("suggestion %v %q", sg, name)
	}
	_, errs := e.calls(t)
	want := []string{"gemini:http_429", "groq:http_500", "custom:"}
	if strings.Join(errs, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", errs, want)
	}
	// The failure text is never stored.
	st, err := s.Status(adminCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.RecentErrors) != 2 || st.Today.Calls != 3 || st.Today.Failed != 2 || st.Today.Merchants != 1 || st.PendingMerchants != 0 {
		t.Fatalf("status = %+v", st)
	}
	if st.LastOKAt == nil || st.LastErrorAt == nil || !st.LastErrorAt.Before(*st.LastOKAt) && !st.LastErrorAt.Equal(*st.LastOKAt) {
		t.Fatalf("last outcomes: ok %v error %v", st.LastOKAt, st.LastErrorAt)
	}
}

func TestInvalidOutputFallsBackAndNothingIsStored(t *testing.T) {
	e := newEnv(t)
	m := e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee", "spend", -450, "x")
	bad := newFake(t, func(int, map[string]any) (int, string) { return 200, completion("this is not json") })
	invented := newFake(t, answerAll("Quantum Pastries"))
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.groq_api_key", "q")
	s := e.svc(map[string]string{"gemini": bad.URL, "groq": invented.URL})
	if err := s.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if sg, _ := e.suggestion(t, m); sg.At != nil {
		t.Fatal("nothing valid came back: the merchant must stay waiting")
	}
	_, errs := e.calls(t)
	if strings.Join(errs, ",") != "gemini:invalid_output,groq:invalid_output" {
		t.Fatalf("calls = %v", errs)
	}
	if len(e.categorised) != 0 {
		t.Fatal("categorise must not run when nothing was stored")
	}
}

func TestPartlyValidAnswerKeepsTheValidPart(t *testing.T) {
	e := newEnv(t)
	a := e.txn(t, e.hh, e.acct, e.imp, "Alpha Coffee", "spend", -450, "x")
	b := e.txn(t, e.hh, e.acct, e.imp, "Beta Mystery", "spend", -450, "x")
	c := e.txn(t, e.hh, e.acct, e.imp, "Gamma Gas", "spend", -450, "x")
	f := newFake(t, func(int, map[string]any) (int, string) {
		return 200, completion(`{"items":[
			{"id":1,"category":"Food > Coffee","confidence":0.8},
			{"id":2,"category":"Made Up > Thing","confidence":0.9},
			{"id":99,"category":"Food > Coffee","confidence":0.9},
			{"id":3,"category":"Transport > Gas","confidence":1.5}]}`)
	})
	e.set(t, "llm.gemini_api_key", "g")
	if err := e.svc(map[string]string{"gemini": f.URL}).Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if sg, name := e.suggestion(t, a); name != "Coffee" || sg.Conf == nil || *sg.Conf < 0.79 || *sg.Conf > 0.81 {
		t.Fatalf("a: %v %q", sg, name)
	}
	// Asked, but no valid answer: recorded as asked with no category, never asked again.
	for _, m := range []uuid.UUID{b, c} {
		if sg, name := e.suggestion(t, m); sg.At == nil || sg.Category != nil || name != "" {
			t.Fatalf("unanswered merchant: %v %q", sg, name)
		}
	}
	if f.count() != 1 {
		t.Fatalf("requests = %d", f.count())
	}
}

func TestDailyCapAndBatches(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 5; i++ {
		e.txn(t, e.hh, e.acct, e.imp, fmt.Sprintf("Shop %c", 'A'+i), "spend", -100, "x")
	}
	f := newFake(t, answerAll("Food > Coffee"))
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.batch_size", 2)
	e.set(t, "llm.max_calls_per_day", 2)
	s := e.svc(map[string]string{"gemini": f.URL})
	if err := s.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 {
		t.Fatalf("requests = %d, want the cap of 2", f.count())
	}
	st, _ := s.Status(adminCtx(t))
	if st.PendingMerchants != 1 {
		t.Fatalf("pending = %d, want 1 left over", st.PendingMerchants)
	}
	// Failed calls count too.
	if err := s.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 {
		t.Fatalf("requests after cap = %d", f.count())
	}
	// A later day starts again.
	later := llm.New(llm.Config{
		Pool: e.pool, Settings: e.st, Endpoints: map[string]string{"gemini": f.URL},
		Now: func() time.Time { return time.Now().Add(48 * time.Hour) },
	})
	if err := later.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if f.count() != 3 {
		t.Fatalf("requests next day = %d", f.count())
	}
}

func TestOnlyTheHouseholdsOwnMerchants(t *testing.T) {
	e := newEnv(t)
	hh2, acct2, imp2 := e.household(t, "Other Savings")
	mine := e.txn(t, e.hh, e.acct, e.imp, "Mine Coffee", "spend", -100, "x")
	theirs := e.txn(t, hh2, acct2, imp2, "Theirs Secret Shop", "spend", -100, "x")
	f := newFake(t, answerAll("Food > Coffee"))
	e.set(t, "llm.gemini_api_key", "g")
	if err := e.svc(map[string]string{"gemini": f.URL}).Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(f.bodies[0]), "Theirs") {
		t.Fatal("another household's merchant was sent")
	}
	if sg, _ := e.suggestion(t, mine); sg.At == nil {
		t.Fatal("own merchant not answered")
	}
	if sg, _ := e.suggestion(t, theirs); sg.At != nil {
		t.Fatal("another household's merchant was touched")
	}
}

func TestDisabledSendsNothing(t *testing.T) {
	e := newEnv(t)
	e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee", "spend", -450, "x")
	f := newFake(t, answerAll("Food > Coffee"))
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.enabled", false)
	if err := e.svc(map[string]string{"gemini": f.URL}).Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if f.count() != 0 {
		t.Fatal("disabled but called")
	}
}

func TestAdminTestRecordsAndReports(t *testing.T) {
	e := newEnv(t)
	good := newFake(t, answerAll("Food > Sub 1"))
	bad := newFake(t, func(int, map[string]any) (int, string) { return 503, "" })
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.groq_api_key", "q")
	s := e.svc(map[string]string{"gemini": good.URL, "groq": bad.URL})
	rs, err := s.Test(adminCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || !rs[0].OK || rs[1].OK || rs[1].Error != "http_503" {
		t.Fatalf("results = %+v", rs)
	}
	// The test body names only the made-up merchant.
	if strings.Contains(string(good.bodies[0]), "Everyday") || !strings.Contains(string(good.bodies[0]), "BLUE DOOR COFFEE ROASTERS") {
		t.Fatal("unexpected test body")
	}
}

func adminCtx(t *testing.T) context.Context {
	t.Helper()
	return identity.WithPrincipal(t.Context(), &identity.Principal{
		UserID: uuid.New(), Status: identity.StatusActive, IsAdmin: true, AdminFresh: true,
	})
}

func TestAdminOperationsNeedAnAdmin(t *testing.T) {
	e := newEnv(t)
	s := e.svc(nil)
	member := identity.WithPrincipal(t.Context(), &identity.Principal{UserID: uuid.New(), Status: identity.StatusActive, HouseholdID: e.hh})
	if _, err := s.Status(member); err == nil {
		t.Error("status for a non-admin")
	}
	if _, err := s.Test(member); err == nil {
		t.Error("test for a non-admin")
	}
	if err := s.RunNow(member); err == nil {
		t.Error("run now for a non-admin")
	}
}

func TestJobsAreQueuedOncePerHousehold(t *testing.T) {
	e := newEnv(t)
	hh2, _, _ := e.household(t, "Other")
	w := llm.NewWorker()
	jc, err := jobs.New(jobs.Deps{Pool: e.pool, Settings: e.st, Workers: []func(*river.Workers) error{w.Workers()}})
	if err != nil {
		t.Fatal(err)
	}
	e.set(t, "llm.gemini_api_key", "g")
	s := llm.New(llm.Config{Pool: e.pool, Settings: e.st, Jobs: jc, Worker: w})
	for range 2 {
		if err := s.Enqueue(t.Context(), e.hh); err != nil {
			t.Fatal(err)
		}
	}
	count := func() (n int) {
		_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'llm.suggest'`).Scan(&n)
		return n
	}
	if count() != 1 {
		t.Fatalf("jobs = %d, want 1", count())
	}
	if err := s.RunNow(adminCtx(t)); err != nil {
		t.Fatal(err)
	}
	if count() != 2 {
		t.Fatalf("jobs = %d, want one per household (%s)", count(), hh2)
	}
	var audits int
	_ = e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_event WHERE action = 'llm.run'`).Scan(&audits)
	if audits != 1 {
		t.Fatalf("audit events = %d", audits)
	}
}

func TestRetentionSweepsOldCalls(t *testing.T) {
	e := newEnv(t)
	for _, age := range []int{1, 400} {
		if _, err := e.pool.Exec(t.Context(), `INSERT INTO llm_call (time, provider, model, purpose) VALUES (now() - make_interval(days => $1), 'gemini', 'm', 'suggest')`, age); err != nil {
			t.Fatal(err)
		}
	}
	sw := llm.Sweepers(e.pool)[0]
	n, err := sw.Sweep(t.Context(), time.Now().AddDate(0, 0, -180))
	if err != nil || n != 1 {
		t.Fatalf("swept %d, %v", n, err)
	}
}

func TestTimeoutFallsBack(t *testing.T) {
	e := newEnv(t)
	m := e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee", "spend", -450, "x")
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(slow.Close)
	ok := newFake(t, answerAll("Food > Coffee"))
	e.set(t, "llm.gemini_api_key", "g")
	e.set(t, "llm.groq_api_key", "q")
	s := llm.New(llm.Config{
		Pool: e.pool, Settings: e.st, Endpoints: map[string]string{"gemini": slow.URL, "groq": ok.URL},
		HTTPClient: &http.Client{Timeout: 100 * time.Millisecond},
	})
	if err := s.Suggest(t.Context(), e.hh); err != nil {
		t.Fatal(err)
	}
	if sg, _ := e.suggestion(t, m); sg.At == nil {
		t.Fatal("fallback did not answer")
	}
	if _, errs := e.calls(t); strings.Join(errs, ",") != "gemini:timeout,groq:" {
		t.Fatalf("calls = %v", errs)
	}
}

func TestHTTP400FallsBackToJSONModeAndSurfacesMessage(t *testing.T) {
	e := newEnv(t)
	e.set(t, "llm.groq_api_key", "sekret-key")
	// Schema request refused with an error echoing the key; JSON mode works.
	f := newFake(t, func(n int, req map[string]any) (int, string) {
		rf, _ := req["response_format"].(map[string]any)
		if rf["type"] == "json_schema" {
			return 400, `{"error":{"message":"bad schema   for sekret-key\nplease fix","type":"invalid_request_error","code":"invalid_json_schema"}}`
		}
		return answerAll("Food > Sub 1")(n, req)
	})
	s := e.svc(map[string]string{"groq": f.URL})
	rs, err := s.Test(adminCtx(t))
	if err != nil || len(rs) != 1 || !rs[0].OK || f.count() != 2 {
		t.Fatalf("results = %+v err=%v calls=%d", rs, err, f.count())
	}
	st, err := s.Status(adminCtx(t))
	if err != nil || len(st.RecentErrors) != 1 {
		t.Fatalf("status = %+v err=%v", st, err)
	}
	if got, want := st.RecentErrors[0].Error, "http_400: invalid_json_schema: bad schema for [redacted] please fix"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
}

func TestRetiredSavedModelIsReplaced(t *testing.T) {
	e := newEnv(t)
	e.set(t, "llm.groq_api_key", "q")
	e.set(t, "llm.groq_model", "llama-3.1-8b-instant")
	f := newFake(t, answerAll("Food > Sub 1"))
	s := e.svc(map[string]string{"groq": f.URL})
	if _, err := s.Test(adminCtx(t)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(f.bodies[0]), `"model":"`+llm.DefaultGroqModel+`"`) {
		t.Fatalf("body = %s", f.bodies[0])
	}
}

func TestAskAgainReopensOnlyUnansweredMerchantsWithSpending(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()
	noFit := e.txn(t, e.hh, e.acct, e.imp, "Lumen Beauty Bar", "spend", -2500, "LUMEN BEAUTY BAR")
	answered := e.txn(t, e.hh, e.acct, e.imp, "Blue Door Coffee", "spend", -450, "BLUE DOOR COFFEE")
	e.set(t, "llm.gemini_api_key", "g")
	// Both were asked; only one got a category.
	cat := uuid.Nil
	if err := e.pool.QueryRow(ctx, `SELECT id FROM category WHERE household_id = $1 AND key = 'food.coffee'`, e.hh).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	for m, c := range map[uuid.UUID]*uuid.UUID{noFit: nil, answered: &cat} {
		if _, err := e.pool.Exec(ctx, `UPDATE merchant SET suggested_at = now(), suggested_category_id = $2 WHERE id = $1`, m, c); err != nil {
			t.Fatal(err)
		}
	}
	w := llm.NewWorker()
	jc, err := jobs.New(jobs.Deps{Pool: e.pool, Settings: e.st, Workers: []func(*river.Workers) error{w.Workers()}})
	if err != nil {
		t.Fatal(err)
	}
	s := llm.New(llm.Config{Pool: e.pool, Settings: e.st, Jobs: jc, Worker: w})
	member := identity.WithPrincipal(ctx, &identity.Principal{UserID: uuid.New(), Status: identity.StatusActive, HouseholdID: e.hh})
	n, err := s.AskAgain(member)
	if err != nil || n != 1 {
		t.Fatalf("reopened %d, %v; want 1", n, err)
	}
	if sg, _ := e.suggestion(t, noFit); sg.At != nil {
		t.Fatal("the unanswered merchant was not reopened")
	}
	if sg, _ := e.suggestion(t, answered); sg.At == nil {
		t.Fatal("an answered merchant was reopened")
	}
	if n, err := s.AskAgain(member); err != nil || n != 0 {
		t.Fatalf("second call reopened %d, %v", n, err)
	}
}
