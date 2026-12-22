package amexca_test

import (
	"strings"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/amexca"
)

// All fixtures are invented.
func doc(body string) statement.Document {
	return statement.Document{Name: "s.pdf", MediaType: "application/pdf", Pages: []string{body}}
}

func header(open, closing, prev, next string) string {
	return `American Express Canada
Account Ending 1-23456
Opening Date ` + open + `   Closing Date ` + closing + `
Previous Balance                         ` + prev + `
Less Payments                            0.00
Plus Purchases                           0.00
Equals New Balance                       ` + next + `
Your Transactions
Transaction Posting
Date Date Details Amount ($)
`
}

const oneHolder = `New Payments
Oct 5   Oct 5   PAYMENT RECEIVED - THANK YOU
                Reference 12345
                                                  -500.00
Total of Payment Activity                         -500.00

New Transactions for CARDMEMBER ONE
Oct 20  Oct 26  EXPEDIA TRAVEL CA                  273.12
Oct 21  Oct 22  GROCERY MART 123
                BURLINGTON ON                       45.88
Oct 25  Oct 27  REFUND STORE                       -20.00
Total of New Transactions for CARDMEMBER ONE      299.00
`

func balance(t *testing.T, s statement.Statement) {
	t.Helper()
	sum := *s.Opening
	for _, l := range s.Lines {
		sum += l.AmountCents
	}
	if sum != *s.Closing {
		t.Fatalf("opening + lines = %d, closing %d", sum, *s.Closing)
	}
}

func TestDetect(t *testing.T) {
	p := amexca.New()
	if p.Detect(doc(header("Oct 1, 2024", "Oct 31, 2024", "1.00", "1.00"))) < statement.MinConfidence {
		t.Fatal("should detect")
	}
	if p.Detect(doc("Some Bank\nPrevious Balance 1.00\nLess Payments 2.00")) != 0 {
		t.Fatal("must need Amex name")
	}
	if p.Detect(doc("American Express\nrandom")) != 0 {
		t.Fatal("must need two labels")
	}
}

func TestOneCardholder(t *testing.T) {
	// opening owed 100.00, payments 500, purchases 299.00 -> closing = 100 - 500 + 318.99... compute below
	// printed: prev 1,000.00, new 799.00 -> 1000 - 500 + 273.12 + 45.88 - 20.00 = 799.00
	s, err := amexca.New().Parse(doc(header("Oct 1, 2024", "Oct 31, 2024", "$1,000.00", "$799.00") + oneHolder))
	if err != nil {
		t.Fatal(err)
	}
	if s.Last4 != "3456" || s.Currency != "CAD" || s.AccountKind != "credit" {
		t.Fatalf("meta %+v", s)
	}
	if *s.Opening != -100000 || *s.Closing != -79900 {
		t.Fatalf("balances %d %d", *s.Opening, *s.Closing)
	}
	if len(s.Lines) != 4 {
		t.Fatalf("lines %d", len(s.Lines))
	}
	pay := s.Lines[0]
	if pay.AmountCents != 50000 || pay.KindHint != "card_payment" || pay.Cardholder != "" || pay.Description != "PAYMENT RECEIVED - THANK YOU" {
		t.Fatalf("payment %+v", pay)
	}
	exp := s.Lines[1]
	if exp.AmountCents != -27312 || exp.Cardholder != "CARDMEMBER ONE" ||
		exp.TxnOn != statement.Day(2024, 10, 20) || exp.PostedOn != statement.Day(2024, 10, 26) {
		t.Fatalf("expedia %+v", exp)
	}
	if g := s.Lines[2]; g.Description != "GROCERY MART 123 BURLINGTON ON" || g.AmountCents != -4588 {
		t.Fatalf("wrapped %+v", g)
	}
	if r := s.Lines[3]; r.KindHint != "refund" || r.AmountCents != 2000 {
		t.Fatalf("refund %+v", r)
	}
	balance(t, s)
	if s.PeriodStart != statement.Day(2024, 10, 1) || s.PeriodEnd != statement.Day(2024, 10, 31) {
		t.Fatalf("period %v %v", s.PeriodStart, s.PeriodEnd)
	}
}

