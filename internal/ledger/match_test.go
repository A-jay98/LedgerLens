package ledger

import (
	"errors"
	"testing"

	"github.com/google/uuid"
)

func i64(v int64) *int64 { return &v }

func id(n byte) uuid.UUID { return uuid.UUID{15: n} }

func TestMatchTable(t *testing.T) {
	acct := id(200)
	for name, tc := range map[string]struct {
		rule Rule
		sub  Subject
		want bool
	}{
		"merchant exact key":     {Rule{MatchType: MatchMerchant, Pattern: "STARBUCKS"}, Subject{Descriptor: "STARBUCKS #123 TORONTO ON", MerchantKey: "STARBUCKS"}, true},
		"merchant ignores case":  {Rule{MatchType: MatchMerchant, Pattern: "starbucks"}, Subject{MerchantKey: "STARBUCKS"}, true},
		"merchant is not prefix": {Rule{MatchType: MatchMerchant, Pattern: "STAR"}, Subject{MerchantKey: "STARBUCKS"}, false},
		"prefix":                 {Rule{MatchType: MatchPrefix, Pattern: "pay"}, Subject{Descriptor: "PAYMENT RECEIVED"}, true},
		"prefix not inside":      {Rule{MatchType: MatchPrefix, Pattern: "RECEIVED"}, Subject{Descriptor: "PAYMENT RECEIVED"}, false},
		"contains":               {Rule{MatchType: MatchContains, Pattern: "received"}, Subject{Descriptor: "PAYMENT  RECEIVED - THANKS"}, true},
		"contains squeezes ws":   {Rule{MatchType: MatchContains, Pattern: "PAYMENT RECEIVED"}, Subject{Descriptor: "PAYMENT    RECEIVED"}, true},
		"regex":                  {Rule{MatchType: MatchRegex, Pattern: `^uber\s+(trip|eats)`}, Subject{Descriptor: "UBER   EATS HELP.UBER.COM"}, true},
		"regex no match":         {Rule{MatchType: MatchRegex, Pattern: `^uber\s+trip`}, Subject{Descriptor: "UBER EATS"}, false},
		"direction in":           {Rule{MatchType: MatchContains, Pattern: "X", Direction: DirIn}, Subject{Descriptor: "X", AmountCents: 100}, true},
		"direction in vs out":    {Rule{MatchType: MatchContains, Pattern: "X", Direction: DirIn}, Subject{Descriptor: "X", AmountCents: -100}, false},
		"direction out":          {Rule{MatchType: MatchContains, Pattern: "X", Direction: DirOut}, Subject{Descriptor: "X", AmountCents: -100}, true},
		"direction needs sign":   {Rule{MatchType: MatchContains, Pattern: "X", Direction: DirOut}, Subject{Descriptor: "X", AmountCents: 0}, false},
		"min abs inclusive":      {Rule{MatchType: MatchContains, Pattern: "X", MinAbsCents: i64(500)}, Subject{Descriptor: "X", AmountCents: -500}, true},
		"min abs below":          {Rule{MatchType: MatchContains, Pattern: "X", MinAbsCents: i64(500)}, Subject{Descriptor: "X", AmountCents: -499}, false},
		"max abs inclusive":      {Rule{MatchType: MatchContains, Pattern: "X", MaxAbsCents: i64(500)}, Subject{Descriptor: "X", AmountCents: 500}, true},
		"max abs above":          {Rule{MatchType: MatchContains, Pattern: "X", MaxAbsCents: i64(500)}, Subject{Descriptor: "X", AmountCents: 501}, false},
		"account match":          {Rule{MatchType: MatchContains, Pattern: "X", AccountID: &acct}, Subject{Descriptor: "X", AccountID: acct}, true},
		"account other":          {Rule{MatchType: MatchContains, Pattern: "X", AccountID: &acct}, Subject{Descriptor: "X", AccountID: id(7)}, false},
		"account kind":           {Rule{MatchType: MatchContains, Pattern: "X", AccountKind: KindCredit}, Subject{Descriptor: "X", AccountKind: KindCredit}, true},
		"account kind other":     {Rule{MatchType: MatchContains, Pattern: "X", AccountKind: KindCredit}, Subject{Descriptor: "X", AccountKind: KindChequing}, false},
	} {
		set, err := Compile([]Rule{tc.rule})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, got := set.First(tc.sub); got != tc.want {
			t.Errorf("%s: matched = %v, want %v", name, got, tc.want)
		}
	}
}

