package insights

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

// statement adds a committed monthly statement to an account, uploaded
// lateDays after the period end.
func (f *fx) statement(acct uuid.UUID, month string, lateDays int) {
	f.t.Helper()
	from := day(month + "-01")
	to := from.AddDate(0, 1, -1)
	file, imp := uuid.New(), uuid.New()
	f.exec(`INSERT INTO statement_file (id, household_id, sha256, media_type, size_bytes, via) VALUES ($1, $2, $3, 'application/pdf', 1, 'web')`,
		file, f.hh, strings.Repeat("b", 32)+strings.ReplaceAll(file.String(), "-", ""))
	f.exec(`INSERT INTO import (id, household_id, file_id, account_id, status, period_start, period_end, forced_reason, committed_at, created_at)
	        VALUES ($1, $2, $3, $4, 'committed', $5, $6, 'test', now(), $7)`, imp, f.hh, file, acct, from, to, to.AddDate(0, 0, lateDays))
	if _, ok := f.imp[acct]; !ok {
		f.imp[acct] = imp
	}
}

// goalsHousehold: eight complete months (2025-01..08), income $2000 a month,
// spending all in Food, falling after the second month so every month from the
// third on is under its own usual.
type goalsHH struct {
	*fx
	acct, food, fun, salary uuid.UUID
	svc                     *Service
}

var goalSpend = []int64{1000, 1000, 900, 800, 700, 600, 500, 400}

func buildGoals(t *testing.T) *goalsHH {
	t.Helper()
	f := newHousehold(t, testdb.New(t))
	g := &goalsHH{fx: f}
	g.acct = f.account("Chequing", "chequing", false)
	g.food = f.category("food", "Food", "spend", nil)
	g.fun = f.category("fun", "Fun", "spend", nil)
	g.salary = f.category("income.salary", "Salary", "income", nil)
	for i, spent := range goalSpend {
		mo := fmt.Sprintf("2025-%02d", i+1)
		late := 3
		if i < 5 { // January to May were uploaded weeks late
			late = 20
		}
		f.statement(g.acct, mo, late)
		f.txn(g.acct, mo+"-01", d(2000), "income", "Payroll", &g.salary, nil)
		f.txn(g.acct, mo+"-10", -d(spent), "spend", "Grocer", &g.food, nil)
	}
	g.svc = f.service("2025-09-03")
	return g
}

func badgeMap(gl Goals) map[string]Badge {
	m := map[string]Badge{}
	for _, b := range gl.Badges {
		m[b.Key] = b
	}
	return m
}

