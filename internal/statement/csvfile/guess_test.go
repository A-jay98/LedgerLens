package csvfile_test

import (
	"slices"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

func TestGuessFromEnglishHeader(t *testing.T) {
	pv := csvfile.Inspect("Transaction Date,Details,Debit,Credit,Balance\n2026-10-05,SHOP,4.50,,100.00\n2026-10-06,PAY,,10.00,110.00\n")
	g := pv.Guess
	if g.HasHeader == nil || !*g.HasHeader || g.DateColumn != 0 || g.DescriptionColumn != 1 {
		t.Fatalf("guess = %+v", g)
	}
	if g.DebitColumn == nil || *g.DebitColumn != 2 || g.CreditColumn == nil || *g.CreditColumn != 3 || g.AmountColumn != nil {
		t.Errorf("debit/credit = %+v", g)
	}
	if g.BalanceColumn == nil || *g.BalanceColumn != 4 {
		t.Errorf("balance = %v", g.BalanceColumn)
	}
	if g.DateFormat != "2006-1-2" {
		t.Errorf("date format = %q", g.DateFormat)
	}
}

func TestGuessHeaderlessFiveColumnPreset(t *testing.T) {
	pv := csvfile.Inspect("2026-10-05,COFFEE SHOP,4.50,,4500********1234\n2026-10-06,PAYMENT,,200.00,4500********1234\n")
	g := pv.Guess
	if pv.Preset == "" || *g.HasHeader || g.DescriptionColumn != 1 || *g.DebitColumn != 2 || *g.CreditColumn != 3 || *g.CardColumn != 4 {
		t.Fatalf("preset = %q guess = %+v", pv.Preset, g)
	}
}

func TestGuessWealthsimpleShapedHeader(t *testing.T) {
	pv := csvfile.Inspect("date,transaction,description,amount,balance,currency\n2026-10-05,BUY,SOME FUND,-100.00,900.00,CAD\n2026-10-06,DIV,SOME FUND,5.00,905.00,CAD\n")
	g := pv.Guess
	if g.DescriptionColumn != 2 || g.AmountColumn == nil || *g.AmountColumn != 3 || *g.BalanceColumn != 4 || *g.CurrencyColumn != 5 {
		t.Fatalf("guess = %+v", g)
	}
}

func TestAmbiguousDayMonthIsNotGuessed(t *testing.T) {
	pv := csvfile.Inspect("Date,Description,Amount\n03/04/2026,A,-1.00\n05/06/2026,B,-2.00\n")
	if pv.Guess.DateFormat != "" {
		t.Errorf("guessed %q for an ambiguous date", pv.Guess.DateFormat)
	}
	if !slices.Contains(pv.DateFormats, "2/1/2006") || !slices.Contains(pv.DateFormats, "1/2/2006") {
		t.Errorf("formats = %v", pv.DateFormats)
	}
	// One value with a day above 12 settles it.
	pv = csvfile.Inspect("Date,Description,Amount\n03/04/2026,A,-1.00\n25/04/2026,B,-2.00\n")
	if pv.Guess.DateFormat != "2/1/2006" {
		t.Errorf("format = %q", pv.Guess.DateFormat)
	}
}

func TestGuessPositiveChargesAreInverted(t *testing.T) {
	pv := csvfile.Inspect("Date,Description,Amount\n2026-10-05,A,4.00\n2026-10-06,B,5.00\n2026-10-07,C,6.00\n")
	if pv.Guess.InvertAmount == nil || !*pv.Guess.InvertAmount {
		t.Error("an amount column with no negatives is probably charges as positives")
	}
	pv = csvfile.Inspect("Date,Description,Amount\n2026-10-05,A,-4.00\n2026-10-06,B,5.00\n2026-10-07,C,-6.00\n")
	if pv.Guess.InvertAmount != nil {
		t.Error("signed amounts need no inversion")
	}
}

func TestGuessSemicolonAndPreviewRows(t *testing.T) {
	text := "Date;Description;Amount\n"
	for range 20 {
		text += "2026-10-05;SHOP;-1.00\n"
	}
	pv := csvfile.Inspect(text)
	if pv.Delimiter != ";" || len(pv.Rows) != 8 || pv.Columns != 3 {
		t.Errorf("delimiter %q rows %d cols %d", pv.Delimiter, len(pv.Rows), pv.Columns)
	}
}

func TestInspectOnGarbageDoesNotPanic(_ *testing.T) {
	for _, s := range []string{"", "\n\n", "a", "\"unterminated,\nx", ",,,\n,,,\n"} {
		_ = csvfile.Inspect(s)
	}
}

func TestGuessDebitCreditFromDataUnderUnknownHeaders(t *testing.T) {
	pv := csvfile.Inspect("Date,Description,Out,In\n2026-10-05,SHOP,4.50,\n2026-10-06,PAY,,10.00\n")
	g := pv.Guess
	if g.DebitColumn == nil || g.CreditColumn == nil || g.AmountColumn != nil {
		t.Fatalf("guess = %+v", g)
	}
}

func TestGuessHeaderlessFourColumnPreset(t *testing.T) {
	pv := csvfile.Inspect("2026-10-05,GROCERY,45.10,\n2026-10-06,PAYROLL,,1200.00\n")
	g := pv.Guess
	if pv.Preset != "date, description, debit, credit" || *g.HasHeader || g.CardColumn != nil || *g.DebitColumn != 2 || *g.CreditColumn != 3 {
		t.Fatalf("preset = %q guess = %+v", pv.Preset, g)
	}
	if g.DateFormat != "2006-1-2" {
		t.Errorf("date format = %q", g.DateFormat)
	}
}

func TestGuessWealthsimpleChequingHeaders(t *testing.T) {
	// Column names as listed on Wealthsimple's help page for the chequing CSV.
	pv := csvfile.Inspect("transaction_date,activity_sub_type,net_cash_amount\n2026-10-05,Purchase,-4.50\n2026-10-06,Deposit,10.00\n")
	g := pv.Guess
	if g.DateColumn != 0 || g.DescriptionColumn != 1 || g.AmountColumn == nil || *g.AmountColumn != 2 {
		t.Fatalf("guess = %+v", g)
	}
	pv = csvfile.Inspect("Date and time,Payee,Amount,Currency\n2026-10-05 14:03:11,SHOP,-4.50,CAD\n2026-10-06 09:00:00,EMPLOYER,10.00,CAD\n")
	g = pv.Guess
	if g.DateColumn != 0 || g.DescriptionColumn != 1 || *g.AmountColumn != 2 || *g.CurrencyColumn != 3 || g.DateFormat != "2006-1-2" {
		t.Fatalf("guess = %+v", g)
	}
}

func TestHeaderlessFourColumnNeedsBothMoneyColumns(t *testing.T) {
	for _, in := range []string{
		"2026-10-05,A,4.50,\n2026-10-06,B,5.00,\n",
		"2026-10-05,A,4.50,10.00\n2026-10-06,B,,3.00\n",
	} {
		if pv := csvfile.Inspect(in); pv.Preset != "" {
			t.Errorf("preset %q for %q", pv.Preset, in)
		}
	}
}
