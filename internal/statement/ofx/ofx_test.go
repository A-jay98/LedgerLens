package ofx_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/ofx"
)

// Synthetic statements: invented bank, account numbers and merchants.
const sgmlBank = `OFXHEADER:100
DATA:OFXSGML
VERSION:102
SECURITY:NONE
ENCODING:USASCII
CHARSET:1252
COMPRESSION:NONE
OLDFILEUID:NONE
NEWFILEUID:NONE

<OFX>
<SIGNONMSGSRSV1><SONRS><STATUS><CODE>0<SEVERITY>INFO</STATUS>
<DTSERVER>20250201120000[-5:EST]<LANGUAGE>ENG
<FI><ORG>Example Bank<FID>1234</FI></SONRS></SIGNONMSGSRSV1>
<BANKMSGSRSV1><STMTTRNRS><TRNUID>1<STATUS><CODE>0<SEVERITY>INFO</STATUS>
<STMTRS><CURDEF>CAD
<BANKACCTFROM><BANKID>00012<ACCTID>0000123456789<ACCTTYPE>CHECKING</BANKACCTFROM>
<BANKTRANLIST><DTSTART>20250101000000<DTEND>20250131000000
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20250115120000<TRNAMT>-45.67<FITID>0002<NAME>EXAMPLE GROCER<MEMO>POS PURCHASE</STMTTRN>
<STMTTRN><TRNTYPE>CREDIT<DTPOSTED>20250102<TRNAMT>1000.00<FITID>0001<NAME>PAYROLL EXAMPLE CO</STMTTRN>
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20250115<DTUSER>20250114<TRNAMT>-5<FITID>0010<MEMO>Only a memo &amp; more</STMTTRN>
<STMTTRN><TRNTYPE>DEBIT<DTPOSTED>20250115<TRNAMT>-0.10<FITID>0003<NAME>SMALL</STMTTRN>
</BANKTRANLIST>
<LEDGERBAL><BALAMT>949.23<DTASOF>20250131000000</LEDGERBAL>
</STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>
`

const xmlCard = `<?xml version="1.0" encoding="UTF-8"?>
<?OFX OFXHEADER="200" VERSION="211" SECURITY="NONE" OLDFILEUID="NONE" NEWFILEUID="NONE"?>
<OFX>
  <SIGNONMSGSRSV1><SONRS><STATUS><CODE>0</CODE><SEVERITY>INFO</SEVERITY></STATUS><DTSERVER>20250201</DTSERVER><LANGUAGE>ENG</LANGUAGE></SONRS></SIGNONMSGSRSV1>
  <CREDITCARDMSGSRSV1>
    <CCSTMTTRNRS>
      <TRNUID>0</TRNUID>
      <CCSTMTRS>
        <CURDEF>CAD</CURDEF>
        <CCACCTFROM><ACCTID>4500 0000 0000 4321</ACCTID></CCACCTFROM>
        <BANKTRANLIST>
          <DTSTART>20250101</DTSTART><DTEND>20250131</DTEND>
          <STMTTRN><TRNTYPE>DEBIT</TRNTYPE><DTPOSTED>20250110</DTPOSTED><TRNAMT>-80.00</TRNAMT><FITID>B</FITID><NAME>EXAMPLE CAFE</NAME></STMTTRN>
          <STMTTRN><TRNTYPE>PAYMENT</TRNTYPE><DTPOSTED>20250105</DTPOSTED><TRNAMT>-20.00</TRNAMT><FITID>A</FITID><NAME>PAYMENT</NAME></STMTTRN>
          <STMTTRN><TRNTYPE>CREDIT</TRNTYPE><DTPOSTED>20250112</DTPOSTED><TRNAMT>15.25</TRNAMT><FITID>C</FITID><NAME>EXAMPLE REFUND</NAME></STMTTRN>
        </BANKTRANLIST>
        <LEDGERBAL><BALAMT>-84.75</BALAMT><DTASOF>20250131</DTASOF></LEDGERBAL>
      </CCSTMTRS>
    </CCSTMTTRNRS>
  </CREDITCARDMSGSRSV1>
</OFX>`

