package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestInsightsEndpoints signs in, adds a few rows and reads the four insights
// endpoints: field mapping, empty arrays instead of null, and bad parameters.
func TestInsightsEndpoints(t *testing.T) {
	a := newApp(t)
	a.idp.id = ajID
	a.signIn(t, "/")
	if rec := a.call(t, http.MethodPost, "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}

	// Nothing imported yet: empty, not null.
	rec := a.call(t, http.MethodGet, "/api/months", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"months":[]}` {
		t.Fatalf("empty months: %d %s", rec.Code, rec.Body)
	}
	for _, p := range []string{"/api/insights/home", "/api/insights/flow", "/api/insights/trends"} {
		if rec := a.call(t, http.MethodGet, p, ""); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "null") {
			t.Errorf("empty %s: %d %s", p, rec.Code, rec.Body)
		}
	}

	var hh, personID uuid.UUID
	ctx := t.Context()
	if err := a.pool.QueryRow(ctx, `SELECT id FROM household`).Scan(&hh); err != nil {
		t.Fatal(err)
	}
	if err := a.pool.QueryRow(ctx, `SELECT id FROM person WHERE household_id = $1`, hh).Scan(&personID); err != nil {
		t.Fatal(err)
	}
	acct, file, imp, mer := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	// The household was seeded with the starting categories when it was created.
	var cat uuid.UUID
	if err := a.pool.QueryRow(ctx, `SELECT id FROM category WHERE household_id = $1 AND key = 'food'`, hh).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, 'Card', 'credit')`, []any{acct, hh}},
		{`INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, 'shop', 'Shop')`, []any{mer, hh}},
		{`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, repeat('d', 64), 'application/pdf', 1, 'web')`, []any{file, hh}},
		{`INSERT INTO import (id, household_id, file_id, account_id, status, period_start, period_end, forced_reason, committed_at)
		  VALUES ($1, $2, $3, $4, 'committed', '2025-03-01', '2025-03-31', 'test', now())`, []any{imp, hh, file, acct}},
		{`INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, category_id, person_id)
		  VALUES (gen_random_uuid(), $1, $2, $3, 'a', '2025-03-04', -2500, 'x', $4, 'spend', $5, $6)`, []any{hh, acct, imp, mer, cat, personID}},
		{`INSERT INTO txn (id, household_id, account_id, import_id, fingerprint, posted_on, amount_cents, description, merchant_id, kind, person_id)
		  VALUES (gen_random_uuid(), $1, $2, $3, 'b', '2025-03-01', 100000, 'y', $4, 'income', $5)`, []any{hh, acct, imp, mer, personID}},
	} {
		if _, err := a.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	var months Months
	get := func(path string, into any) {
		t.Helper()
		rec := a.call(t, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatal(err)
		}
	}
	get("/api/months", &months)
	if len(months.Months) != 1 || months.Months[0].Month != "2025-03" || !months.Months[0].Complete ||
		months.Default == nil || *months.Default != "2025-03" || months.Months[0].CoveredThrough == nil {
		t.Fatalf("months = %+v", months)
	}

	var home HomeSummary
	get("/api/insights/home?personId="+personID.String(), &home)
	if home.Month != "2025-03" || home.Out.Cents != 2500 || home.In.Cents != 100000 || home.Kept.Cents != 97500 ||
		len(home.Categories) != 1 || *home.Categories[0].CategoryId != cat || home.Pace.Day != 31 || len(home.Wins) != 0 {
		t.Fatalf("home = %+v", home)
	}

	var flow FlowSummary
	get("/api/insights/flow?month=2025-03", &flow)
	if flow.IncomeCents != 100000 || flow.SpentCents != 2500 || len(flow.Income) != 1 || flow.Income[0].Name != "Shop" ||
		len(flow.Categories) != 1 || flow.Categories[0].Cents != 2500 || len(flow.Accounts) != 1 || flow.Accounts[0].AccountId != acct ||
		*flow.Accounts[0].TopCategoryId != cat || flow.Accounts[0].Cents != 2500 {
		t.Fatalf("flow = %+v", flow)
	}

	var trends Trends
	get("/api/insights/trends?months=3", &trends)
	if len(trends.Months) != 1 || trends.Months[0].InCents != 100000 || trends.Months[0].OutCents != 2500 || trends.Months[0].KeptCents != 97500 ||
		len(trends.Categories) != 1 || len(trends.Categories[0].Cents) != 1 || trends.Categories[0].Cents[0] != 2500 {
		t.Fatalf("trends = %+v", trends)
	}

	for _, p := range []string{
		"/api/insights/home?month=2025-13",
		"/api/insights/flow?month=March",
		"/api/insights/trends?months=2",
		"/api/insights/home?personId=" + uuid.NewString(), // not a person of this household
	} {
		if rec := a.call(t, http.MethodGet, p, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}
}
