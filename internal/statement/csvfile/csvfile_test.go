package csvfile_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/csvfile"
)

func ip(n int) *int        { return &n }
func bp(b bool) *bool      { return &b }
func cents(n int64) *int64 { return &n }

var amountProfile = csvfile.Profile{
	HasHeader: bp(true), DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), DateFormat: "2006-1-2",
}

func TestReadQuotedCommasCRLFAndBOM(t *testing.T) {
	text := "\ufeffDate,Description,Amount\r\n2026-10-05,\"COFFEE, SHOP \"\"12\"\"\",-4.50\r\n2026-10-06,PAYROLL,\"1,200.00\"\r\n"
	st, err := csvfile.Read(text, amountProfile)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Lines) != 2 {
		t.Fatalf("lines = %d", len(st.Lines))
	}
	if got := st.Lines[0].Description; got != `COFFEE, SHOP "12"` {
		t.Errorf("description = %q", got)
	}
	if st.Lines[0].AmountCents != -450 || st.Lines[1].AmountCents != 120000 {
		t.Errorf("amounts = %d, %d", st.Lines[0].AmountCents, st.Lines[1].AmountCents)
	}
	if st.Lines[1].PostedOn != statement.Day(2026, 10, 6) {
		t.Errorf("date = %v", st.Lines[1].PostedOn)
	}
}

func TestWindows1252ViaParser(t *testing.T) {
	// 0xE9 is "é" in Windows-1252 and invalid UTF-8.
	data := []byte("Date,Description,Amount\n2026-10-05,CAF\xe9 AU LAIT,-3.00\n")
	st, err := csvfile.Parser{Profile: amountProfile}.Parse(statement.Document{MediaType: statement.MediaCSV, Data: data})
	if err != nil {
		t.Fatal(err)
	}
	if st.Lines[0].Description != "CAFé AU LAIT" {
		t.Errorf("description = %q", st.Lines[0].Description)
	}
}

func TestSignConventions(t *testing.T) {
	text := "Date,Description,Amount\n2026-10-05,SHOP,12.30\n2026-10-06,REFUND,-2.00\n"
	// Default: positive is money in.
	st, _ := csvfile.Read(text, amountProfile)
	if st.Lines[0].AmountCents != 1230 || st.Lines[1].AmountCents != -200 {
		t.Errorf("default: %d %d", st.Lines[0].AmountCents, st.Lines[1].AmountCents)
	}
	// Inverted (a card that prints charges as positive): charge is money out.
	p := amountProfile
	p.InvertAmount = bp(true)
	st, _ = csvfile.Read(text, p)
	if st.Lines[0].AmountCents != -1230 || st.Lines[1].AmountCents != 200 {
		t.Errorf("inverted: %d %d", st.Lines[0].AmountCents, st.Lines[1].AmountCents)
	}
}

func TestDebitCredit(t *testing.T) {
	text := "2026-10-05,GROCER,45.10,,1234\n2026-10-06,SALARY,,2000.00,1234\n2026-10-07,ODD,-3.00,,1234\n"
	p := csvfile.Profile{HasHeader: bp(false), DateColumn: 0, DescriptionColumn: 1, DebitColumn: ip(2), CreditColumn: ip(3), CardColumn: ip(4), DateFormat: "2006-1-2"}
	st, err := csvfile.Read(text, p)
	if err != nil {
		t.Fatal(err)
	}
	got := []int64{st.Lines[0].AmountCents, st.Lines[1].AmountCents, st.Lines[2].AmountCents}
	want := []int64{-4510, 200000, -300}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %d, want %d", i, got[i], want[i])
		}
	}
	if st.Lines[0].Cardholder != "1234" {
		t.Errorf("card = %q", st.Lines[0].Cardholder)
	}
}

