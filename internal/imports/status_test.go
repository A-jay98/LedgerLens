package imports_test

import (
	"testing"
	"time"

	"github.com/a-jay98/ledgerlens/internal/imports"
)

func TestStatementStatusFollowsTheClock(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	got, err := e.svc.StatementStatus(ctx, e.hh)
	if err != nil || len(got) != 1 || got[0].State != imports.StateUnknown {
		t.Fatalf("empty account: %+v %v", got, err)
	}

	e.run(october("")) // period ends 2026-10-31, committed
	for _, tc := range []struct {
		now   time.Time
		state string
		due   int
	}{
		{time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), imports.StateCurrent, 0},
		{time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC), imports.StateDue, 1},
		{time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), imports.StateOverdue, 1},
	} {
		e.now = tc.now
		got, err := e.svc.StatementStatus(ctx, e.hh)
		if err != nil || len(got) != 1 {
			t.Fatalf("%v: %+v %v", tc.now, got, err)
		}
		if got[0].State != tc.state {
			t.Errorf("%v: state %s, want %s", tc.now, got[0].State, tc.state)
		}
		if got[0].LastPeriodEnd == nil || got[0].LastPeriodEnd.Format("2006-01-02") != "2026-10-31" {
			t.Errorf("lastPeriodEnd = %v", got[0].LastPeriodEnd)
		}
		if n, err := e.svc.DueStatements(ctx, e.hh); err != nil || n != tc.due {
			t.Errorf("%v: due = %d, %v; want %d", tc.now, n, err, tc.due)
		}
	}

	// Another household sees none of it.
	other, _ := e.household("Other")
	if got, _ := e.svc.StatementStatus(ctx, other); len(got) != 0 {
		t.Errorf("other household sees %d accounts", len(got))
	}
	if n, _ := e.svc.DueStatements(ctx, other); n != 0 {
		t.Errorf("other household due = %d", n)
	}

	// Archived accounts are not reminded about.
	e.exec(`UPDATE account SET archived_at = now() WHERE id = $1`, e.account)
	if got, _ := e.svc.StatementStatus(ctx, e.hh); len(got) != 0 {
		t.Errorf("archived account listed")
	}
}

func TestStatementStatusHeldUpload(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.closing = c(1) // does not add up
	im := e.run(f)
	if im.Status != imports.StatusUnbalanced {
		t.Fatalf("setup: status %s", im.Status)
	}
	got, err := e.svc.StatementStatus(t.Context(), e.hh)
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if got[0].State != imports.StateHeld || got[0].HeldImportID == nil || *got[0].HeldImportID != im.ID {
		t.Errorf("got %+v, want held import %s", got[0], im.ID)
	}
	// A held upload is counted by Home's heldImports, not as a due statement.
	if n, _ := e.svc.DueStatements(t.Context(), e.hh); n != 0 {
		t.Errorf("due = %d", n)
	}
}
