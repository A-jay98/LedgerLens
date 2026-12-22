package statement_test

import (
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

var letterRun = regexp.MustCompile(`\p{L}+`)

// checkRedacted asserts the privacy invariant on out: nothing but 9s for
// digits, and every run of letters is a vocabulary word or all x/X.
func checkRedacted(t *testing.T, in, out string) {
	t.Helper()
	for _, r := range out {
		if unicode.IsDigit(r) && r != '9' {
			t.Fatalf("digit %q survived\nin:  %q\nout: %q", r, in, out)
		}
		if r > 0x7F && !strings.ContainsRune("–—‘’“”•·€£¥", r) {
			t.Fatalf("unexpected non-ASCII %q\nin:  %q\nout: %q", r, in, out)
		}
		if r < 0x20 && r != '\n' && r != '\t' && r != '\f' {
			t.Fatalf("control char %q survived", r)
		}
	}
	for _, w := range letterRun.FindAllString(out, -1) {
		if strings.Trim(w, "xX") == "" {
			continue
		}
		if !statement.InVocabulary(w) {
			t.Fatalf("word %q survived\nin:  %q\nout: %q", w, in, out)
		}
	}
}

func TestRedactKeepsLayoutAndMasksContent(t *testing.T) {
	in := "CARDMEMBER ONE  4500 1234 5678 9012\nJan 05   Payment received - THANK YOU     -1,250.00\n" +
		"jane.doe@example.com  Jane Doe  Account 123-456-7"
	got := statement.Redact(statement.Document{Pages: []string{in, "Balance 42.00"}})
	want := "XXXXXXXXXX XXX  9999 9999 9999 9999\nJan 99   Payment xxxxxxxx - XXXXX XXX     -9,999.99\n" +
		"xxxx.xxx@xxxxxxx.xxx  Xxxx Xxx  Account 999-999-9" + "\n\f\n" + "Balance 99.99"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRedactNonPDFAndEncodings(t *testing.T) {
	d := statement.Document{Data: []byte("\xef\xbb\xbfDate,Name,Amount\r\n2025-01-05,Zoë \x93Smith\x94,-9.99\r\n")}
	got := statement.Redact(d)
	if want := "Date,Xxxx,Amount\n9999-99-99,XxX? “Xxxxx”,-9.99\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := statement.Redact(statement.Document{MediaType: statement.MediaPDF, Data: []byte("%PDF-1.4 raw 12345")}); got != "" {
		t.Fatalf("PDF without pages: %q", got)
	}
	checkRedacted(t, string(d.Data), got)
}

func TestRedactOddCasingAndUnicodeDigits(t *testing.T) {
	// A vocabulary word with odd casing could carry bits, so it is masked.
	if got := statement.Redact(statement.Document{Data: []byte("bAlAnCe BALANCE Balance balance")}); got != "xXxXxXx BALANCE Balance balance" {
		t.Fatalf("got %q", got)
	}
	// Non-ASCII digits, zero-width characters and combining marks.
	in := "٣٤٥ １２３ a\u200bb e\u0301 \u202e\U0001F600"
	checkRedacted(t, in, statement.Redact(statement.Document{Data: []byte(in)}))
}

func TestRedactProperty(t *testing.T) {
	alphabet := []rune("0123456789abcXYZ éÉß٣１ \t\n\r\f.,-+/@$()'\"\u200b\u0301\u202e日本語😀\x00\x01")
	words := []string{"balance", "BALANCE", "Payment", "jan", "May", "Total", "account", "x", "Xx", "bAlAnCe"}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 5000; i++ {
		var sb strings.Builder
		for n := rng.Intn(60); n > 0; n-- {
			if rng.Intn(5) == 0 {
				sb.WriteString(words[rng.Intn(len(words))])
			} else {
				sb.WriteRune(alphabet[rng.Intn(len(alphabet))])
			}
		}
		in := sb.String()
		checkRedacted(t, in, statement.Redact(statement.Document{Data: []byte(in)}))
		checkRedacted(t, in, statement.Redact(statement.Document{Pages: []string{in}}))
	}
}

func FuzzRedact(f *testing.F) {
	f.Add("Balance 12.50 JANE DOE 4500 1234")
	f.Add("\xff\xfe\x00 \u200b")
	f.Fuzz(func(t *testing.T, in string) {
		checkRedacted(t, in, statement.Redact(statement.Document{Pages: []string{in}}))
		checkRedacted(t, in, statement.Redact(statement.Document{Data: []byte(in)}))
	})
}

func TestRedactNeverKeepsRunOfRealDigits(t *testing.T) {
	out := statement.Redact(statement.Document{Pages: []string{"id 0123456789 and 90"}})
	if regexp.MustCompile(`[0-8]`).MatchString(out) {
		t.Fatalf("digit leaked: %q", out)
	}
}
