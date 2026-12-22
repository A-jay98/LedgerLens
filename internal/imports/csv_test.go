package imports_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

func ip(n int) *int   { return &n }
func bp(b bool) *bool { return &b }

// A made-up export: headerless, as one bank is reported to write it.
const octoberCSV = `2026-10-05,COFFEE SHOP #12,15.00,,4500********1234
2026-10-09,GROCER MART 0042,25.00,,4500********1234
2026-10-20,PAYMENT RECEIVED,,40.00,4500********1234
`

var headerless = csvfile.Profile{
	HasHeader: bp(false), DateColumn: 0, DescriptionColumn: 1, DebitColumn: ip(2), CreditColumn: ip(3),
	CardColumn: ip(4), DateFormat: "2006-1-2",
}

func (e *env) uploadCSV(text string, account *uuid.UUID) imports.Import {
	e.t.Helper()
	im, err := e.svc.Upload(e.t.Context(), e.hh, imports.UploadInput{
		Filename: "export.csv", AccountID: account, Via: "web", UserID: e.user, Body: bytes.NewReader([]byte(text)),
	})
	if err != nil {
		e.t.Fatalf("upload: %v", err)
	}
	return im
}

func (e *env) mapCSV(id uuid.UUID, p csvfile.Profile, account *uuid.UUID) (imports.Import, error) {
	e.t.Helper()
	return e.svc.Resolve(e.t.Context(), e.hh, id, imports.Answers{CSV: &p, AccountID: account})
}

func (e *env) profileOf(account uuid.UUID) string {
	e.t.Helper()
	var s *string
	if err := e.pool.QueryRow(e.t.Context(), `SELECT csv_profile::text FROM account WHERE id = $1`, account).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	if s == nil {
		return ""
	}
	return *s
}

func TestCSVFirstTimeMappingThenAutomatic(t *testing.T) {
	e := newEnv(t)
	im := e.process(e.uploadCSV(octoberCSV, &e.account).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemUnknownLayout)
	d, err := e.svc.Get(t.Context(), e.hh, im.ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.CSV == nil || len(d.CSV.Rows) != 3 || d.CSV.Preset == "" {
		t.Fatalf("preview = %+v", d.CSV)
	}
	if e.profileOf(e.account) != "" {
		t.Fatal("nothing is saved before the person confirms")
	}

	// Confirm the pre-fill; without balances the import asks for them next.
	if _, err := e.mapCSV(im.ID, d.CSV.Guess, nil); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss)
	if im.ParserID != "csv" || im.LineCount != 3 || im.PeriodStart == nil {
		t.Fatalf("import = %+v", im)
	}
	if e.profileOf(e.account) == "" {
		t.Fatal("the mapping should be saved on the account")
	}
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{OpeningCents: c(-10000), ClosingCents: c(-10000 - 1500 - 2500 + 4000)}); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.process(im.ID), imports.StatusCommitted, "")
	if e.txns() != 3 {
		t.Fatalf("%d txns", e.txns())
	}
	var amount int64
	if err := e.pool.QueryRow(t.Context(), `SELECT amount_cents FROM txn WHERE description LIKE 'COFFEE%'`).Scan(&amount); err != nil || amount != -1500 {
		t.Fatalf("debit amount = %d, %v", amount, err)
	}

	// Next month: no account given, no questions about columns, opening carried over.
	nov := "2026-11-03,TEA ROOM,3.00,,4500********1234\n2026-11-04,REFUND TEA,,1.00,4500********1234\n"
	im = e.process(e.uploadCSV(nov, nil).ID)
	if im.Status != imports.StatusNeedsInput || im.Problem != imports.ProblemBalancesMiss {
		// No balance column: the closing is still needed, but the account and layout were found.
		t.Fatalf("status/problem = %s/%s (%s)", im.Status, im.Problem, im.Detail)
	}
	if im.AccountID == nil || *im.AccountID != e.account || im.Opening == nil || *im.Opening != -10000-1500-2500+4000 {
		t.Fatalf("account %v opening %v", im.AccountID, im.Opening)
	}
}

