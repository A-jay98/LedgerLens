package admin

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the zone test must not depend on the host's tz files

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func mustExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

type telemetryHousehold struct{ hh, acct uuid.UUID }

func newTelemetryHousehold(t *testing.T, pool *pgxpool.Pool) telemetryHousehold {
	t.Helper()
	h := telemetryHousehold{hh: uuid.New(), acct: uuid.New()}
	mustExec(t, pool, `INSERT INTO household (id, name) VALUES ($1, 'H')`, h.hh)
	mustExec(t, pool, `INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, 'A', 'chequing')`, h.acct, h.hh)
	return h
}

// importWith adds an import and returns its id.
func (h telemetryHousehold) importWith(t *testing.T, pool *pgxpool.Pool, parser, status string, ocr bool) uuid.UUID {
	t.Helper()
	file, imp := uuid.New(), uuid.New()
	mustExec(t, pool, `INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'application/pdf', 1, 'web')`,
		file, h.hh, strings.Repeat("a", 32)+strings.ReplaceAll(file.String(), "-", ""))
	mustExec(t, pool, `INSERT INTO import (id, household_id, file_id, account_id, status, parser_id, ocr_used, committed_at, forced_reason)
	        VALUES ($1, $2, $3, $4, $5, $6, $7, CASE WHEN $5 = 'committed' THEN now() END, 'test')`, imp, h.hh, file, h.acct, status, parser, ocr)
	return imp
}

func (h telemetryHousehold) txn(t *testing.T, pool *pgxpool.Pool, imp uuid.UUID, kind string, source *string) {
	t.Helper()
	id, m, cat := uuid.New(), uuid.New(), uuid.New()
	mustExec(t, pool, `INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, ($1::uuid)::text, 'm')`, m, h.hh)
	var catID *uuid.UUID
	if source != nil {
		mustExec(t, pool, `INSERT INTO category (id, household_id, key, name, kind) VALUES ($1, $2, ($1::uuid)::text, ($1::uuid)::text, 'spend')`, cat, h.hh)
		catID = &cat
	}
	mustExec(t, pool, `INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, category_id, category_source)
	        VALUES ($1, $2, $3, $4, ($1::uuid)::text, '2026-01-01', -100, 'd', $5, $6, $7, $8)`, id, h.hh, h.acct, imp, m, kind, catID, source)
}

func TestTelemetry(t *testing.T) {
	pool := testdb.New(t)
	toronto, err := time.LoadLocation("America/Toronto")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-03-10 22:30 in Toronto is already 03-11 in UTC.
	now := time.Date(2026, 3, 10, 22, 30, 0, 0, toronto)
	svc := New(Config{Pool: pool, Now: func() time.Time { return now }})

	// Requests: 23:30 Toronto on the 9th (04:30 UTC on the 10th) belongs to the 9th.
	late9 := time.Date(2026, 3, 9, 23, 30, 0, 0, toronto)
	for i, ms := range []int{10, 20, 30, 40, 100} {
		status := 200
		if i == 4 {
			status = 500
		}
		mustExec(t, pool, `INSERT INTO access_log (time, request_id, method, route, path, status, duration_ms) VALUES ($1, $2, 'GET', '/x', '/x', $3, $4)`,
			late9, uuid.NewString(), status, ms)
	}
	mustExec(t, pool, `INSERT INTO access_log (time, request_id, method, route, path, status, duration_ms) VALUES ($1, 'r', 'GET', '/x', '/x', 200, 5)`, now)
	// Outside the window.
	mustExec(t, pool, `INSERT INTO access_log (time, request_id, method, route, path, status, duration_ms) VALUES ($1, 'old', 'GET', '/x', '/x', 200, 5)`, now.AddDate(0, 0, -30))
	mustExec(t, pool, `INSERT INTO llm_call (time, provider, model, purpose) VALUES ($1, 'p', 'm', 'suggest'), ($1, 'p', 'm', 'test')`, now)

	a := newTelemetryHousehold(t, pool)
	b := newTelemetryHousehold(t, pool)
	imp := a.importWith(t, pool, "amex_ca", "committed", false)
	a.importWith(t, pool, "amex_ca", "unbalanced", true)
	a.importWith(t, pool, "amex_ca", "failed", false)
	a.importWith(t, pool, "amex_ca", "discarded", false)
	a.importWith(t, pool, "", "needs_input", false)
	bimp := b.importWith(t, pool, "ofx", "committed", false)
	for _, src := range []string{"rule", "link", "statement", "llm", "user"} {
		a.txn(t, pool, imp, "spend", &src)
	}
	a.txn(t, pool, imp, "spend", nil)
	a.txn(t, pool, imp, "transfer", nil) // needs no category: not counted
	b.txn(t, pool, bimp, "spend", nil)

	ctx := identity.WithPrincipal(t.Context(), &identity.Principal{
		UserID: uuid.New(), Status: identity.StatusActive, IsAdmin: true, AdminFresh: true, HouseholdID: a.hh,
	})
	got, err := svc.Telemetry(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Days) != 7 || got.Days[6].Day.Format(time.DateOnly) != "2026-03-10" || got.Days[0].Day.Format(time.DateOnly) != "2026-03-04" {
		t.Fatalf("days: %+v", got.Days)
	}
	d9, d10 := got.Days[5], got.Days[6]
	if d9.Requests != 5 || d9.ServerErrors != 1 || d9.P50Ms != 30 || d9.P95Ms != 100 {
		t.Errorf("9th = %+v", d9)
	}
	if d10.Requests != 1 || d10.LLMCalls != 2 {
		t.Errorf("10th = %+v", d10)
	}
	if got.Days[0].Requests != 0 {
		t.Errorf("quiet day not zero: %+v", got.Days[0])
	}
	if len(got.Parsers) != 2 || got.Parsers[0] != (TelemetryParser{ParserID: "amex_ca", Imports: 3, Committed: 1, Held: 1, Failed: 1, OCR: 1}) ||
		got.Parsers[1] != (TelemetryParser{Imports: 1, Held: 1}) {
		t.Errorf("parsers = %+v", got.Parsers)
	}
	if got.Coverage != (TelemetryCoverage{Transactions: 6, ByRule: 2, ByStatement: 1, ByLLM: 1, ByUser: 1, Uncategorised: 1}) {
		t.Errorf("coverage = %+v", got.Coverage)
	}

	// Days is clamped, and an admin without a household still gets the request data.
	noHH := identity.WithPrincipal(t.Context(), &identity.Principal{UserID: uuid.New(), Status: identity.StatusActive, IsAdmin: true, AdminFresh: true})
	big, err := svc.Telemetry(noHH, 1000)
	if err != nil || len(big.Days) != MaxTelemetryDays || len(big.Parsers) != 0 || big.Coverage.Transactions != 0 {
		t.Fatalf("no household: %d days, %+v, %v", len(big.Days), big.Coverage, err)
	}
}
