package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/riverqueue/river"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/jobs"
)

var partnerID = identity.Identity{Subject: "p", Email: "p@example.test", Name: "Partner", Groups: []string{"ledgerlens_users"}}

func adminApp(t *testing.T) *app {
	t.Helper()
	a := newApp(t)
	a.idp.id = alexID
	a.signIn(t, "/")
	return a
}

func TestAdminRoutesRefuseOrdinaryUsers(t *testing.T) {
	a := newApp(t)
	a.idp.id = partnerID
	a.signIn(t, "/")
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/admin/overview"},
		{"GET", "/api/admin/logs"},
		{"GET", "/api/admin/settings"},
		{"PUT", "/api/admin/settings/log.level"},
		{"POST", "/api/admin/jobs/1/cancel"},
	} {
		body := ""
		if tc.method == "PUT" {
			body = `{"value":"debug"}`
		}
		if rec := a.call(t, tc.method, tc.path, body); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d", tc.method, tc.path, rec.Code)
		}
	}
}

func TestAdminOverview(t *testing.T) {
	a := adminApp(t)
	rec := a.call(t, "GET", "/api/admin/overview", "")
	if rec.Code != 200 {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body)
	}
	var o AdminOverview
	if err := json.Unmarshal(rec.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if o.Version == "" || o.Users.Total != 1 || o.Users.Admins != 1 || o.Users.ActiveSessions != 1 || o.Users.Pending != 1 {
		t.Errorf("overview = %+v", o)
	}
	if o.DataDisk == nil || o.DataDisk.TotalBytes <= 0 || o.Backup.Configured {
		t.Errorf("disk/backup = %+v %+v", o.DataDisk, o.Backup)
	}
}

