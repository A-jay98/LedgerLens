package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAdminLlmEndpoints(t *testing.T) {
	// Ordinary users are refused.
	u := newApp(t)
	u.idp.id = partnerID
	u.signIn(t, "/")
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/admin/llm"}, {"POST", "/api/admin/llm/test"}, {"POST", "/api/admin/llm/run"},
	} {
		if rec := u.call(t, tc.method, tc.path, ""); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d", tc.method, tc.path, rec.Code)
		}
	}

	a := adminApp(t)
	rec := a.call(t, "GET", "/api/admin/llm", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	var st AdminLlm
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), `"recentErrors":[]`) {
		t.Errorf("no errors must encode as an empty list, got %s", rec.Body)
	}
	if !st.Enabled || len(st.Providers) != 3 || st.Providers[0].Configured || st.PendingMerchants != 0 {
		t.Errorf("status = %+v", st)
	}
	if rec := a.call(t, "POST", "/api/admin/llm/test", ""); rec.Code != http.StatusOK || rec.Body.String() == "" {
		t.Errorf("test: %d %s", rec.Code, rec.Body)
	}
	// Without a key, "Run now" says why instead of queueing nothing.
	if rec := a.call(t, "POST", "/api/admin/llm/run", ""); rec.Code != http.StatusConflict {
		t.Errorf("run without a provider: %d %s", rec.Code, rec.Body)
	}
}
