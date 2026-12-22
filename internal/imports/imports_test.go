package imports_test

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/imports"
)

func wantProblem(t *testing.T, im imports.Import, status, problem string) {
	t.Helper()
	if im.Status != status || im.Problem != problem {
		t.Fatalf("status/problem = %s/%s (%s), want %s/%s", im.Status, im.Problem, im.Detail, status, problem)
	}
}

func TestHappyPathCommitsBalancedStatement(t *testing.T) {
	e := newEnv(t)
	up := e.upload(october(""))
	if up.Status != imports.StatusQueued || up.ID == uuid.Nil {
		t.Fatalf("after upload: %+v", up)
	}
	if n := e.jobsOfKind("import.parse"); n != 1 {
		t.Fatalf("%d import.parse jobs queued, want 1", n)
	}
	im := e.process(up.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.AccountID == nil || *im.AccountID != e.account {
		t.Fatalf("account = %v, want matched by institution and last 4", im.AccountID)
	}
	if im.NewCount != 3 || im.LineCount != 3 || im.CommittedAt == nil || im.ParserID != "fake" {
		t.Fatalf("import = %+v", im)
	}
	if im.Diff == nil || *im.Diff != 0 || im.BalanceSource != "statement" || im.Gap {
		t.Fatalf("balances: diff %v source %q gap %v", im.Diff, im.BalanceSource, im.Gap)
	}
	if e.txns() != 3 {
		t.Fatalf("%d txns, want 3", e.txns())
	}
	var kind, source string
	if err := e.pool.QueryRow(t.Context(), `SELECT kind, kind_source FROM txn WHERE description LIKE 'PAYMENT%'`).Scan(&kind, &source); err != nil {
		t.Fatal(err)
	}
	if kind != "refund" || source != "default" { // a credit on a card; categorising refines it
		t.Fatalf("payment line kind %s/%s", kind, source)
	}
	if n := e.count(`SELECT count(*) FROM merchant WHERE household_id = $1`, e.hh); n != 3 {
		t.Fatalf("%d merchants", n)
	}
	if n := e.jobsOfKind("pipeline.after_import"); n != 1 {
		t.Fatalf("%d pipeline jobs, want 1", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_event WHERE action = 'import.commit'`); n != 1 {
		t.Fatalf("%d commit audit events", n)
	}
	var p string
	if err := e.pool.QueryRow(t.Context(), `SELECT parser_id FROM account WHERE id = $1`, e.account).Scan(&p); err != nil || p != "fake" {
		t.Fatalf("account parser_id = %q (%v): the account should remember its parser", p, err)
	}
	// Running the job again changes nothing.
	e.process(up.ID)
	if e.txns() != 3 || e.jobsOfKind("pipeline.after_import") != 1 {
		t.Fatal("a second run of the same job changed the ledger")
	}
}

func TestKindHintsAndInitialKinds(t *testing.T) {
	e := newEnv(t)
	chq := e.addAccount(e.hh, "Chequing", "Testbank", "chequing", "9876")
	im := e.run(fx{
		institution: "Testbank", last4: "9876", kind: "chequing", start: "2026-10-01", end: "2026-10-31",
		opening: c(0), closing: c(100000 - 2000 - 500),
		lines: []string{
			"2026-10-02 100000 EMPLOYER PAYROLL",
			"2026-10-03 -2000 RENT PAYMENT",
			"2026-10-04 -500 [kind=fee] MONTHLY FEE",
		},
	})
	wantProblem(t, im, imports.StatusCommitted, "")
	rows, err := e.pool.Query(t.Context(), `SELECT description, kind, kind_source FROM txn WHERE account_id = $1`, chq)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for rows.Next() {
		var d, k, s string
		if err := rows.Scan(&d, &k, &s); err != nil {
			t.Fatal(err)
		}
		got[d] = k + "/" + s
	}
	want := map[string]string{"EMPLOYER PAYROLL": "income/default", "RENT PAYMENT": "spend/default", "MONTHLY FEE": "fee/statement"}
	for d, w := range want {
		if got[d] != w {
			t.Errorf("%s: %s, want %s (all %v)", d, got[d], w, got)
		}
	}
}

// --- every held status -------------------------------------------------------

func TestUnknownLayoutIsHeldWithoutLedgerChanges(t *testing.T) {
	e := newEnv(t)
	im := e.process(e.uploadBytes([]byte("something else entirely\n"), nil).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemUnknownLayout)
	if e.txns() != 0 {
		t.Fatal("transactions from an unknown layout")
	}
	// Nothing to answer for a file nobody can read; resolve says retry.
	_, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AccountID: &e.account})
	assertStatus(t, err, 409)
}

func TestUnreadableFiles(t *testing.T) {
	e := newEnv(t)
	for name, data := range map[string]string{"extractor error": "UNREADABLE file", "no text layer": "SCAN of a page"} {
		im := e.process(e.uploadBytes([]byte(data), nil).ID)
		wantProblem(t, im, imports.StatusFailed, imports.ProblemUnreadable)
		if strings.Contains(im.Detail, "SECRET") {
			t.Errorf("%s: detail leaks the extractor's error: %q", name, im.Detail)
		}
	}
	if e.txns() != 0 {
		t.Fatal("transactions from unreadable files")
	}
	if n := e.jobsOfKind("import.parse"); n != 2 {
		t.Fatalf("%d parse jobs: a failed parse must not enqueue retries", n)
	}
}

func TestParseFailuresAreRecordedNotRetried(t *testing.T) {
	e := newEnv(t)
	for name, tc := range map[string]struct{ body, detail string }{
		"parser error":     {"FAKE\nBADPARSE\n", "The statement could not be read as fake."},
		"parser panic":     {"FAKE\nPANIC\n", "The statement could not be read as fake."},
		"safe user detail": {"FAKE\nUSERERR\n", "Section Purchases does not add up."},
	} {
		im := e.process(e.uploadBytes([]byte(tc.body), nil).ID)
		wantProblem(t, im, imports.StatusFailed, imports.ProblemParseError)
		if im.Detail != tc.detail {
			t.Errorf("%s: detail %q, want %q", name, im.Detail, tc.detail)
		}
		if strings.Contains(im.Detail, "SECRET") {
			t.Errorf("%s: parser error text reached the client", name)
		}
	}
}

func TestOtherCurrencyFails(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.currency = "USD"
	wantProblem(t, e.run(f), imports.StatusFailed, imports.ProblemCurrency)
}

func TestBadLinesFail(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.lines = append(f.lines, "2026-10-21 99999999999999999 HUGE")
	wantProblem(t, e.run(f), imports.StatusFailed, imports.ProblemParseError)
	if e.txns() != 0 {
		t.Fatal("transactions from an implausible statement")
	}
}

func TestAccountUnknownThenResolved(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.last4 = "5555" // no such account
	im := e.run(f)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	if e.txns() != 0 || im.LineCount != 3 {
		t.Fatalf("held import should keep its lines (%d) and add no txns (%d)", im.LineCount, e.txns())
	}
	// Someone else's account is not an answer.
	otherHH, _ := e.household("Other")
	foreign := e.addAccount(otherHH, "Theirs", "Testbank", "credit", "5555")
	_, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AccountID: &foreign})
	assertStatus(t, err, 400)

	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AccountID: &e.account}); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if e.txns() != 3 {
		t.Fatalf("%d txns after resolve", e.txns())
	}
}

func TestSecondCardOfOneBankIsNotMistakenForTheFirst(t *testing.T) {
	e := newEnv(t)
	// The first card learns the parser...
	wantProblem(t, e.run(october("")), imports.StatusCommitted, "")
	// ...but a statement for another card of the same bank must not follow it.
	f := october("x")
	f.last4 = "7777"
	wantProblem(t, e.run(f), imports.StatusNeedsInput, imports.ProblemAccountUnknown)
}

func TestAccountByParserWhenStatementHasNoLast4(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.run(october("")), imports.StatusCommitted, "") // teaches the parser
	f := october("again")
	f.last4, f.institution = "", ""
	f.start, f.end = "2026-11-01", "2026-11-30"
	f.opening, f.closing = nil, c(-10000-100)
	f.lines = []string{"2026-11-05 -100 TEA ROOM"}
	im := e.run(f)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.BalanceSource != "previous" || im.Opening == nil || *im.Opening != -10000 {
		t.Fatalf("opening should come from the previous import: %+v", im)
	}
}

func TestBalancesMissingThenAnswered(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.opening, f.closing = nil, c(-10000)
	im := e.run(f)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss)
	if e.txns() != 0 {
		t.Fatal("transactions without an opening balance")
	}
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{OpeningCents: c(-10000)}); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.BalanceSource != "user" {
		t.Fatalf("source %q", im.BalanceSource)
	}

	// No closing at all: both needed.
	g := october("two")
	g.start, g.end = "2026-11-01", "2026-11-30"
	g.opening, g.closing = nil, nil
	g.lines = []string{"2026-11-02 -5 ONE"}
	wantProblem(t, e.run(g), imports.StatusNeedsInput, imports.ProblemBalancesMiss) // opening known from October, closing not
}

func TestOpeningFromPreviousAndGapFlag(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.run(october("")), imports.StatusCommitted, "")

	// November continues October: no gap.
	nov := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-11-01", end: "2026-11-30",
		closing: c(-10000 - 700), lines: []string{"2026-11-03 -700 BAKERY"},
	}
	im := e.run(nov)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.BalanceSource != "previous" || im.Gap {
		t.Fatalf("source %q gap %v", im.BalanceSource, im.Gap)
	}

	// January, with December missing and the statement's own opening: it balances, but a month is missing.
	jan := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2027-01-01", end: "2027-01-31",
		opening: c(-20000), closing: c(-20300), lines: []string{"2027-01-04 -300 TEA"},
	}
	im = e.run(jan)
	wantProblem(t, im, imports.StatusCommitted, "")
	if !im.Gap {
		t.Fatal("opening differs from the previous closing: want gap")
	}
	// The same, with the opening taken from the previous import across a missing month: the lines cannot
	// bridge the hole, so the gate catches it.
	mar := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2027-03-01", end: "2027-03-31",
		closing: c(-20300 - 4000), lines: []string{"2027-03-04 -400 TEA"},
	}
	im = e.run(mar)
	wantProblem(t, im, imports.StatusUnbalanced, imports.ProblemUnbalanced)
	if !im.Gap {
		t.Fatal("months are missing: want gap")
	}
}

// --- the gate ---------------------------------------------------------------

func TestUnbalancedLeavesLedgerUntouched(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.closing = c(*f.closing - 1) // one cent off
	im := e.run(f)
	wantProblem(t, im, imports.StatusUnbalanced, imports.ProblemUnbalanced)
	if e.txns() != 0 || e.count(`SELECT count(*) FROM merchant`) != 0 {
		t.Fatalf("an unbalanced import wrote to the ledger: %d txns", e.txns())
	}
	if im.Diff == nil || *im.Diff != 1 || im.LineCount != 3 {
		t.Fatalf("diff %v lines %d", im.Diff, im.LineCount)
	}
	if e.jobsOfKind("pipeline.after_import") != 0 {
		t.Fatal("pipeline queued for an import that added nothing")
	}
}

func TestGateIsExactAcrossAllWaysToBeWrong(t *testing.T) {
	for name, closing := range map[string]int64{"cent short": -10001, "cent over": -9999, "double": -20000} {
		e := newEnv(t)
		f := october("")
		f.closing = c(closing)
		im := e.run(f)
		wantProblem(t, im, imports.StatusUnbalanced, imports.ProblemUnbalanced)
		if e.txns() != 0 {
			t.Errorf("%s: txns written", name)
		}
	}
}

func TestSuspectsAndFlipThenCommit(t *testing.T) {
	e := newEnv(t)
	// The grocer line was read with the wrong sign: really +2500 would be
	// wrong, but a parser that flips the payment shows the shape: payment
	// printed as -4000 instead of +4000 -> sum off by 8000 = 2 x 4000.
	f := october("")
	f.lines = []string{
		"2026-10-05 -1500 COFFEE SHOP #12",
		"2026-10-09 -2500 GROCER MART 0042",
		"2026-10-20 -4000 PAYMENT RECEIVED - THANK YOU", // wrong sign
	}
	im := e.run(f)
	wantProblem(t, im, imports.StatusUnbalanced, imports.ProblemUnbalanced)
	d, err := e.svc.Get(t.Context(), e.hh, im.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Suspects) != 1 || d.Suspects[0] != 3 {
		t.Fatalf("suspects %v, want [3]", d.Suspects)
	}
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{FlipLines: []int{3, 3}}); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	var amount int64
	if err := e.pool.QueryRow(t.Context(), `SELECT amount_cents FROM txn WHERE description LIKE 'PAYMENT%'`).Scan(&amount); err != nil || amount != 4000 {
		t.Fatalf("payment amount %d (%v)", amount, err)
	}

	// A line equal to the whole difference is a suspect too (it should not be there).
	e2 := newEnv(t)
	g := october("")
	g.lines = append(g.lines, "2026-10-21 -777 EXTRA LINE")
	im = e2.run(g)
	d, _ = e2.svc.Get(t.Context(), e2.hh, im.ID)
	if len(d.Suspects) != 1 || d.Suspects[0] != 4 {
		t.Fatalf("suspects %v, want [4]", d.Suspects)
	}
	if _, err := e2.svc.Resolve(t.Context(), e2.hh, im.ID, imports.Answers{FlipLines: []int{99}}); err == nil {
		t.Fatal("unknown line number accepted")
	}
}

func TestResolveWithBalancesFixesAnUnbalancedImport(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.closing = c(-12345)
	im := e.run(f)
	wantProblem(t, im, imports.StatusUnbalanced, imports.ProblemUnbalanced)
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{ClosingCents: c(-10000)}); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.process(im.ID), imports.StatusCommitted, "")
}

func TestForceNeedsAnUnbalancedImportAndRecordsWhy(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.closing = c(-10001)
	im := e.run(f)
	if _, err := e.svc.Force(t.Context(), e.hh, im.ID, e.user, "x"); err == nil {
		t.Fatal("a one-letter reason was accepted")
	}
	forced, err := e.svc.Force(t.Context(), e.hh, im.ID, e.user, "bank rounds the closing balance")
	if err != nil {
		t.Fatal(err)
	}
	wantProblem(t, forced, imports.StatusCommitted, "")
	if e.txns() != 3 {
		t.Fatalf("%d txns after force", e.txns())
	}
	var reason string
	var by uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT forced_reason, forced_by FROM import WHERE id = $1`, im.ID).Scan(&reason, &by); err != nil || by != e.user {
		t.Fatalf("forced_by %v (%v)", by, err)
	}
	var after string
	if err := e.pool.QueryRow(t.Context(), `SELECT after::text FROM audit_event WHERE action = 'import.force'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after, `"difference_cents": 1`) && !strings.Contains(after, `"difference_cents":1`) {
		t.Fatalf("audit lacks the difference: %s", after)
	}
	if strings.Contains(after, "COFFEE") {
		t.Fatal("audit carries a descriptor")
	}
	// A balanced or committed import cannot be forced.
	_, err = e.svc.Force(t.Context(), e.hh, im.ID, e.user, "again please")
	assertStatus(t, err, 409)
}

func TestDatabaseRefusesUnbalancedCommit(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.closing = c(-10001)
	im := e.run(f)
	_, err := e.pool.Exec(t.Context(),
		`UPDATE import SET status = 'committed', committed_at = now() WHERE id = $1`, im.ID)
	if err == nil {
		t.Fatal("the database accepted a committed import that does not balance")
	}
}

// --- overlap, dedupe ----------------------------------------------------------

func TestIdenticalSameDayPurchasesBothSurvive(t *testing.T) {
	e := newEnv(t)
	f := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
		opening: c(0), closing: c(-1000),
		lines: []string{"2026-10-05 -250 COFFEE SHOP", "2026-10-05 -250 COFFEE SHOP", "2026-10-05 -250 COFFEE SHOP", "2026-10-06 -250 COFFEE SHOP"},
	}
	wantProblem(t, e.run(f), imports.StatusCommitted, "")
	if e.txns() != 4 {
		t.Fatalf("%d txns, want 4: identical lines are separate purchases", e.txns())
	}
}

func TestSameFileAgainIsTheSameImport(t *testing.T) {
	e := newEnv(t)
	first := e.upload(october(""))
	again := e.upload(october(""))
	if first.ID != again.ID {
		t.Fatal("same bytes made a second import")
	}
	if e.count(`SELECT count(*) FROM import`) != 1 || e.count(`SELECT count(*) FROM statement_file`) != 1 || e.jobsOfKind("import.parse") != 1 {
		t.Fatal("duplicate upload left extra rows or jobs")
	}
	e.process(first.ID)
	again = e.upload(october("")) // after commit
	if again.ID != first.ID || again.Status != imports.StatusCommitted {
		t.Fatalf("after commit: %+v", again)
	}
}

func TestReimportOfSameStatementAddsNothing(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.run(october("")), imports.StatusCommitted, "")
	// A different file (other bytes) holding the same statement.
	again := e.run(october("a trailing note that changes the bytes\n"))
	wantProblem(t, again, imports.StatusCommitted, "")
	if again.NewCount != 0 || e.txns() != 3 {
		t.Fatalf("new %d, txns %d: a re-import must add nothing", again.NewCount, e.txns())
	}
	if e.jobsOfKind("pipeline.after_import") != 1 {
		t.Fatal("a re-import that added nothing queued another pipeline pass")
	}
	d, _ := e.svc.Get(t.Context(), e.hh, again.ID)
	for _, l := range d.Lines {
		if !l.Duplicate {
			t.Errorf("line %d not marked duplicate", l.LineNo)
		}
	}
}

func TestOverlapHeldUntilConfirmedThenOnlyNewLines(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.run(october("")), imports.StatusCommitted, "")
	// A calendar-month export that also covers the end of September and
	// repeats two October lines.
	f := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-09-20", end: "2026-10-10",
		opening: c(-9400), closing: c(-9400 - 600 - 1500 - 2500),
		lines: []string{"2026-09-25 -600 BOOKSHOP", "2026-10-05 -1500 COFFEE SHOP #12", "2026-10-09 -2500 GROCER MART 0042"},
	}
	im := e.run(f)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemOverlap)
	if e.txns() != 3 {
		t.Fatal("overlap hold wrote lines")
	}
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AllowOverlap: true}); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.NewCount != 1 || e.txns() != 4 {
		t.Fatalf("new %d, txns %d: only the September line is new", im.NewCount, e.txns())
	}
}

func TestSharedBoundaryDayIsNotAnOverlap(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.run(october("")), imports.StatusCommitted, "")
	nov := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-31", end: "2026-11-30",
		opening: c(-10000), closing: c(-10100), lines: []string{"2026-10-31 -100 LATE ONE"},
	}
	wantProblem(t, e.run(nov), imports.StatusCommitted, "")
}

func TestDiscardRemovesTransactionsAndAllowsReimport(t *testing.T) {
	e := newEnv(t)
	im := e.run(october(""))
	if err := e.svc.Discard(t.Context(), e.hh, im.ID); err != nil {
		t.Fatal(err)
	}
	if e.txns() != 0 {
		t.Fatalf("%d txns left after discard", e.txns())
	}
	if got := e.get(im.ID); got.Status != imports.StatusDiscarded || got.LineCount != 0 {
		t.Fatalf("after discard: %+v", got)
	}
	// Uploading the file again, or retrying the discarded import, makes a new import.
	again := e.upload(october(""))
	if again.ID == im.ID || again.Status != imports.StatusQueued {
		t.Fatalf("re-upload after discard: %+v", again)
	}
	wantProblem(t, e.process(again.ID), imports.StatusCommitted, "")
	if e.txns() != 3 {
		t.Fatalf("%d txns after re-import", e.txns())
	}
	if err := e.svc.Discard(t.Context(), e.hh, im.ID); err != nil {
		t.Fatalf("discarding twice: %v", err)
	}
}

func TestDiscardHandsSharedTransactionsToTheOtherImport(t *testing.T) {
	e := newEnv(t)
	first := e.run(october(""))
	second := e.run(october("same statement, other file\n")) // adds nothing: all lines are first's
	if second.NewCount != 0 {
		t.Fatalf("second added %d", second.NewCount)
	}
	if err := e.svc.Discard(t.Context(), e.hh, first.ID); err != nil {
		t.Fatal(err)
	}
	if e.txns() != 3 {
		t.Fatalf("%d txns: discarding the first import must not remove what the second also covers", e.txns())
	}
	if got := e.get(second.ID); got.NewCount != 3 {
		t.Fatalf("second now owns %d txns", got.NewCount)
	}
}

func TestRetry(t *testing.T) {
	e := newEnv(t)
	f := october("")
	f.last4 = "5555"
	im := e.run(f)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	// The household adds the account, then retries.
	e.addAccount(e.hh, "Other card", "Testbank", "credit", "5555")
	got, err := e.svc.Retry(t.Context(), e.hh, im.ID)
	if err != nil || got.Status != imports.StatusQueued || got.LineCount != 0 {
		t.Fatalf("retry: %+v %v", got, err)
	}
	wantProblem(t, e.process(im.ID), imports.StatusCommitted, "")
	_, err = e.svc.Retry(t.Context(), e.hh, im.ID)
	assertStatus(t, err, 409)

	// Retry of a discarded import is a new import.
	if err := e.svc.Discard(t.Context(), e.hh, im.ID); err != nil {
		t.Fatal(err)
	}
	n, err := e.svc.Retry(t.Context(), e.hh, im.ID)
	if err != nil || n.ID == im.ID || n.Status != imports.StatusQueued {
		t.Fatalf("retry of discarded: %+v %v", n, err)
	}
	n2, err := e.svc.Retry(t.Context(), e.hh, im.ID)
	if err != nil || n2.ID != n.ID {
		t.Fatalf("a second retry made another import: %v %v", n2.ID, err)
	}
}

func TestResolveOnlyWhileWaiting(t *testing.T) {
	e := newEnv(t)
	im := e.run(october(""))
	_, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AllowOverlap: true})
	assertStatus(t, err, 409)
}

func TestUploadChecks(t *testing.T) {
	e := newEnv(t)
	up := func(body []byte, acct *uuid.UUID) error {
		_, err := e.svc.Upload(t.Context(), e.hh, imports.UploadInput{Filename: "a.pdf", AccountID: acct, Via: "web", UserID: e.user, Body: bytes.NewReader(body)})
		return err
	}
	assertStatus(t, up(nil, nil), 400)
	assertStatus(t, up([]byte("x"), ptrID(uuid.New())), 400)
	assertStatus(t, up(bytes.Repeat([]byte("a"), imports.MaxUploadBytes+1), nil), 413)
	if err := up(bytes.Repeat([]byte("a"), imports.MaxUploadBytes), nil); err != nil {
		t.Fatalf("a file of exactly the limit: %v", err)
	}
	// Archived accounts are refused.
	e.exec(`UPDATE account SET archived_at = now() WHERE id = $1`, e.account)
	assertStatus(t, up([]byte("y"), &e.account), 400)
	// Nothing was stored for the refused ones.
	if n := e.count(`SELECT count(*) FROM statement_file`); n != 1 {
		t.Fatalf("%d files stored", n)
	}
}

func TestUploadRecordsHowAndByWhom(t *testing.T) {
	e := newEnv(t)
	im, err := e.svc.Upload(t.Context(), e.hh, imports.UploadInput{
		Filename: `C:\Users\x\Downloads\../evil\x.pdf` + "\x00\n", Via: "shortcut", UserID: e.user, Body: strings.NewReader("FAKE\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if im.Via != "shortcut" || im.FileName != "x.pdf" {
		t.Fatalf("via %q name %q", im.Via, im.FileName)
	}
	var by uuid.UUID
	if err := e.pool.QueryRow(t.Context(), `SELECT uploaded_by FROM statement_file`).Scan(&by); err != nil || by != e.user {
		t.Fatalf("uploaded_by %v %v", by, err)
	}
	if _, err := e.svc.Upload(t.Context(), e.hh, imports.UploadInput{Via: "carrier pigeon", Body: strings.NewReader("x")}); err == nil {
		t.Fatal("unknown channel accepted")
	}
}

func TestFileDownloadAndRedacted(t *testing.T) {
	e := newEnv(t)
	im := e.run(october(""))
	f, err := e.svc.OpenFile(t.Context(), e.hh, im.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(f.Body)
	_ = f.Body.Close()
	if !bytes.Equal(got, october("").bytes()) {
		t.Fatal("downloaded file differs from the upload")
	}
	r, err := e.svc.Redacted(t.Context(), e.hh, im.ID)
	if err != nil || r != "REDACTED 1" {
		t.Fatalf("redacted %q %v", r, err)
	}
}

// --- household scoping ---------------------------------------------------------

func TestOtherHouseholdSeesNothing(t *testing.T) {
	e := newEnv(t)
	im := e.run(october(""))
	other, otherUser := e.household("Other")
	ctx := t.Context()
	notFound := func(name string, err error) {
		t.Helper()
		if ae, ok := apperr.As(err); !ok || ae.Status != 404 {
			t.Errorf("%s: %v, want 404", name, err)
		}
	}
	_, err := e.svc.Get(ctx, other, im.ID)
	notFound("get", err)
	_, err = e.svc.Resolve(ctx, other, im.ID, imports.Answers{AllowOverlap: true})
	notFound("resolve", err)
	_, err = e.svc.Retry(ctx, other, im.ID)
	notFound("retry", err)
	notFound("discard", e.svc.Discard(ctx, other, im.ID))
	_, err = e.svc.Force(ctx, other, im.ID, otherUser, "not yours at all")
	notFound("force", err)
	_, err = e.svc.OpenFile(ctx, other, im.ID)
	notFound("file", err)
	_, err = e.svc.Redacted(ctx, other, im.ID)
	notFound("redacted", err)
	if list, err := e.svc.List(ctx, other, nil, 50); err != nil || len(list) != 0 {
		t.Fatalf("list: %v %v", list, err)
	}
	// And the job refuses an id from another household without touching it.
	if err := e.svc.Process(ctx, other, im.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.get(im.ID); got.Status != imports.StatusCommitted {
		t.Fatal("another household's job changed the import")
	}
	// The same file uploaded by the other household is its own import and ledger.
	otherAcct := e.addAccount(other, "Theirs", "Testbank", "credit", "1234")
	up, err := e.svc.Upload(ctx, other, imports.UploadInput{Via: "web", UserID: otherUser, Body: bytes.NewReader(october("").bytes())})
	if err != nil || up.ID == im.ID {
		t.Fatalf("other upload: %+v %v", up, err)
	}
	if err := e.svc.Process(ctx, other, up.ID); err != nil {
		t.Fatal(err)
	}
	d, _ := e.svc.Get(ctx, other, up.ID)
	if d.Import.AccountID == nil || *d.Import.AccountID != otherAcct || d.Import.Status != imports.StatusCommitted {
		t.Fatalf("other household's import: %+v", d.Import)
	}
	if e.txns() != 3 || e.count(`SELECT count(*) FROM txn WHERE household_id = $1`, other) != 3 {
		t.Fatal("transactions crossed households")
	}
}

// --- concurrency ----------------------------------------------------------------

func TestConcurrentUploadsOfOneFileMakeOneImport(t *testing.T) {
	e := newEnv(t)
	const n = 12
	ids := make([]uuid.UUID, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			im, err := e.svc.Upload(t.Context(), e.hh, imports.UploadInput{Via: "web", UserID: e.user, Body: bytes.NewReader(october("").bytes())})
			if err != nil {
				t.Errorf("upload %d: %v", i, err)
				return
			}
			ids[i] = im.ID
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("uploads returned different imports: %v", ids)
		}
	}
	if e.count(`SELECT count(*) FROM import`) != 1 || e.count(`SELECT count(*) FROM statement_file`) != 1 {
		t.Fatal("concurrent uploads left more than one import")
	}
	if e.jobsOfKind("import.parse") != 1 {
		t.Fatalf("%d parse jobs for one import", e.jobsOfKind("import.parse"))
	}
}

func TestConcurrentUploadsOfADiscardedFileMakeOneNewImport(t *testing.T) {
	e := newEnv(t)
	im := e.run(october(""))
	if err := e.svc.Discard(t.Context(), e.hh, im.ID); err != nil {
		t.Fatal(err)
	}
	const n = 8
	ids := make([]uuid.UUID, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := e.svc.Upload(t.Context(), e.hh, imports.UploadInput{Via: "web", UserID: e.user, Body: bytes.NewReader(october("").bytes())})
			if err != nil {
				t.Errorf("upload: %v", err)
				return
			}
			ids[i] = got.ID
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] || id == im.ID {
			t.Fatalf("ids %v", ids)
		}
	}
	if n := e.count(`SELECT count(*) FROM import WHERE status <> 'discarded'`); n != 1 {
		t.Fatalf("%d live imports", n)
	}
}

func TestConcurrentJobsForOneImportCommitOnce(t *testing.T) {
	e := newEnv(t)
	im := e.upload(october(""))
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := e.svc.Process(t.Context(), e.hh, im.ID); err != nil {
				t.Errorf("process: %v", err)
			}
		}()
	}
	wg.Wait()
	wantProblem(t, e.get(im.ID), imports.StatusCommitted, "")
	if e.txns() != 3 || e.count(`SELECT count(*) FROM audit_event WHERE action = 'import.commit'`) != 1 {
		t.Fatalf("%d txns, committed more than once", e.txns())
	}
}

// Two files of one account that overlap, committed at the same moment, must
// neither lose a line nor duplicate one nor fail.
func TestConcurrentOverlappingImportsNeverDuplicate(t *testing.T) {
	for round := range 5 {
		e := newEnv(t)
		a := fx{
			institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
			opening: c(0), closing: c(-300),
			lines: []string{"2026-10-05 -100 SHOP A", "2026-10-06 -100 SHOP B", "2026-10-07 -100 SHOP C"},
		}
		b := fx{ // same lines, as a bank export that also holds the allow-overlap answer
			institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
			opening: c(0), closing: c(-300), extra: "other file\n",
			lines: []string{"2026-10-05 -100 SHOP A", "2026-10-06 -100 SHOP B", "2026-10-07 -100 SHOP C"},
		}
		ia, ib := e.upload(a), e.upload(b)
		var wg sync.WaitGroup
		for _, id := range []uuid.UUID{ia.ID, ib.ID} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := e.svc.Process(t.Context(), e.hh, id); err != nil {
					t.Errorf("round %d: %v", round, err)
				}
			}()
		}
		wg.Wait()
		if e.txns() != 3 {
			t.Fatalf("round %d: %d txns, want 3", round, e.txns())
		}
		ga, gb := e.get(ia.ID), e.get(ib.ID)
		// One of them commits and adds all three; the other commits adding none (all duplicates)
		// or is held for overlap if it ran first and the other had not yet committed.
		if ga.NewCount+gb.NewCount != 3 {
			t.Fatalf("round %d: new counts %d + %d", round, ga.NewCount, gb.NewCount)
		}
		if ga.Status != imports.StatusCommitted || gb.Status != imports.StatusCommitted {
			t.Fatalf("round %d: statuses %s %s", round, ga.Status, gb.Status)
		}
	}
}

func assertStatus(t *testing.T, err error, status int) {
	t.Helper()
	ae, ok := apperr.As(err)
	if !ok || ae.Status != status {
		t.Fatalf("error %v, want HTTP %d", err, status)
	}
}

func ptrID(id uuid.UUID) *uuid.UUID { return &id }

// Partly overlapping files processed at the same moment: the per-account lock
// lets exactly one of them in; the other sees it and waits for confirmation.
func TestConcurrentPartlyOverlappingImportsOnlyOneCommits(t *testing.T) {
	for round := range 5 {
		e := newEnv(t)
		a := fx{
			institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
			opening: c(0), closing: c(-300),
			lines: []string{"2026-10-05 -100 SHOP A", "2026-10-06 -100 SHOP B", "2026-10-25 -100 SHOP C"},
		}
		b := fx{
			institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-20", end: "2026-11-20",
			opening: c(-200), closing: c(-400),
			lines: []string{"2026-10-25 -100 SHOP C", "2026-11-05 -100 SHOP D"},
		}
		ia, ib := e.upload(a), e.upload(b)
		var wg sync.WaitGroup
		for _, id := range []uuid.UUID{ia.ID, ib.ID} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := e.svc.Process(t.Context(), e.hh, id); err != nil {
					t.Errorf("round %d: %v", round, err)
				}
			}()
		}
		wg.Wait()
		ga, gb := e.get(ia.ID), e.get(ib.ID)
		committed := 0
		for _, g := range []imports.Import{ga, gb} {
			switch {
			case g.Status == imports.StatusCommitted:
				committed++
			case g.Status == imports.StatusNeedsInput && g.Problem == imports.ProblemOverlap:
			default:
				t.Fatalf("round %d: unexpected %s/%s", round, g.Status, g.Problem)
			}
		}
		if committed != 1 {
			t.Fatalf("round %d: %d imports committed, want exactly 1 (%s, %s)", round, committed, ga.Status, gb.Status)
		}
		if n := e.txns(); n != ga.NewCount+gb.NewCount {
			t.Fatalf("round %d: %d txns", round, n)
		}
	}
}

// A statement that shares only its boundary day with an earlier one, but whose
// lines are partly skipped as already present, is held: a genuine second
// purchase of the same merchant and amount that day would be skipped with them.
func TestBoundaryDayWithSkippedLinesIsHeld(t *testing.T) {
	e := newEnv(t)
	wantProblem(t, e.run(fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
		opening: c(0), closing: c(-100), lines: []string{"2026-10-31 -100 COFFEE SHOP"},
	}), imports.StatusCommitted, "")
	im := e.run(fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-31", end: "2026-11-30",
		opening: c(0), closing: c(-300),
		lines: []string{"2026-10-31 -100 COFFEE SHOP", "2026-10-31 -100 COFFEE SHOP", "2026-11-02 -100 TEA"},
	})
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemOverlap)
}

func TestOCRFlagIsStored(t *testing.T) {
	e := newEnv(t)
	im := e.run(fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-10-01", end: "2026-10-31",
		opening: c(0), closing: c(-100), lines: []string{"2026-10-05 -100 COFFEE"}, extra: "OCRDOC",
	})
	if !im.OCRUsed {
		t.Fatal("ocr_used not stored")
	}
}