func TestAdminSettings(t *testing.T) {
	a := adminApp(t)
	list := func() map[string]Setting {
		rec := a.call(t, "GET", "/api/admin/settings", "")
		var out struct{ Settings []Setting }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		m := map[string]Setting{}
		for _, s := range out.Settings {
			m[s.Key] = s
		}
		return m
	}
	if s := list()["log.level"]; s.IsSet || s.Value != "info" || s.Options == nil {
		t.Fatalf("log.level before = %+v", s)
	}

	for _, tc := range []struct{ key, body, code string }{
		{"log.level", `{"value":"loud"}`, CodeInvalidValue},
		{"log.level", `{"value":7}`, CodeInvalidValue},
		{"retention.app_log_days", `{"value":0}`, CodeInvalidValue},
		{"no.such_setting", `{"value":1}`, CodeUnknownSetting},
	} {
		rec := a.call(t, "PUT", "/api/admin/settings/"+tc.key, tc.body)
		if rec.Code < 400 || rec.Code >= 500 || problemCode(t, rec) != tc.code {
			t.Errorf("PUT %s %s: %d %s", tc.key, tc.body, rec.Code, rec.Body)
		}
	}

	if rec := a.call(t, "PUT", "/api/admin/settings/retention.app_log_days", `{"value":30}`); rec.Code != 200 {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
	if s := list()["retention.app_log_days"]; !s.IsSet || s.Value != float64(30) || s.UpdatedAt == nil || s.UpdatedBy == nil {
		t.Fatalf("after set = %+v", s)
	}
	rec := a.call(t, "DELETE", "/api/admin/settings/retention.app_log_days", "")
	if rec.Code != 200 {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}
	if s := list()["retention.app_log_days"]; s.IsSet || s.Value != float64(14) {
		t.Fatalf("after reset = %+v", s)
	}

	rec = a.call(t, "GET", "/api/admin/audit?action=setting.set", "")
	var audit struct{ Entries []AuditEntry }
	if err := json.Unmarshal(rec.Body.Bytes(), &audit); err != nil || rec.Code != 200 || len(audit.Entries) != 1 {
		t.Fatalf("audit: %d %s", rec.Code, rec.Body)
	}
	e := audit.Entries[0]
	if e.TargetId != "retention.app_log_days" || e.ActorName == nil || *e.ActorName != "Alex" || e.After != float64(30) {
		t.Errorf("audit entry = %+v", e)
	}
	if rec := a.call(t, "GET", "/api/admin/audit?action=setting.reset", ""); !strings.Contains(rec.Body.String(), `"before":30`) {
		t.Errorf("reset not audited with its old value: %s", rec.Body)
	}
}

func TestAdminLogsAndAccess(t *testing.T) {
	a := adminApp(t)
	ctx := t.Context()
	for _, l := range []struct {
		level int
		msg   string
	}{{-4, "chatty"}, {0, "hello 100% sure"}, {8, "boom"}} {
		if _, err := a.pool.Exec(ctx, `INSERT INTO app_log (time, level, msg, request_id) VALUES (now(), $1, $2, 'req-1')`, l.level, l.msg); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(path string) (msgs []string) {
		rec := a.call(t, "GET", path, "")
		var out struct{ Entries []LogEntry }
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		for _, e := range out.Entries {
			msgs = append(msgs, e.Msg)
		}
		return msgs
	}
	if got := ids("/api/admin/logs?minLevel=warn"); len(got) != 1 || got[0] != "boom" {
		t.Errorf("warn+ = %v", got)
	}
	if got := ids("/api/admin/logs?q=100%25"); len(got) != 1 || got[0] != "hello 100% sure" {
		t.Errorf("literal %% search = %v", got) // % in the text must not act as a wildcard
	}
	if got := ids("/api/admin/logs?q=%25"); len(got) != 1 {
		t.Errorf("bare %% matched %v", got)
	}
	if got := ids("/api/admin/logs?requestId=req-1&limit=2"); len(got) != 2 || got[0] != "boom" {
		t.Errorf("limit/order = %v", got)
	}
	rec := a.call(t, "GET", "/api/admin/logs", "")
	var out struct{ Entries []LogEntry }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	newest := out.Entries[0].Id
	if got := ids("/api/admin/logs?afterId=" + itoa(newest)); len(got) != 0 {
		t.Errorf("live tail returned old lines: %v", got)
	}
	if got := ids("/api/admin/logs?beforeId=" + itoa(newest)); len(got) != 2 {
		t.Errorf("page back = %v", got)
	}

	if _, err := a.pool.Exec(ctx, `INSERT INTO access_log (time, request_id, method, route, path, status, duration_ms) VALUES (now(), 'r', 'GET', '/x', '/api/x', 503, 4), (now(), 'r2', 'GET', '/y', '/api/y', 200, 1)`); err != nil {
		t.Fatal(err)
	}
	rec = a.call(t, "GET", "/api/admin/access?minStatus=500", "")
	var acc struct{ Entries []AccessEntry }
	if err := json.Unmarshal(rec.Body.Bytes(), &acc); err != nil || rec.Code != 200 || len(acc.Entries) != 1 || acc.Entries[0].Status != 503 {
		t.Fatalf("access: %d %s", rec.Code, rec.Body)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestAdminJobs(t *testing.T) {
	a := adminApp(t)
	// The client isn't started in tests, so an inserted job stays available.
	if _, err := a.jobs.Insert(t.Context(), jobs.RetentionArgs{}, &river.InsertOpts{}); err != nil {
		t.Fatal(err)
	}
	rec := a.call(t, "GET", "/api/admin/jobs?state=available&kind=retention", "")
	var out struct{ Jobs []Job }
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 || len(out.Jobs) != 1 {
		t.Fatalf("jobs: %d %s", rec.Code, rec.Body)
	}
	id := out.Jobs[0].Id
	if rec := a.call(t, "GET", "/api/admin/jobs?state=completed", ""); strings.Contains(rec.Body.String(), `"kind"`) {
		t.Errorf("state filter ignored: %s", rec.Body)
	}
	rec = a.call(t, "POST", "/api/admin/jobs/"+itoa(id)+"/cancel", "")
	var j Job
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil || rec.Code != 200 || j.State != JobStateCancelled {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	rec = a.call(t, "POST", "/api/admin/jobs/"+itoa(id)+"/retry", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &j); err != nil || rec.Code != 200 || j.State != JobStateAvailable {
		t.Fatalf("retry: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, "POST", "/api/admin/jobs/999999/retry", ""); rec.Code != http.StatusNotFound || problemCode(t, rec) != CodeJobNotFound {
		t.Errorf("missing job: %d %s", rec.Code, rec.Body)
	}
	rec = a.call(t, "GET", "/api/admin/audit?action=job.cancel", "")
	if !strings.Contains(rec.Body.String(), `"targetId":"`+itoa(id)+`"`) {
		t.Errorf("cancel not audited: %s", rec.Body)
	}
	rec = a.call(t, "GET", "/api/admin/overview", "")
	if !strings.Contains(rec.Body.String(), `"available":1`) {
		t.Errorf("overview job counts: %s", rec.Body)
	}
}

func TestAdminRevokeSessions(t *testing.T) {
	a := adminApp(t)
	adminJar := a.jar
	// The partner signs in on another browser.
	a.jar = map[string]string{}
	a.idp.id = partnerID
	a.signIn(t, "/")
	partnerJar := a.jar
	if rec := a.call(t, "GET", "/api/me", ""); rec.Code != 200 {
		t.Fatalf("partner me: %d", rec.Code)
	}

	a.jar = adminJar
	rec := a.call(t, "GET", "/api/admin/users", "")
	var users struct{ Users []AdminUser }
	if err := json.Unmarshal(rec.Body.Bytes(), &users); err != nil || len(users.Users) != 2 {
		t.Fatalf("users: %s", rec.Body)
	}
	var partner AdminUser
	for _, u := range users.Users {
		if u.DisplayName == "Partner" {
			partner = u
		}
	}
	if partner.ActiveSessions != 1 {
		t.Fatalf("partner sessions = %d", partner.ActiveSessions)
	}
	if rec := a.call(t, "DELETE", "/api/admin/users/"+partner.Id.String()+"/sessions", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, "DELETE", "/api/admin/users/00000000-0000-0000-0000-000000000009/sessions", ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown user: %d", rec.Code)
	}
	a.jar = partnerJar
	if rec := a.call(t, "GET", "/api/me", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("partner still signed in: %d", rec.Code)
	}
	a.jar = adminJar
	if rec := a.call(t, "GET", "/api/admin/audit?action=user.sessions_revoke", ""); !strings.Contains(rec.Body.String(), partner.Id.String()) {
		t.Errorf("revoke not audited: %s", rec.Body)
	}
}

func TestAdminCannotLockThemselvesOut(t *testing.T) {
	a := adminApp(t) // signed in with groups ledgerlens_users, ledgerlens_admins
	rec := a.call(t, "PUT", "/api/admin/settings/auth.admins_group", `{"value":"typo_admins"}`)
	if rec.Code != http.StatusBadRequest || problemCode(t, rec) != CodeInvalidValue || !strings.Contains(rec.Body.String(), "lose admin access") {
		t.Fatalf("typo accepted: %d %s", rec.Code, rec.Body)
	}
	// Resetting to the default is a change too: refused when the admin isn't in the default group.
	a.idp.id.Groups = []string{"ledgerlens_users", "ops"}
	a.signIn(t, "/")
	if rec := a.call(t, "PUT", "/api/admin/settings/auth.admins_group", `{"value":"ops"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("a non-admin session changed it: %d", rec.Code) // not in the admins group, so no admin access at all
	}
	a.idp.id.Groups = []string{"ledgerlens_users", "ledgerlens_admins", "ops"}
	a.signIn(t, "/")
	if rec := a.call(t, "PUT", "/api/admin/settings/auth.admins_group", `{"value":"ops"}`); rec.Code != 200 {
		t.Fatalf("switch to own group: %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(t, "DELETE", "/api/admin/settings/auth.admins_group", ""); rec.Code != 200 {
		t.Fatalf("reset to default (admin is in it): %d %s", rec.Code, rec.Body)
	}
	// users_group can't lock an admin out, so it is not guarded.
	if rec := a.call(t, "PUT", "/api/admin/settings/auth.users_group", `{"value":"anything"}`); rec.Code != 200 {
		t.Fatalf("users_group: %d %s", rec.Code, rec.Body)
	}
}

func TestSessionsWithoutKnownGroupsMustSignInAgain(t *testing.T) {
	a := adminApp(t)
	if _, err := a.pool.Exec(t.Context(), `UPDATE session SET groups = '{}'`); err != nil {
		t.Fatal(err)
	}
	rec := a.call(t, "PUT", "/api/admin/settings/auth.admins_group", `{"value":"ledgerlens_admins"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "sign out and back in") {
		t.Fatalf("old session: %d %s", rec.Code, rec.Body)
	}
}
