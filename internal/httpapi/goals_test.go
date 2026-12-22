package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// TestGoalsEndpoints sets, reads and removes goals over HTTP: field mapping,
// empty arrays instead of null, validation and 404 for an unknown id.
func TestGoalsEndpoints(t *testing.T) {
	a := newApp(t)
	a.idp.id = alexID
	a.signIn(t, "/")
	if rec := a.call(t, http.MethodPost, "/api/household", `{"name":"Home"}`); rec.Code != http.StatusCreated {
		t.Fatalf("create household: %d %s", rec.Code, rec.Body)
	}
	rec := a.call(t, http.MethodGet, "/api/goals", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "null") {
		t.Fatalf("empty goals: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, http.MethodGet, "/api/goals?month=2025-13", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("bad month: %d", rec.Code)
	}
	if rec := a.call(t, http.MethodPut, "/api/goals", `{"kind":"kept_pct"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("missing target: %d %s", rec.Code, rec.Body)
	}

	rec = a.call(t, http.MethodPut, "/api/goals", `{"kind":"kept_pct","targetPct":25}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	var g struct {
		ID        string `json:"id"`
		Kind      string `json:"kind"`
		TargetPct int    `json:"targetPct"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil || g.Kind != "kept_pct" || g.TargetPct != 25 || g.ID == "" {
		t.Fatalf("goal = %+v (%v)", g, err)
	}
	rec = a.call(t, http.MethodGet, "/api/goals", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), g.ID) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, http.MethodDelete, "/api/goals/"+g.ID, ""); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, http.MethodDelete, "/api/goals/"+g.ID, ""); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: %d %s", rec.Code, rec.Body)
	}
}
