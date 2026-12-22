package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestBillsEndpoints reads Bills and corrects a series over HTTP: field
// mapping (magnitudes, optional fields), empty arrays instead of null,
// validation and 404 for an unknown id.
func TestBillsEndpoints(t *testing.T) {
	a := newApp(t)
	a.idp.id = alexID
	a.signIn(t, "/")
	if rec := a.call(t, http.MethodPost, "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	rec := a.call(t, http.MethodGet, "/api/insights/bills", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "null") {
		t.Fatalf("empty bills: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, http.MethodGet, "/api/insights/bills?personId="+uuid.NewString(), ""); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown person: %d", rec.Code)
	}

	ctx := context.Background()
	var hh uuid.UUID
	if err := a.pool.QueryRow(ctx, `SELECT id FROM household`).Scan(&hh); err != nil {
		t.Fatal(err)
	}
	acct, mer, series := uuid.New(), uuid.New(), uuid.New()
	for _, s := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO account (id, household_id, name, kind) VALUES ($1, $2, 'Card', 'credit')`, []any{acct, hh}},
		{`INSERT INTO merchant (id, household_id, key, display_name) VALUES ($1, $2, 'streamer', 'Streamer')`, []any{mer, hh}},
		{`INSERT INTO recurring_series (id, household_id, merchant_id, account_id, kind, cadence, last_cents, min_cents, max_cents, first_on, last_on, next_on, occurrences)
		  VALUES ($1, $2, $3, $4, 'subscription', 'yearly', -12000, -12000, -12000, '2023-03-01', '2025-03-01', '2026-03-01', 3)`, []any{series, hh, mer, acct}},
	} {
		if _, err := a.pool.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}

	rec = a.call(t, http.MethodGet, "/api/insights/bills", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("bills: %d %s", rec.Code, rec.Body)
	}
	var b struct {
		Subs   int64 `json:"subscriptionsMonthlyCents"`
		Series []struct {
			ID      string `json:"id"`
			Name    string `json:"name"`
			Kind    string `json:"kind"`
			Amount  int64  `json:"amountCents"`
			Monthly int64  `json:"monthlyCents"`
			IsNew   bool   `json:"isNew"`
			History []int  `json:"history"`
		} `json:"series"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || len(b.Series) != 1 {
		t.Fatalf("bills = %s (%v)", rec.Body, err)
	}
	if s := b.Series[0]; s.ID != series.String() || s.Name != "Streamer" || s.Amount != 12000 || s.Monthly != 1000 || !s.IsNew || s.History == nil {
		t.Fatalf("series = %+v", s)
	}
	if b.Subs != 1000 {
		t.Errorf("subscriptions monthly = %d, yearly counts as 1/12", b.Subs)
	}

	path := "/api/recurring/" + series.String()
	for body, want := range map[string]int{`{}`: http.StatusBadRequest, `{"status":"ended"}`: http.StatusBadRequest, `{"kind":"income"}`: http.StatusBadRequest, `{"extra":1}`: http.StatusBadRequest} {
		if rec := a.call(t, http.MethodPatch, path, body); rec.Code != want {
			t.Errorf("PATCH %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := a.call(t, http.MethodPatch, "/api/recurring/"+uuid.NewString(), `{"status":"cancelled"}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown id: %d", rec.Code)
	}
	rec = a.call(t, http.MethodPatch, path, `{"kind":"bill","status":"cancelled"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"cancelled"`) || !strings.Contains(rec.Body.String(), `"kind":"bill"`) {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body)
	}
}