func parse(t *testing.T, in string) (statement.Statement, error) {
	t.Helper()
	d, err := (&statement.FileExtractor{}).Extract(t.Context(), "x.ofx", []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := (ofx.Parser{}).Detect(d); got != 1 {
		t.Fatalf("Detect = %v", got)
	}
	return (ofx.Parser{}).Parse(d)
}

func TestSGMLBank(t *testing.T) {
	st, err := parse(t, sgmlBank)
	if err != nil {
		t.Fatal(err)
	}
	if st.Institution != "Example Bank" || st.AccountKind != "chequing" || st.Last4 != "6789" || st.Currency != "CAD" {
		t.Fatalf("header: %+v", st)
	}
	if st.PeriodStart != statement.Day(2025, 1, 1) || st.PeriodEnd != statement.Day(2025, 1, 31) {
		t.Fatalf("period %v - %v", st.PeriodStart, st.PeriodEnd)
	}
	if st.Opening != nil || st.Closing == nil || *st.Closing != 94923 {
		t.Fatalf("balances: %v %v", st.Opening, st.Closing)
	}
	type row struct {
		day  int
		amt  int64
		desc string
	}
	var got []row
	for _, l := range st.Lines {
		got = append(got, row{l.PostedOn.Day(), l.AmountCents, l.Description})
	}
	want := []row{
		{2, 100000, "PAYROLL EXAMPLE CO"},
		{15, -4567, "EXAMPLE GROCER"}, // same day: ordered by FITID 0002, 0003, 0010
		{15, -10, "SMALL"},
		{15, -500, "Only a memo & more"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %v, want %v", i, got[i], want[i])
		}
	}
	if st.Lines[0].KindHint != "CREDIT" {
		t.Errorf("KindHint = %q", st.Lines[0].KindHint)
	}
	if !st.Lines[3].TxnOn.Equal(statement.Day(2025, 1, 14)) {
		t.Errorf("TxnOn = %v", st.Lines[3].TxnOn)
	}
}

func TestXMLCard(t *testing.T) {
	st, err := parse(t, xmlCard)
	if err != nil {
		t.Fatal(err)
	}
	if st.AccountKind != "credit" || st.Last4 != "4321" || st.Closing == nil || *st.Closing != -8475 {
		t.Fatalf("%+v", st)
	}
	// Balance check as T05 will do it: opening = closing - sum(lines).
	var sum int64
	for _, l := range st.Lines {
		sum += l.AmountCents
	}
	if sum != -8475+0 || len(st.Lines) != 3 || st.Lines[0].Description != "PAYMENT" || st.Lines[2].Description != "EXAMPLE REFUND" {
		t.Fatalf("lines %+v sum %d", st.Lines, sum)
	}
}

func TestCP1252SGML(t *testing.T) {
	in := strings.Replace(sgmlBank, "EXAMPLE GROCER", "CAF\xc9 SAMPLE", 1)
	st, err := parse(t, in)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, l := range st.Lines {
		found = found || l.Description == "CAFÉ SAMPLE"
	}
	if !found {
		t.Fatalf("lines %+v", st.Lines)
	}
}

func TestRejects(t *testing.T) {
	cases := map[string]string{
		"debit with positive amount": strings.Replace(sgmlBank, "-45.67", "45.67", 1),
		"credit with negative":       strings.Replace(sgmlBank, "1000.00", "-1000.00", 1),
		"thousands separator":        strings.Replace(sgmlBank, "<TRNAMT>-45.67", "<TRNAMT>-1,045.67", 1),
		"three decimals":             strings.Replace(sgmlBank, "-45.67", "-45.678", 1),
		"bad date":                   strings.Replace(sgmlBank, "20250115120000", "2025-01-15", 1),
		"no currency":                strings.Replace(sgmlBank, "<CURDEF>CAD", "", 1),
		"unknown account type":       strings.Replace(sgmlBank, "CHECKING", "WEIRD", 1),
		"no statement":               "OFXHEADER:100\n\n<OFX><SIGNONMSGSRSV1></SIGNONMSGSRSV1></OFX>",
		"two statements": strings.Replace(xmlCard, "</CCSTMTTRNRS>",
			`</CCSTMTTRNRS><CCSTMTTRNRS><CCSTMTRS><CURDEF>CAD</CURDEF><CCACCTFROM><ACCTID>1</ACCTID></CCACCTFROM></CCSTMTRS></CCSTMTTRNRS>`, 1),
	}
	for name, in := range cases {
		_, err := parse(t, in)
		if !errors.Is(err, ofx.ErrParse) {
			t.Errorf("%s: err = %v, want ErrParse", name, err)
		}
		if err != nil && strings.Contains(err.Error(), "EXAMPLE") {
			t.Errorf("%s: error leaks content: %v", name, err)
		}
	}
}

func TestCardPaymentPositive(t *testing.T) {
	in := strings.Replace(xmlCard, "<TRNTYPE>PAYMENT</TRNTYPE><DTPOSTED>20250105</DTPOSTED><TRNAMT>-20.00", "<TRNTYPE>PAYMENT</TRNTYPE><DTPOSTED>20250105</DTPOSTED><TRNAMT>20.00", 1)
	if _, err := parse(t, in); err != nil {
		t.Fatalf("positive PAYMENT must parse: %v", err)
	}
}

func TestAmountForms(t *testing.T) {
	good := map[string]int64{"-12.50": -1250, "-12,5": -1250, "-5": -500, "-12.500": -1250, "-0.05": -5, "-.5": -50}
	for in, want := range good {
		st, err := parse(t, strings.Replace(sgmlBank, "<TRNAMT>-5<", "<TRNAMT>"+in+"<", 1))
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		found := false
		for _, l := range st.Lines {
			found = found || l.AmountCents == want && l.Description == "Only a memo & more"
		}
		if !found {
			t.Errorf("%q: want %d in %+v", in, want, st.Lines)
		}
	}
	for _, in := range []string{"-1,250", "-1,000", "-1,250.00", "-.", ".", "-", "(1,5", "-1e3"} {
		if _, err := parse(t, strings.Replace(sgmlBank, "<TRNAMT>-5<", "<TRNAMT>"+in+"<", 1)); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
}

func TestNonASCIIHeaderBeforeOFX(t *testing.T) {
	in := "OFXHEADER:100\nDATA:" + strings.Repeat("ɐ", 400) + "\n" + sgmlBank[strings.Index(sgmlBank, "<OFX>"):]
	if _, err := parse(t, in); err != nil {
		t.Fatal(err)
	}
}

func TestNoExternalEntities(t *testing.T) {
	in := `<?xml version="1.0"?><!DOCTYPE OFX [<!ENTITY x SYSTEM "file:///etc/passwd">]>` + "\n" +
		strings.Replace(xmlCard, "EXAMPLE CAFE", "&x;", 1)
	st, err := parse(t, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range st.Lines {
		if strings.Contains(l.Description, "root:") {
			t.Fatal("entity resolved")
		}
	}
}

func TestDetect(t *testing.T) {
	p := ofx.Parser{}
	if p.Detect(statement.Document{MediaType: statement.MediaCSV}) != 0 || p.Detect(statement.Document{}) != 0 {
		t.Fatal("must not claim other files")
	}
	if p.Detect(statement.Document{Data: []byte(sgmlBank)}) != 1 {
		t.Fatal("must sniff Data when MediaType is empty")
	}
}

func TestLimits(t *testing.T) {
	deep := "<OFX>" + strings.Repeat("<A>", 100) + strings.Repeat("</A>", 100) + "</OFX>"
	if _, err := (ofx.Parser{}).Parse(statement.Document{Data: []byte(deep)}); !errors.Is(err, ofx.ErrParse) {
		t.Fatalf("deep nesting: %v", err)
	}
	many := "<OFX>" + strings.Repeat("<A>1", 250_000) + "</OFX>"
	if _, err := (ofx.Parser{}).Parse(statement.Document{Data: []byte(many)}); !errors.Is(err, ofx.ErrParse) {
		t.Fatalf("too many elements: %v", err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(sgmlBank))
	f.Add([]byte(xmlCard))
	f.Add([]byte("<OFX><STMTRS><CURDEF>"))
	f.Add([]byte("<OFX></A></B><!-- <"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = (ofx.Parser{}).Parse(statement.Document{Data: data})
	})
}