func TestGoalsStreaksAndBadgesFromData(t *testing.T) {
	g := buildGoals(t)
	cap600 := d(600)
	if _, err := g.svc.SetGoal(g.ctx, GoalWrite{Kind: GoalCategoryCap, CategoryID: &g.food, TargetCents: &cap600}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.svc.SetGoal(g.ctx, GoalWrite{Kind: GoalKeptPct, TargetPct: ptrTo(70)}); err != nil {
		t.Fatal(err)
	}
	// A subscription that ended earns Sub sleuth; a transaction waiting in Review for weeks blocks Clean inbox.
	g.series(g.acct, "Streamer", "subscription", "cancelled", -d(10), "2025-09-01")
	old := g.txn(g.acct, "2025-08-20", -d(1), "spend", "Mystery", nil, nil)
	g.exec(`UPDATE txn SET review = 'new_merchant', created_at = '2025-08-01' WHERE id = $1`, old)

	gl, err := g.svc.Goals(g.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "month", gl.Month, "2025-08")
	// Under usual: every month from March is under its own usual; caps kept
	// (Food <= $600): June, July, August; statements on time: June to August.
	// The $1 Mystery spend in August lifts August to $401, still under.
	want := map[string]int{StreakUnderUsual: 6, StreakCapsKept: 3, StreakOnTime: 3}
	for _, s := range gl.Streaks {
		eq(t, "streak "+s.Key, s.Current, want[s.Key])
	}
	b := badgeMap(gl)
	for key, w := range map[string]Badge{
		BadgeUnderUsual:    {Earned: true, ProgressPct: 100},
		BadgeSixUnder:      {Earned: true, IsNew: true, ProgressPct: 100}, // six in a row as of August, five as of July
		BadgeCapKeeper:     {Earned: true, IsNew: true, ProgressPct: 100},
		BadgeKeeper:        {Earned: true, ProgressPct: 100},
		BadgeOnTime:        {Earned: true, IsNew: true, ProgressPct: 100},
		BadgeYearOfKeeping: {ProgressPct: 66}, // eight of twelve months
		BadgeCleanInbox:    {ProgressPct: 0},  // the one waiting transaction is overdue
		BadgeSubSleuth:     {Earned: true, ProgressPct: 100},
	} {
		if b[key] != (Badge{Key: key, Earned: w.Earned, IsNew: w.IsNew, ProgressPct: w.ProgressPct}) {
			t.Errorf("badge %s = %+v, want %+v", key, b[key], w)
		}
	}
	if len(gl.Badges) != 11 {
		t.Errorf("badges = %d", len(gl.Badges))
	}

	// Goal progress for August and the kept % history.
	byKind := map[string]Goal{}
	for _, x := range gl.Goals {
		byKind[x.Kind] = x
	}
	eqPtr(t, "cap actual", byKind[GoalCategoryCap].ActualCents, d(400))
	// Kept: (2000-401)/2000 = 79 % rounded down.
	if p := byKind[GoalKeptPct].ActualPct; p == nil || *p != 79 {
		t.Errorf("kept actual = %v", p)
	}
	if len(gl.KeptHistory) != 6 || gl.KeptHistory[0].Month != "2025-03" || gl.KeptHistory[5].Month != "2025-08" {
		t.Fatalf("history = %+v", gl.KeptHistory)
	}
	for i, wantHit := range []bool{false, false, false, true, true, true} { // 55, 60, 65 | 70, 75, 79 against 70
		if h := gl.KeptHistory[i].Hit; h == nil || *h != wantHit {
			t.Errorf("history[%d] hit = %v, want %v (%d%%)", i, h, wantHit, gl.KeptHistory[i].Pct)
		}
	}
	if len(gl.Suggestions) != 0 && gl.Suggestions[0].Kind == GoalKeptPct {
		t.Errorf("a kept goal exists, yet it is suggested again: %+v", gl.Suggestions)
	}
}

func TestGoalsCleanInboxAndMissingData(t *testing.T) {
	g := buildGoals(t)
	gl, err := g.svc.Goals(g.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	b := badgeMap(gl)
	if !b[BadgeCleanInbox].Earned || b[BadgeSubSleuth].Earned {
		t.Errorf("empty queue and no ended subscription: %+v %+v", b[BadgeCleanInbox], b[BadgeSubSleuth])
	}
	// A fresh item in Review is within the week: still clean.
	recent := g.txn(g.acct, "2025-08-30", -d(1), "spend", "Fresh", nil, nil)
	g.exec(`UPDATE txn SET review = 'unsure', created_at = '2025-09-01' WHERE id = $1`, recent)
	gl, _ = g.svc.Goals(g.ctx, nil)
	if !badgeMap(gl)[BadgeCleanInbox].Earned {
		t.Error("a day-old review item must not block the badge")
	}

	// A household with transactions but no complete month earns nothing.
	f := newHousehold(t, testdb.New(t))
	a := f.account("Card", "credit", false)
	f.cover(a, "2025-01-01", "2025-01-20") // the statement stops before the month ends
	f.txn(a, "2025-01-05", d(100), "income", "Pay", nil, nil)
	f.txn(a, "2025-01-06", -d(5), "spend", "Shop", nil, nil)
	f.txn(a, "2025-01-07", -d(5), "spend", "Late", nil, nil)
	f.series(a, "Streamer", "subscription", "ended", -d(5), "2025-03-01")
	cur, err := f.service("2025-02-10").Goals(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range cur.Badges {
		if x.Earned || x.ProgressPct != 0 || x.IsNew {
			t.Errorf("badge from missing data: %+v", x)
		}
	}
	for _, s := range cur.Streaks {
		eq(t, "streak "+s.Key, s.Current, 0)
	}
	if len(cur.Badges) != 11 || len(cur.Streaks) != 3 || cur.Changes == nil || cur.Suggestions == nil {
		t.Errorf("shape: %+v", cur)
	}
	// A household with nothing at all answers too.
	e := newHousehold(t, testdb.New(t))
	empty, err := e.service("2025-02-10").Goals(e.ctx, nil)
	if err != nil || empty.Month != "2025-02" || len(empty.Badges) != 11 {
		t.Errorf("empty household: %+v %v", empty, err)
	}
}

// TestBadgeRules is a table per badge: the threshold, the progress below it,
// and isNew.
func TestBadgeRules(t *testing.T) {
	gd := &goalData{}
	type want struct {
		earned, isNew bool
		progress      int
	}
	cases := []struct {
		name      string
		key       string
		cur, prev progress
		want      want
	}{
		{"under usual below", BadgeUnderUsual, progress{under: 3}, progress{under: 2}, want{false, false, 75}},
		{"under usual earned now", BadgeUnderUsual, progress{under: 4}, progress{under: 3}, want{true, true, 100}},
		{"under usual earned before", BadgeUnderUsual, progress{under: 5}, progress{under: 4}, want{true, false, 100}},
		{"six under below", BadgeSixUnder, progress{under: 5}, progress{under: 4}, want{false, false, 83}},
		{"six under now", BadgeSixUnder, progress{under: 6}, progress{under: 5}, want{true, true, 100}},
		{"cap keeper below", BadgeCapKeeper, progress{caps: 2}, progress{}, want{false, false, 66}},
		{"cap keeper now", BadgeCapKeeper, progress{caps: 3}, progress{caps: 2}, want{true, true, 100}},
		{"cap keeper before", BadgeCapKeeper, progress{caps: 4}, progress{caps: 3}, want{true, false, 100}},
		{"keeper below", BadgeKeeper, progress{keeper: 2}, progress{keeper: 2}, want{false, false, 66}},
		{"keeper now", BadgeKeeper, progress{keeper: 3}, progress{keeper: 2}, want{true, true, 100}},
		{"on time below", BadgeOnTime, progress{onTime: 1}, progress{}, want{false, false, 33}},
		{"on time now", BadgeOnTime, progress{onTime: 3}, progress{onTime: 2}, want{true, true, 100}},
		{"year below", BadgeYearOfKeeping, progress{year: 11}, progress{year: 10}, want{false, false, 91}},
		{"year now", BadgeYearOfKeeping, progress{year: 12}, progress{year: 11}, want{true, true, 100}},
		{"nothing", BadgeKeeper, progress{}, progress{}, want{false, false, 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			prev := c.prev
			for _, b := range gd.badges(c.cur, &prev) {
				if b.Key == c.key && (b.Earned != c.want.earned || b.IsNew != c.want.isNew || b.ProgressPct != c.want.progress) {
					t.Errorf("%+v, want %+v", b, c.want)
				}
			}
			// With no earlier month nothing is new.
			for _, b := range gd.badges(c.cur, nil) {
				if b.IsNew {
					t.Errorf("%s is new without an earlier month", b.Key)
				}
			}
		})
	}
}

func TestGoalSuggestions(t *testing.T) {
	g := buildGoals(t)
	// Fun has only two months of spending: no suggestion for it.
	g.txn(g.acct, "2025-07-15", -d(50), "spend", "Arcade", &g.fun, nil)
	g.txn(g.acct, "2025-08-15", -d(60), "spend", "Arcade", &g.fun, nil)
	gl, err := g.svc.Goals(g.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Median kept over the last six months: with Fun added, spending in July and August rose.
	var caps []GoalWrite
	var pct *GoalWrite
	for i, s := range gl.Suggestions {
		if s.Kind == GoalKeptPct {
			pct = &gl.Suggestions[i]
		} else {
			caps = append(caps, s)
		}
	}
	// Kept %: 55, 60, 65, 70, 74 (Jul 2000-550 = 72.5 -> 72), 80 -> sorted 55 60 65 70 72 76 ... recomputed below.
	var pcts []int64
	for _, k := range gl.KeptHistory {
		pcts = append(pcts, int64(k.Pct))
	}
	m := int(median(pcts))
	if pct == nil || *pct.TargetPct != m-m%5 {
		t.Errorf("kept suggestion = %+v, median %d from %v", pct, m, pcts)
	}
	if len(caps) != 1 || *caps[0].CategoryID != g.food {
		t.Fatalf("cap suggestions = %+v", caps)
	}
	// Food: Mar..Aug = 900 800 700 600 500 400 -> median 650 -> minus 5 % = 617.50 -> 61750 cents.
	eqPtr(t, "food cap", caps[0].TargetCents, 61750)
	// Setting it removes it from the suggestions.
	if _, err := g.svc.SetGoal(g.ctx, GoalWrite{Kind: GoalCategoryCap, CategoryID: &g.food, TargetCents: caps[0].TargetCents}); err != nil {
		t.Fatal(err)
	}
	gl, _ = g.svc.Goals(g.ctx, nil)
	for _, s := range gl.Suggestions {
		if s.Kind == GoalCategoryCap {
			t.Errorf("cap still suggested: %+v", s)
		}
	}
}

func TestGoalChanges(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	a := f.account("Chequing", "chequing", false)
	f.statement(a, "2025-01", 1)
	f.statement(a, "2025-02", 1)
	f.statement(a, "2025-03", 1)
	type row struct {
		name      string
		jan, feb  int64
		mar       int64
		wantOrder int // position in Feb's changes, -1 = absent
	}
	rows := []row{
		{"A", 100, 150, 0, 3},
		{"B", 200, 100, 0, 2},
		{"C", 50, 450, 0, 0},
		{"D", 300, 300, 0, -1},
		{"E", 10, 60, 0, 4},
		{"F", 500, 410, 0, 5},
		{"G", 0, 20, 0, 6},
	}
	ids := map[string]uuid.UUID{}
	for _, r := range rows {
		id := f.category("", r.name, "spend", nil)
		ids[r.name] = id
		for mo, v := range map[string]int64{"2025-01-05": r.jan, "2025-02-05": r.feb} {
			if v > 0 {
				f.txn(a, mo, -d(v), "spend", r.name, &id, nil)
			}
		}
	}
	gl, err := f.service("2025-03-05").Goals(f.ctx, ptrTo("2025-02"))
	if err != nil {
		t.Fatal(err)
	}
	// Moves: C +400, B -100, F -90, A +50, E +50, G +20, D 0 (left out). Top five by size; ties by id.
	if len(gl.Changes) != 5 {
		t.Fatalf("changes = %+v", gl.Changes)
	}
	order := []string{"C", "B", "F"}
	for i, n := range order {
		if gl.Changes[i].CategoryID != ids[n] {
			t.Errorf("change %d = %v, want %s", i, gl.Changes[i], n)
		}
	}
	eq(t, "C", gl.Changes[0].Cents, d(400))
	eq(t, "B", gl.Changes[1].Cents, -d(100))
	eq(t, "F", gl.Changes[2].Cents, -d(90))
	if last := gl.Changes[3:]; (last[0].CategoryID != ids["A"] || last[1].CategoryID != ids["E"]) && (last[0].CategoryID != ids["E"] || last[1].CategoryID != ids["A"]) {
		t.Errorf("tail = %+v", last)
	}

	// Against an incomplete month there is nothing to compare: March is not covered.
	f.txn(a, "2025-03-05", -d(10), "spend", "A", ptrTo(ids["A"]), nil)
	f.exec(`DELETE FROM import WHERE period_start = '2025-03-01'`)
	gl, err = f.service("2025-03-05").Goals(f.ctx, ptrTo("2025-03"))
	if err != nil {
		t.Fatal(err)
	}
	if len(gl.Changes) != 0 || gl.Changes == nil {
		t.Errorf("incomplete month: %+v", gl.Changes)
	}
}

func TestGoalWrites(t *testing.T) {
	g := buildGoals(t)
	other := newHousehold(t, g.pool)
	oc := other.category("food", "Food", "spend", nil)
	mine := g.salary

	bad := []struct {
		name string
		in   GoalWrite
	}{
		{"unknown kind", GoalWrite{Kind: "x"}},
		{"pct missing", GoalWrite{Kind: GoalKeptPct}},
		{"pct zero", GoalWrite{Kind: GoalKeptPct, TargetPct: ptrTo(0)}},
		{"pct over 100", GoalWrite{Kind: GoalKeptPct, TargetPct: ptrTo(101)}},
		{"pct with category", GoalWrite{Kind: GoalKeptPct, TargetPct: ptrTo(20), CategoryID: &g.food}},
		{"cap without category", GoalWrite{Kind: GoalCategoryCap, TargetCents: ptrTo(int64(100))}},
		{"cap without cents", GoalWrite{Kind: GoalCategoryCap, CategoryID: &g.food}},
		{"cap zero", GoalWrite{Kind: GoalCategoryCap, CategoryID: &g.food, TargetCents: ptrTo(int64(0))}},
		{"cap with pct", GoalWrite{Kind: GoalCategoryCap, CategoryID: &g.food, TargetCents: ptrTo(int64(5)), TargetPct: ptrTo(5)}},
		{"other household's category", GoalWrite{Kind: GoalCategoryCap, CategoryID: &oc, TargetCents: ptrTo(int64(100))}},
		{"income category", GoalWrite{Kind: GoalCategoryCap, CategoryID: &mine, TargetCents: ptrTo(int64(100))}},
		{"unknown category", GoalWrite{Kind: GoalCategoryCap, CategoryID: ptrTo(uuid.New()), TargetCents: ptrTo(int64(100))}},
	}
	for _, c := range bad {
		var ae *apperr.Error
		if _, err := g.svc.SetGoal(g.ctx, c.in); !errors.As(err, &ae) || ae.Code != apperr.CodeInvalidValue {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	var n int
	if err := g.pool.QueryRow(g.ctx, `SELECT count(*) FROM goal`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rejected writes left %d rows (%v)", n, err)
	}

	// Setting twice changes the target and keeps one row.
	first, err := g.svc.SetGoal(g.ctx, GoalWrite{Kind: GoalKeptPct, TargetPct: ptrTo(20)})
	if err != nil {
		t.Fatal(err)
	}
	second, err := g.svc.SetGoal(g.ctx, GoalWrite{Kind: GoalKeptPct, TargetPct: ptrTo(30)})
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "same id", second.ID, first.ID)
	if second.TargetPct == nil || *second.TargetPct != 30 {
		t.Errorf("target = %v", second.TargetPct)
	}
	capped, err := g.svc.SetGoal(g.ctx, GoalWrite{Kind: GoalCategoryCap, CategoryID: &g.food, TargetCents: ptrTo(d(500))})
	if err != nil {
		t.Fatal(err)
	}
	eqPtr(t, "actual in August", capped.ActualCents, d(400))

	// Both writes were audited, and the audit rows carry ids and numbers only.
	var audits int
	if err := g.pool.QueryRow(g.ctx, `SELECT count(*) FROM audit_event WHERE action IN ('goal.create', 'goal.update')`).Scan(&audits); err != nil || audits != 3 {
		t.Errorf("goal.create/update audit rows = %d (%v)", audits, err)
	}

	// Another household can neither see nor delete them.
	otherSvc := other.service("2025-09-03")
	var ae *apperr.Error
	if err := otherSvc.DeleteGoal(other.ctx, capped.ID); !errors.As(err, &ae) || ae.Code != apperr.CodeNotFound {
		t.Errorf("delete across households: %v", err)
	}
	ogl, err := otherSvc.Goals(other.ctx, nil)
	if err != nil || len(ogl.Goals) != 0 {
		t.Errorf("other household sees %+v (%v)", ogl.Goals, err)
	}
	gl, _ := g.svc.Goals(g.ctx, nil)
	if len(gl.Goals) != 2 {
		t.Errorf("goals = %+v", gl.Goals)
	}
	if err := g.svc.DeleteGoal(g.ctx, capped.ID); err != nil {
		t.Fatal(err)
	}
	if err := g.svc.DeleteGoal(g.ctx, capped.ID); !errors.As(err, &ae) || ae.Code != apperr.CodeNotFound {
		t.Errorf("second delete: %v", err)
	}
	if err := g.pool.QueryRow(g.ctx, `SELECT count(*) FROM audit_event WHERE action = 'goal.delete'`).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("goal.delete audit rows = %d (%v)", audits, err)
	}
}

// TestSalaryKeyIsTheSeededOne ties SalaryCategoryKey to the category the
// household seed creates, so a renamed seed key cannot silently turn pay into
// a one-off.
func TestSalaryKeyIsTheSeededOne(t *testing.T) {
	f := newHousehold(t, testdb.New(t))
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.ctx) }()
	if err := ledger.EnsureDefaults(f.ctx, tx, f.hh); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := tx.QueryRow(f.ctx, `SELECT name FROM category WHERE household_id = $1 AND key = $2`, f.hh, SalaryCategoryKey).Scan(&name); err != nil {
		t.Fatalf("no seeded category with key %q: %v", SalaryCategoryKey, err)
	}
	eq(t, "seeded salary category", name, "Salary")
}