func TestCSVWithBalanceColumnBalancesAndContinues(t *testing.T) {
	e := newEnv(t)
	p := csvfile.Profile{HasHeader: bp(true), DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), BalanceColumn: ip(3), DateFormat: "2/1/2006"}
	oct := "Date,Description,Amount,Balance\n05/10/2026,COFFEE,-15.00,985.00\n20/10/2026,PAYROLL,500.00,1485.00\n"
	im := e.process(e.uploadCSV(oct, &e.account).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemUnknownLayout)
	if _, err := e.mapCSV(im.ID, p, nil); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.Opening == nil || *im.Opening != 100000 || im.Closing == nil || *im.Closing != 148500 || im.BalanceSource != "statement" {
		t.Fatalf("balances %v %v %q", im.Opening, im.Closing, im.BalanceSource)
	}
	nov := "Date,Description,Amount,Balance\n03/11/2026,RENT,-1000.00,485.00\n04/11/2026,COFFEE,-5.00,480.00\n"
	// Nothing in the file names the account: even the only fitting mapping is confirmed, not assumed.
	im = e.process(e.uploadCSV(nov, nil).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	if im.AccountID != nil || e.txns() != 2 {
		t.Fatalf("an unconfirmed CSV must not be filed: account %v, %d txns", im.AccountID, e.txns())
	}
	d, err := e.svc.Get(t.Context(), e.hh, im.ID)
	if err != nil || d.SuggestedAccount == nil || *d.SuggestedAccount != e.account {
		t.Fatalf("suggestion = %v, %v", d.SuggestedAccount, err)
	}
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AccountID: &e.account}); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusCommitted, "")
	if im.Gap {
		t.Error("a month that continues the last must not be flagged as a gap")
	}
}

func TestCSVWrongMappingGoesBackToTheForm(t *testing.T) {
	e := newEnv(t)
	oct := "Date,Description,Amount\n25/10/2026,SECRET MERCHANT,-1.00\n"
	im := e.process(e.uploadCSV(oct, &e.account).ID)
	bad := csvfile.Profile{HasHeader: bp(true), DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), DateFormat: "1/2/2006"} // month first
	if _, err := e.mapCSV(im.ID, bad, nil); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemUnknownLayout)
	if !strings.Contains(im.Detail, "Row 2") || strings.Contains(im.Detail, "SECRET") || strings.Contains(im.Detail, "25/10") {
		t.Fatalf("detail = %q", im.Detail)
	}
	good := bad
	good.DateFormat = "2/1/2006"
	if _, err := e.mapCSV(im.ID, good, nil); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss)
}

func TestCSVAnotherCurrencyIsHeld(t *testing.T) {
	e := newEnv(t)
	p := csvfile.Profile{HasHeader: bp(true), DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), CurrencyColumn: ip(3), DateFormat: "2006-1-2"}
	im := e.process(e.uploadCSV("Date,Description,Amount,Currency\n2026-10-05,SHOP,-1.00,USD\n", &e.account).ID)
	if _, err := e.mapCSV(im.ID, p, nil); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.process(im.ID), imports.StatusFailed, imports.ProblemCurrency)
}

func TestCSVMappingIsValidatedAndScoped(t *testing.T) {
	e := newEnv(t)
	im := e.process(e.uploadCSV(octoberCSV, nil).ID) // no account yet
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemUnknownLayout)

	_, err := e.mapCSV(im.ID, headerless, nil)
	assertStatus(t, err, 400) // which account is it for?

	incomplete := csvfile.Profile{DateColumn: 0, DescriptionColumn: 1, DateFormat: "2006-1-2"}
	_, err = e.mapCSV(im.ID, incomplete, &e.account)
	assertStatus(t, err, 400)

	otherHH, _ := e.household("Other")
	foreign := e.addAccount(otherHH, "Theirs", "Testbank", "credit", "9999")
	_, err = e.mapCSV(im.ID, headerless, &foreign)
	assertStatus(t, err, 400)
	if e.profileOf(foreign) != "" || e.profileOf(e.account) != "" {
		t.Fatal("a rejected mapping must save nothing")
	}

	// A PDF has no columns to map.
	held := october("held")
	held.last4 = "5555" // no such account: the import waits
	pdf := e.run(held)
	wantProblem(t, pdf, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	_, err = e.mapCSV(pdf.ID, headerless, &e.account)
	assertStatus(t, err, 400)

	// With an account, it works, and another household never sees the profile.
	if _, err := e.mapCSV(im.ID, headerless, &e.account); err != nil {
		t.Fatal(err)
	}
	other := e.addAccount(otherHH, "Theirs too", "Testbank", "credit", "8888")
	// The other household has a mapping that would read this file too; it must not be seen.
	e.exec(`UPDATE account SET csv_profile = $2::jsonb WHERE id = $1`, other,
		`{"hasHeader":false,"dateColumn":0,"descriptionColumn":1,"debitColumn":2,"creditColumn":3,"dateFormat":"2006-1-2"}`)
	got := e.process(im.ID)
	if got.AccountID == nil || *got.AccountID != e.account {
		t.Fatalf("account = %v", got.AccountID)
	}
}

func TestCSVTwoAccountsWithOneMappingAskWhich(t *testing.T) {
	e := newEnv(t)
	second := e.addAccount(e.hh, "Second card", "Testbank", "credit", "4321")
	for _, a := range []uuid.UUID{e.account, second} {
		raw := `{"hasHeader":false,"dateColumn":0,"descriptionColumn":1,"debitColumn":2,"creditColumn":3,"dateFormat":"2006-1-2"}`
		e.exec(`UPDATE account SET csv_profile = $2::jsonb WHERE id = $1`, a, raw)
	}
	im := e.process(e.uploadCSV(octoberCSV, nil).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, imports.Answers{AccountID: &second}); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss)
	if im.AccountID == nil || *im.AccountID != second {
		t.Fatalf("account = %v", im.AccountID)
	}
}

