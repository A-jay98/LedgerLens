package imports

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/statement"
)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestPeriodOverlapDays(t *testing.T) {
	for name, tc := range map[string]struct {
		a0, a1, b0, b1 string
		want           int
	}{
		"disjoint":           {"2026-10-01", "2026-10-31", "2026-11-01", "2026-11-30", 0},
		"shared boundary":    {"2026-10-01", "2026-10-31", "2026-10-31", "2026-11-30", 1},
		"two days":           {"2026-10-01", "2026-10-31", "2026-10-30", "2026-11-30", 2},
		"contained":          {"2026-10-01", "2026-10-31", "2026-10-10", "2026-10-12", 3},
		"same":               {"2026-10-01", "2026-10-31", "2026-10-01", "2026-10-31", 31},
		"across a year":      {"2026-12-20", "2027-01-10", "2027-01-01", "2027-01-31", 10},
		"single-day periods": {"2026-10-05", "2026-10-05", "2026-10-05", "2026-10-05", 1},
	} {
		if got := periodOverlapDays(d(tc.a0), d(tc.a1), d(tc.b0), d(tc.b1)); got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

func TestSuspects(t *testing.T) {
	amounts := map[int]int64{1: -1500, 2: -2500, 3: -4000, 4: 0}
	order := []int{1, 2, 3, 4}
	for name, tc := range map[string]struct {
		diff int64
		want []int
	}{
		"balanced":        {0, nil},
		"wrong sign":      {-8000, []int{3}}, // flipping -4000 moves the sum by 8000, so diff/2 = -4000
		"extra line":      {-1500, []int{1}},
		"nothing special": {-123, nil},
		"odd diff":        {-3001, nil},
	} {
		got := suspects(amounts, order, tc.diff)
		if len(got) != len(tc.want) || (len(got) == 1 && got[0] != tc.want[0]) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestFingerprint(t *testing.T) {
	acct := uuid.New()
	day := d("2026-10-05")
	base := fingerprint(acct, day, -250, "COFFEE", 1)
	if base != fingerprint(acct, day, -250, "COFFEE", 1) {
		t.Fatal("fingerprint is not deterministic")
	}
	for name, other := range map[string]string{
		"account": fingerprint(uuid.New(), day, -250, "COFFEE", 1),
		"date":    fingerprint(acct, d("2026-10-06"), -250, "COFFEE", 1),
		"amount":  fingerprint(acct, day, -251, "COFFEE", 1),
		"key":     fingerprint(acct, day, -250, "TEA", 1),
		"nth":     fingerprint(acct, day, -250, "COFFEE", 2),
		// fields cannot bleed into each other
		"shifted": fingerprint(acct, day, -250, "COFFEE1", 1),
	} {
		if other == base {
			t.Errorf("changing the %s did not change the fingerprint", name)
		}
	}
}

func TestMatchAccount(t *testing.T) {
	a1, a2, a3 := uuid.New(), uuid.New(), uuid.New()
	accounts := []dbq.ListAccountsForMatchRow{
		{ID: a1, Kind: "credit", Institution: "Testbank", Last4: "1111", ParserID: "p"},
		{ID: a2, Kind: "credit", Institution: "Testbank", Last4: "2222", ParserID: "p"},
		{ID: a3, Kind: "chequing", Institution: "", Last4: "", ParserID: "ofx"},
	}
	for name, tc := range map[string]struct {
		st   statement.Statement
		want uuid.UUID
	}{
		"institution and last4":       {statement.Statement{Institution: "testbank", Last4: "2222", AccountKind: "credit"}, a2},
		"wrong kind":                  {statement.Statement{Institution: "Testbank", Last4: "2222", AccountKind: "chequing"}, uuid.Nil},
		"unknown last4 with parser":   {statement.Statement{Institution: "Testbank", Last4: "9999", AccountKind: "credit"}, uuid.Nil},
		"no last4: two on parser":     {statement.Statement{AccountKind: "credit"}, uuid.Nil},
		"no last4: one on parser":     {statement.Statement{AccountKind: "chequing"}, uuid.Nil}, // parser id differs ("p")
		"shorter institution name":    {statement.Statement{Institution: "Testbank Canada", Last4: "2222", AccountKind: "credit"}, a2},
		"only a prefix of a word":     {statement.Statement{Institution: "Testbankers", Last4: "2222", AccountKind: "credit"}, uuid.Nil},
		"other institution":           {statement.Statement{Institution: "Elsewhere", Last4: "1111", AccountKind: "credit"}, uuid.Nil},
		"account without institution": {statement.Statement{Institution: "Anything", Last4: "", AccountKind: "chequing"}, uuid.Nil},
	} {
		if got, _ := matchAccount(accounts, tc.st, "p"); got != tc.want {
			t.Errorf("%s: matched %v, want %v", name, got, tc.want)
		}
	}
	if got, _ := matchAccount(accounts, statement.Statement{AccountKind: "chequing"}, "ofx"); got != a3 {
		t.Errorf("only account of its kind on that parser: %v", got)
	}
	if got, _ := matchAccount(accounts[:1], statement.Statement{AccountKind: "credit", Last4: "2222"}, "p"); got != uuid.Nil {
		t.Errorf("a different known last 4 must not fall back to the parser: %v", got)
	}
}

func TestCleanFilenameAndSniff(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\x\Statement Oct.pdf`: "Statement Oct.pdf",
		"../../etc/passwd":             "passwd",
		"a\x00b\n.pdf":                 "ab.pdf",
		"":                             "",
		"/":                            "",
	} {
		if got := cleanFilename(in); got != want {
			t.Errorf("cleanFilename(%q) = %q, want %q", in, got, want)
		}
	}
	for _, tc := range []struct {
		head, name, want string
	}{
		{"%PDF-1.7 ...", "x", "application/pdf"},
		{"OFXHEADER:100\nDATA:OFXSGML", "x.qfx", "application/x-ofx"},
		{"<?xml version=\"1.0\"?><OFX>", "x", "application/x-ofx"},
		{"a,b,c", "Export.CSV", "text/csv"},
		{"\x00\x01", "x", "application/octet-stream"},
	} {
		if got := sniffMediaType([]byte(tc.head), tc.name); got != tc.want {
			t.Errorf("sniff(%q, %q) = %q, want %q", tc.head, tc.name, got, tc.want)
		}
	}
}

func TestSameBank(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"American Express", "American Express Canada", true},
		{"American Express Canada", "american  express", true}, // either side may be the shorter
		{"", "Anything", true},
		{"Testbank", "Testbankers", false}, // whole words only
		{"Bank", "Other Bank", false},      // a prefix, not a suffix
	} {
		if got := sameBank(tc.a, tc.b); got != tc.want {
			t.Errorf("sameBank(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