func TestCompileRejectsBadPatterns(t *testing.T) {
	for name, r := range map[string]Rule{
		"regex syntax":     {MatchType: MatchRegex, Pattern: `(unclosed`},
		"regex backrefs":   {MatchType: MatchRegex, Pattern: `(a)\1`}, // RE2 has none
		"empty":            {MatchType: MatchContains, Pattern: "   "},
		"unknown type":     {MatchType: "glob", Pattern: "x"},
		"empty merchant":   {MatchType: MatchMerchant, Pattern: ""},
		"bad lookahead re": {MatchType: MatchRegex, Pattern: `a(?=b)`},
	} {
		if _, err := Compile([]Rule{r}); !errors.Is(err, ErrBadPattern) {
			t.Errorf("%s: err = %v, want ErrBadPattern", name, err)
		}
	}
}

func TestRuleOrder(t *testing.T) {
	mk := func(n byte, src string, prio int, mt, pat string) Rule {
		return Rule{ID: id(n), Source: src, Priority: prio, MatchType: mt, Pattern: pat}
	}
	rules := []Rule{
		mk(1, SourceSeed, 100, MatchMerchant, "A"),
		mk(2, SourceLLM, 100, MatchMerchant, "A"),
		mk(3, SourceUser, 200, MatchMerchant, "A"),
		mk(4, SourceUser, 100, MatchRegex, "a"),
		mk(5, SourceUser, 100, MatchContains, "ab"),
		mk(6, SourceUser, 100, MatchContains, "abcd"),
		mk(7, SourceUser, 100, MatchPrefix, "ab"),
		mk(8, SourceUser, 100, MatchPrefix, "abc"),
		mk(9, SourceUser, 100, MatchMerchant, "A"),
		mk(10, SourceUser, 100, MatchMerchant, "B"),
	}
	set, err := Compile(rules)
	if err != nil {
		t.Fatal(err)
	}
	var got []byte
	for _, r := range set.Rules() {
		got = append(got, r.ID[15])
	}
	// user @100: merchants by id (9, 10), prefixes longest first (8, 7),
	// contains longest first (6, 5), regex (4); user @200 (3); llm (2); seed (1).
	want := []byte{9, 10, 8, 7, 6, 5, 4, 3, 2, 1}
	if string(got) != string(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestFirstAndMatching(t *testing.T) {
	cat := id(50)
	set, err := Compile([]Rule{
		{ID: id(1), Source: SourceSeed, Priority: 100, MatchType: MatchContains, Pattern: "COFFEE", SetKind: "spend"},
		{ID: id(2), Source: SourceUser, Priority: 100, MatchType: MatchMerchant, Pattern: "BEAN BAR", SetCategory: &cat},
	})
	if err != nil {
		t.Fatal(err)
	}
	sub := Subject{Descriptor: "THE COFFEE BEAN BAR", MerchantKey: "BEAN BAR", AmountCents: -450}
	first, ok := set.First(sub)
	if !ok || first.ID != id(2) {
		t.Fatalf("first = %v %v, want the user rule", first.ID, ok)
	}
	all := set.Matching(sub)
	if len(all) != 2 || all[0].ID != id(2) || all[1].ID != id(1) {
		t.Fatalf("matching = %v", all)
	}
	if _, ok := set.First(Subject{Descriptor: "OTHER", MerchantKey: "OTHER"}); ok {
		t.Fatal("matched an unrelated descriptor")
	}
}

func TestSeedKeys(t *testing.T) {
	for _, tc := range [][3]string{
		{"home", "Rent & mortgage", "home.rent_mortgage"},
		{"other", "Bank fees", "other.bank_fees"},
		{"income", "Salary", "income.salary"},
		{"shopping", "Online orders", "shopping.online_orders"},
		{"health", "Dental & vision", "health.dental_vision"},
	} {
		if got := seedKey(tc[0], tc[1]); got != tc[2] {
			t.Errorf("seedKey(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
	seen := map[string]bool{}
	for _, c := range seedCategories {
		for _, k := range append([]string{c.key}, childKeys(c)...) {
			if seen[k] {
				t.Errorf("duplicate seed key %q", k)
			}
			seen[k] = true
		}
	}
	for _, r := range seedRules {
		if r.category != "" && !seen[r.category] {
			t.Errorf("seed rule %s points at unknown category %q", r.key, r.category)
		}
		if _, err := compileRule(Rule{MatchType: r.matchType, Pattern: r.pattern}); err != nil {
			t.Errorf("seed rule %s: %v", r.key, err)
		}
	}
}

func childKeys(c seedCategory) []string {
	var out []string
	for _, n := range c.children {
		out = append(out, seedKey(c.key, n))
	}
	return out
}