func TestAmountFormats(t *testing.T) {
	for in, want := range map[string]int64{
		"$1,234.56": 123456, "(12.30)": -1230, "12.30-": -1230, "-$5": -500, "12,30": 1230,
		"1 234,56": 123456, "\u22127.00": -700, "0.5": 50, "3.100": 310, "+4": 400,
	} {
		text := "Date,Description,Amount\n2026-10-05,X,\"" + in + "\"\n"
		st, err := csvfile.Read(text, amountProfile)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if st.Lines[0].AmountCents != want {
			t.Errorf("%q = %d, want %d", in, st.Lines[0].AmountCents, want)
		}
	}
	for _, bad := range []string{"", "abc", "1.234", "1e5", "--3"} {
		text := "Date,Description,Amount\n2026-10-05,X,\"" + bad + "\"\n"
		if _, err := csvfile.Read(text, amountProfile); err == nil {
			t.Errorf("%q should not read", bad)
		}
	}
}

func TestDelimiters(t *testing.T) {
	for name, text := range map[string]string{
		"semicolon": "Date;Description;Amount\n2026-10-05;SHOP, INC;-1.00\n",
		"tab":       "Date\tDescription\tAmount\n2026-10-05\tSHOP\t-1.00\n",
	} {
		st, err := csvfile.Read(text, amountProfile)
		if err != nil || len(st.Lines) != 1 || st.Lines[0].AmountCents != -100 {
			t.Errorf("%s: %v %+v", name, err, st.Lines)
		}
	}
}

func TestBalancesFromColumn(t *testing.T) {
	p := amountProfile
	p.BalanceColumn = ip(3)
	asc := "Date,Description,Amount,Balance\n2026-10-01,A,-10.00,90.00\n2026-10-02,B,5.00,95.00\n2026-10-03,C,-20.00,75.00\n"
	desc := "Date,Description,Amount,Balance\n2026-10-03,C,-20.00,75.00\n2026-10-02,B,5.00,95.00\n2026-10-01,A,-10.00,90.00\n"
	for name, text := range map[string]string{"ascending": asc, "newest first": desc} {
		st, err := csvfile.Read(text, p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Opening == nil || *st.Opening != 10000 || *st.Closing != 7500 {
			t.Errorf("%s: opening/closing = %v/%v", name, st.Opening, st.Closing)
		}
	}
	// A card that prints what is owed as a positive balance: household sign is negative.
	card := "Date,Description,Amount,Balance\n2026-10-01,A,10.00,110.00\n2026-10-02,B,20.00,130.00\n"
	pc := p
	pc.InvertAmount = bp(true)
	st, _ := csvfile.Read(card, pc)
	if *st.Opening != -10000 || *st.Closing != -13000 {
		t.Errorf("card: %d/%d", *st.Opening, *st.Closing)
	}
	// A blank balance anywhere means none are claimed.
	blank := "Date,Description,Amount,Balance\n2026-10-01,A,-10.00,90.00\n2026-10-02,B,5.00,\n"
	if st, _ := csvfile.Read(blank, p); st.Opening != nil || st.Closing != nil {
		t.Error("partial balances must not be claimed")
	}
}

func TestCurrencyColumn(t *testing.T) {
	p := amountProfile
	p.CurrencyColumn = ip(3)
	st, _ := csvfile.Read("Date,Description,Amount,Currency\n2026-10-05,A,-1.00,CAD\n2026-10-06,B,-2.00,usd\n", p)
	if st.Currency != "USD" {
		t.Errorf("currency = %q", st.Currency)
	}
	st, _ = csvfile.Read("Date,Description,Amount,Currency\n2026-10-05,A,-1.00,CAD\n", p)
	if st.Currency != "CAD" {
		t.Errorf("currency = %q", st.Currency)
	}
}

func TestErrorsNameRowsNotContent(t *testing.T) {
	cases := map[string]string{
		"bad date":    "Date,Description,Amount\nSECRET-DATE,SECRET,1.00\n",
		"bad amount":  "Date,Description,Amount\n2026-10-05,SECRET,SECRET-AMOUNT\n",
		"short row":   "Date,Description,Amount\n2026-10-05,SECRET\n",
		"wrong order": "Date,Description,Amount\n05/10/2026,SECRET,1.00\n",
	}
	for name, text := range cases {
		_, err := csvfile.Read(text, amountProfile)
		var me *csvfile.MappingError
		if !errors.As(err, &me) {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if strings.Contains(me.UserDetail(), "SECRET") || strings.Contains(me.UserDetail(), "05/10") {
			t.Errorf("%s: detail quotes the file: %q", name, me.UserDetail())
		}
		if !strings.Contains(me.UserDetail(), "Row 2") {
			t.Errorf("%s: detail does not name the row: %q", name, me.UserDetail())
		}
	}
}

func TestDateWithTimeOfDay(t *testing.T) {
	st, err := csvfile.Read("Date,Description,Amount\n2026-10-05 14:22:01,A,1.00\n2026-10-06T08:00:00,B,1.00\n", amountProfile)
	if err != nil || st.Lines[1].PostedOn != statement.Day(2026, 10, 6) {
		t.Fatalf("%v %+v", err, st.Lines)
	}
}

func TestValidate(t *testing.T) {
	bad := []csvfile.Profile{
		{DateColumn: 0, DescriptionColumn: 1, DateFormat: "2006-1-2"},                                          // no amount
		{DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), DebitColumn: ip(3), DateFormat: "2006-1-2"}, // both kinds
		{DateColumn: 0, DescriptionColumn: 0, AmountColumn: ip(2), DateFormat: "2006-1-2"},                     // one column, two roles
		{DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), DateFormat: "yyyy-mm-dd"},                   // not a Go layout
		{DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(300), DateFormat: "2006-1-2"},                   // out of range
	}
	for i, p := range bad {
		if err := p.Validate(); err == nil {
			t.Errorf("case %d should be invalid", i)
		}
	}
	if err := amountProfile.Validate(); err != nil {
		t.Error(err)
	}
}