func TestTwoCardholdersAndFees(t *testing.T) {
	body := header("Nov 1, 2024", "Nov 30, 2024", "0.00", "130.00") + `New Transactions for CARDMEMBER ONE
Nov 3  Nov 4  CAFE ONE                      10.00
Total of New Transactions for CARDMEMBER ONE  10.00
New Transactions for CARDMEMBER TWO
Nov 5  Nov 6  BOOKSHOP                      20.00
Total of New Transactions for CARDMEMBER TWO  20.00
Other Account Transactions
Nov 30 Nov 30 INTEREST CHARGE               5.00
Nov 30 Nov 30 ANNUAL FEE                    95.00
Total of Other Account Transactions         100.00
`
	s, err := amexca.New().Parse(doc(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lines) != 4 || s.Lines[0].Cardholder != "CARDMEMBER ONE" || s.Lines[1].Cardholder != "CARDMEMBER TWO" || s.Lines[2].Cardholder != "" {
		t.Fatalf("%+v", s.Lines)
	}
	if s.Lines[2].KindHint != "interest" || s.Lines[3].KindHint != "fee" {
		t.Fatalf("hints %+v", s.Lines)
	}
	balance(t, s)
}

func TestDecemberToJanuary(t *testing.T) {
	body := header("Dec 15, 2024", "Jan 14, 2025", "0.00", "30.00") + `New Transactions for CARDMEMBER ONE
Dec 28  Dec 30  GIFT SHOP                   10.00
Jan 2   Jan 3   COFFEE                      20.00
Total of New Transactions for CARDMEMBER ONE  30.00
`
	s, err := amexca.New().Parse(doc(body))
	if err != nil {
		t.Fatal(err)
	}
	if s.Lines[0].TxnOn != statement.Day(2024, 12, 28) || s.Lines[0].PostedOn != statement.Day(2024, 12, 30) ||
		s.Lines[1].PostedOn != statement.Day(2025, 1, 3) {
		t.Fatalf("%+v", s.Lines)
	}
	balance(t, s)
}

func TestZeroTransactionMonth(t *testing.T) {
	s, err := amexca.New().Parse(doc(header("Sep 1, 2024", "Sep 30, 2024", "50.00", "50.00")))
	if err != nil || len(s.Lines) != 0 {
		t.Fatalf("%v %+v", err, s)
	}
	balance(t, s)
}

func TestPlanItSectionSkipped(t *testing.T) {
	body := header("Oct 1, 2024", "Oct 31, 2024", "0.00", "10.00") + `New Transactions for CARDMEMBER ONE
Oct 3  Oct 4  SHOP                          10.00
Total of New Transactions for CARDMEMBER ONE  10.00
Plan It Installment
Oct 3  Oct 4  BIG TV INSTALMENT             100.00
Total of Plan It                             100.00
`
	s, err := amexca.New().Parse(doc(body))
	if err != nil || len(s.Lines) != 1 {
		t.Fatalf("%v %+v", err, s.Lines)
	}
}

func TestTotalMismatchIsAnError(t *testing.T) {
	body := header("Oct 1, 2024", "Oct 31, 2024", "0.00", "10.00") + `New Transactions for CARDMEMBER ONE
Oct 3  Oct 4  SHOP                          11.00
Total of New Transactions for CARDMEMBER ONE  10.00
`
	_, err := amexca.New().Parse(doc(body))
	if err == nil || !strings.Contains(err.Error(), "CARDMEMBER ONE") || strings.Contains(err.Error(), "11.00") {
		t.Fatalf("err = %v", err)
	}
}

func TestAlteredAmountBreaksBalance(t *testing.T) {
	// No printed section total, so only the balance gate can catch it.
	mk := func(amt string) statement.Statement {
		body := header("Oct 1, 2024", "Oct 31, 2024", "0.00", "10.00") + "Other Account Transactions\nOct 3  Oct 4  SHOP                          " + amt + "\n"
		s, err := amexca.New().Parse(doc(body))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	balance(t, mk("10.00"))
	s := mk("10.01")
	if sum := *s.Opening + s.Lines[0].AmountCents; sum == *s.Closing {
		t.Fatal("altered amount must not balance")
	}
}

func TestEdgeCases(t *testing.T) {
	body := header("Oct 1, 2024", "Oct 31, 2024", "0.00", "86.00") + `New Payments
Total of Payment Activity                      0.00
New Transactions for CARDMEMBER ONE
Oct 3  Oct 4  LATE FEE STORE                  10.00
Oct 5  Oct 6  INVOICE 1234.56
                                              20.00
Oct 7  Oct 8  PLAN IT FURNITURE
                                              30.00
New Transactions for CARDMEMBER ONE (continued)
Oct 9  Oct 9  ORDER-12.50                      26.00
Total of New Transactions for CARDMEMBER ONE  86.00
`
	s, err := amexca.New().Parse(doc(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lines) != 4 {
		t.Fatalf("lines %+v", s.Lines)
	}
	if s.Lines[0].KindHint != "" {
		t.Fatalf("fee hint outside other section: %+v", s.Lines[0])
	}
	if s.Lines[1].Description != "INVOICE 1234.56" || s.Lines[1].AmountCents != -2000 {
		t.Fatalf("digits description %+v", s.Lines[1])
	}
	if s.Lines[2].AmountCents != -3000 || s.Lines[3].Cardholder != "CARDMEMBER ONE" {
		t.Fatalf("%+v", s.Lines)
	}
	balance(t, s)
}

func TestReferenceNumberIsNotAmount(t *testing.T) {
	body := header("Oct 1, 2024", "Oct 31, 2024", "100.00", "50.00") + `New Payments
Oct 5   Oct 5   PAYMENT RECEIVED
                Reference 1234567.89
                                                  -50.00
Total of Payment Activity                         -50.00
`
	s, err := amexca.New().Parse(doc(body))
	if err != nil || len(s.Lines) != 1 || s.Lines[0].AmountCents != 5000 {
		t.Fatalf("%v %+v", err, s.Lines)
	}
	balance(t, s)
}

func TestPeriodFromDatePairLine(t *testing.T) {
	body := "American Express\nStatement printed Jan 2, 2020\n" + header("Oct 1, 2024", "Oct 31, 2024", "0.00", "0.00")
	s, err := amexca.New().Parse(doc(body))
	if err != nil || s.PeriodStart != statement.Day(2024, 10, 1) {
		t.Fatalf("%v %v", err, s.PeriodStart)
	}
}

func TestMissingSummary(t *testing.T) {
	if _, err := amexca.New().Parse(doc("American Express\nYour Transactions")); err == nil {
		t.Fatal("want error")
	}
}

func TestTrailingMinusAndCR(t *testing.T) {
	body := header("Oct 1, 2024", "Oct 31, 2024", "0.00", "-10.00") + `Other Account Transactions
Oct 3  Oct 4  RETURN A                      5.00-
Oct 3  Oct 4  RETURN B                      5.00CR
`
	s, err := amexca.New().Parse(doc(body))
	if err != nil || len(s.Lines) != 2 || s.Lines[0].AmountCents != 500 || s.Lines[1].AmountCents != 500 {
		t.Fatalf("%v %+v", err, s.Lines)
	}
	balance(t, s)
}
