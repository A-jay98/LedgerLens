package admin

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

var testSecret = settings.Define(settings.Def[string]{Key: "test.admin_secret", Default: "", Secret: true, Description: "test"})

func TestSecretSettingsNeverReachAuditOrViews(t *testing.T) {
	pool := testdb.New(t)
	store, err := settings.NewStore(pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	svc := New(Config{Pool: pool, Settings: store})
	ctx := identity.WithPrincipal(t.Context(), &identity.Principal{
		UserID: uuid.New(), Status: identity.StatusActive, IsAdmin: true, AdminFresh: true,
	})

	v, err := svc.SetSetting(ctx, testSecret.Key(), json.RawMessage(`"hunter2"`))
	if err != nil {
		t.Fatal(err)
	}
	if v.Value != nil || !v.IsSet {
		t.Fatalf("view leaks or lost the secret: %+v", v)
	}
	if got := testSecret.Get(store); got != "hunter2" {
		t.Fatalf("stored value = %q", got)
	}
	rows, err := svc.ListAudit(ctx, AuditFilter{Action: "setting.set"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit: %v %v", rows, err)
	}
	if blob := string(rows[0].Before) + string(rows[0].After); strings.Contains(blob, "hunter2") || !strings.Contains(string(rows[0].After), `"set": true`) {
		t.Fatalf("audit event = %s", blob)
	}
}

func TestServiceRequiresAFreshAdmin(t *testing.T) {
	pool := testdb.New(t)
	svc := New(Config{Pool: pool})
	for name, ctx := range map[string]context.Context{
		"anonymous": t.Context(),
		"user":      identity.WithPrincipal(t.Context(), &identity.Principal{UserID: uuid.New(), Status: identity.StatusActive}),
		"stale admin": identity.WithPrincipal(t.Context(), &identity.Principal{
			UserID: uuid.New(), Status: identity.StatusActive, IsAdmin: true,
		}),
	} {
		if _, err := svc.Overview(ctx); err == nil {
			t.Errorf("%s: overview allowed", name)
		}
		if _, err := svc.ListLogs(ctx, LogFilter{}); err == nil {
			t.Errorf("%s: logs allowed", name)
		}
	}
}