func TestParserNeverClaimsOtherMedia(t *testing.T) {
	p := csvfile.Parser{}
	if p.Detect(statement.Document{MediaType: statement.MediaPDF}) != 0 || p.Detect(statement.Document{MediaType: statement.MediaCSV}) != 1 {
		t.Error("Detect")
	}
	_ = cents
}

func TestSingleRowBalanceClaimsNothing(t *testing.T) {
	p := amountProfile
	p.BalanceColumn = ip(3)
	st, _ := csvfile.Read("Date,Description,Amount,Balance\n2026-10-01,A,10.00,110.00\n", p)
	if st.Opening != nil || st.Closing != nil {
		t.Error("one row cannot show which way balances move")
	}
}

func TestDollarBeforeMinus(t *testing.T) {
	st, err := csvfile.Read("Date,Description,Amount\n2026-10-05,X,$-12.30\n", amountProfile)
	if err != nil || st.Lines[0].AmountCents != -1230 {
		t.Fatalf("%v %+v", err, st.Lines)
	}
}

func TestCardLast4(t *testing.T) {
	p := csvfile.Profile{HasHeader: bp(false), DateColumn: 0, DescriptionColumn: 1, AmountColumn: ip(2), CardColumn: ip(3), DateFormat: "2006-1-2"}
	for text, want := range map[string]string{
		"2026-10-05,A,1.00,4500********1234\n2026-10-06,B,2.00,4500********1234\n": "1234",
		"2026-10-05,A,1.00,4500********1234\n2026-10-06,B,2.00,4500********9999\n": "",
		"2026-10-05,A,1.00,12\n": "",
		"2026-10-05,A,1.00,\n":   "",
	} {
		if got, _ := csvfile.CardLast4(text, p); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	p.CardColumn = nil
	if _, ok := csvfile.CardLast4("2026-10-05,A,1.00,4500\n", p); ok {
		t.Error("no card column, no answer")
	}
}