func TestCSVUnbalancedCanBeRemapped(t *testing.T) {
	e := newEnv(t)
	csv := "2026-10-05,COFFEE SHOP,15.00,,\n2026-10-09,GROCER,25.00,,\n2026-10-20,PAYMENT,,10.00,\n"
	// Debit and credit read the wrong way round: the lines miss the balances.
	swapped := csvfile.Profile{HasHeader: bp(false), DateColumn: 0, DescriptionColumn: 1, DebitColumn: ip(3), CreditColumn: ip(2), DateFormat: "2006-1-2"}
	im := e.process(e.uploadCSV(csv, &e.account).ID)
	if _, err := e.mapCSV(im.ID, swapped, nil); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss)
	answers := imports.Answers{OpeningCents: c(-10000), ClosingCents: c(-13000)}
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, answers); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusUnbalanced, imports.ProblemUnbalanced)
	d, _ := e.svc.Get(t.Context(), e.hh, im.ID)
	if d.CSV == nil {
		t.Fatal("an unbalanced CSV offers its mapping again")
	}
	if _, err := e.mapCSV(im.ID, headerless, nil); err != nil {
		t.Fatal(err)
	}
	im = e.process(im.ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss) // remapping starts over, so the balances are asked for again
	if _, err := e.svc.Resolve(t.Context(), e.hh, im.ID, answers); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, e.process(im.ID), imports.StatusCommitted, "")
}

// Two cards of one bank share a layout. Only the card number in the file may file it unasked.
func TestCSVTwoAccountsSharingALayoutNeverGuess(t *testing.T) {
	e := newEnv(t) // e.account is the card ending 1234
	second := e.addAccount(e.hh, "Second card", "Testbank", "credit", "4321")
	raw := `{"hasHeader":false,"dateColumn":0,"descriptionColumn":1,"debitColumn":2,"creditColumn":3,"cardColumn":4,"dateFormat":"2006-1-2"}`
	for _, a := range []uuid.UUID{e.account, second} {
		e.exec(`UPDATE account SET csv_profile = $2::jsonb WHERE id = $1`, a, raw)
	}
	file := func(card string) string {
		return "2026-10-05,COFFEE,15.00,," + card + "\n2026-10-06,PAYMENT,,40.00," + card + "\n"
	}

	// The card number picks the second account by itself.
	im := e.process(e.uploadCSV(file("4500********4321"), nil).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemBalancesMiss)
	if im.AccountID == nil || *im.AccountID != second {
		t.Fatalf("account = %v, want the card ending 4321", im.AccountID)
	}

	// A card number no account has: ask, with nothing filed and nothing pre-selected.
	im = e.process(e.uploadCSV(file("4500********9999"), nil).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	if im.AccountID != nil {
		t.Fatalf("filed under %v without being asked", im.AccountID)
	}
	d, _ := e.svc.Get(t.Context(), e.hh, im.ID)
	if d.SuggestedAccount != nil {
		t.Fatalf("two accounts fit, so nothing may be pre-selected: %v", d.SuggestedAccount)
	}

	// One account's mapping fits, but the file names another card: do not pre-select the wrong one.
	e.exec(`UPDATE account SET csv_profile = NULL WHERE id = $1`, second)
	im = e.process(e.uploadCSV(file("4500********9999"), nil).ID)
	wantProblem(t, im, imports.StatusNeedsInput, imports.ProblemAccountUnknown)
	if d, _ := e.svc.Get(t.Context(), e.hh, im.ID); d.SuggestedAccount != nil {
		t.Fatalf("the card number contradicts the only fitting account, yet %v was suggested", d.SuggestedAccount)
	}
	e.exec(`UPDATE account SET csv_profile = $2::jsonb WHERE id = $1`, second, raw)

	// Two cards in one file say nothing about the account either.
	mixed := "2026-10-05,A,1.00,,4500********1234\n2026-10-06,B,2.00,,4500********4321\n"
	wantProblem(t, e.process(e.uploadCSV(mixed, nil).ID), imports.StatusNeedsInput, imports.ProblemAccountUnknown)

	// No card column: the same.
	plain := `{"hasHeader":false,"dateColumn":0,"descriptionColumn":1,"debitColumn":2,"creditColumn":3,"dateFormat":"2006-1-2"}`
	e.exec(`UPDATE account SET csv_profile = $2::jsonb WHERE id IN ($1, $3)`, e.account, plain, second)
	wantProblem(t, e.process(e.uploadCSV("2026-10-05,C,3.00,,\n2026-10-06,D,4.00,,\n", nil).ID), imports.StatusNeedsInput, imports.ProblemAccountUnknown)
}
