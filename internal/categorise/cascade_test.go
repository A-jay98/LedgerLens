package categorise

import (
	"testing"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func id() uuid.UUID { return uuid.New() }

type world struct {
	groceries, dining, salary, archived uuid.UUID
	p1, p2                              uuid.UUID
	chequing, card, joint               uuid.UUID
	holders                             map[uuid.UUID][]Holder
	cats                                []Category
}

func newWorld() *world {
	w := &world{groceries: id(), dining: id(), salary: id(), archived: id(), p1: id(), p2: id(), chequing: id(), card: id(), joint: id()}
	w.cats = []Category{
		{ID: w.groceries, Key: "food.groceries", Name: "Groceries"},
		{ID: w.dining, Key: "food.dining_out", Name: "Dining out"},
		{ID: w.salary, Key: "income.salary", Name: "Salary"},
		{ID: w.archived, Key: "old", Name: "Old", Archived: true},
		{ID: id(), Key: "a.dup", Name: "Dup"},
		{ID: id(), Key: "b.dup", Name: "Dup"},
	}
	w.holders = map[uuid.UUID][]Holder{
		w.chequing: {{PersonID: w.p1, Primary: true}},
		w.card:     {{PersonID: w.p1, Primary: true}},
		w.joint: {
			{PersonID: w.p1, Primary: true, CardLast4: "1111", StatementName: "CARDMEMBER ONE"},
			{PersonID: w.p2, CardLast4: "2222", StatementName: "CARDMEMBER TWO"},
		},
	}
	return w
}

func (w *world) cascade(t *testing.T, rules []ledger.Rule, opt Options) *Cascade {
	t.Helper()
	if opt.ConfidentAt == 0 {
		opt.ConfidentAt = 0.8
	}
	c, err := NewCascade(rules, w.cats, w.holders, nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCascadeKind(t *testing.T) {
	w := newWorld()
	seed := ledger.Rule{ID: id(), Source: ledger.SourceSeed, MatchType: ledger.MatchContains, Pattern: "PAYMENT RECEIVED", AccountKind: "credit", Direction: ledger.DirIn, SetKind: "card_payment"}
	user := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchContains, Pattern: "PAYMENT RECEIVED", SetKind: "transfer"}
	cases := []struct {
		name  string
		rules []ledger.Rule
		row   Row
		kind  string
		src   string
	}{
		{"rule beats statement hint", []ledger.Rule{seed}, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "PAYMENT RECEIVED", AmountCents: 100, KindHint: "income", Kind: "income", KindSource: "statement"}, "card_payment", "rule"},
		{"seed rule's hidden account kind", []ledger.Rule{seed}, Row{AccountID: w.chequing, AccountKind: "chequing", Descriptor: "PAYMENT RECEIVED", AmountCents: 100, Kind: "income", KindSource: "default"}, "income", "default"},
		{"user rule beats seed", []ledger.Rule{seed, user}, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "PAYMENT RECEIVED", AmountCents: 100}, "transfer", "rule"},
		{"statement hint beats default", nil, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "X", AmountCents: -100, KindHint: "fee"}, "fee", "statement"},
		{"stored statement kind survives without lines", nil, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "X", AmountCents: -100, Kind: "fee", KindSource: "statement"}, "fee", "statement"},
		{"default out is spend", nil, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "X", AmountCents: -100, Kind: "fee", KindSource: "rule"}, "spend", "default"},
		{"default in on a card is a refund", nil, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "X", AmountCents: 100}, "refund", "default"},
		{"default in elsewhere is income", nil, Row{AccountID: w.chequing, AccountKind: "chequing", Descriptor: "X", AmountCents: 100}, "income", "default"},
		{"user kind stays", []ledger.Rule{user}, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "PAYMENT RECEIVED", AmountCents: 100, Kind: "spend", KindSource: "user"}, "spend", "user"},
		{"link kind stays", []ledger.Rule{user}, Row{AccountID: w.card, AccountKind: "credit", Descriptor: "PAYMENT RECEIVED", AmountCents: 100, Kind: "refund", KindSource: "link"}, "refund", "link"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := w.cascade(t, c.rules, Options{}).Decide(c.row)
			if d.Kind != c.kind || d.KindSource != c.src {
				t.Fatalf("kind %s/%s, want %s/%s", d.Kind, d.KindSource, c.kind, c.src)
			}
		})
	}
}

func TestCascadeCategory(t *testing.T) {
	w := newWorld()
	userRule := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchMerchant, Pattern: "MARKET", SetCategory: &w.dining}
	seedRule := ledger.Rule{ID: id(), Source: ledger.SourceSeed, MatchType: ledger.MatchContains, Pattern: "MARKET", SetCategory: &w.groceries}
	archivedRule := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchContains, Pattern: "OLD", SetCategory: &w.archived}
	base := Row{AccountID: w.card, AccountKind: "credit", Descriptor: "MARKET", MerchantKey: "MARKET", AmountCents: -500}
	with := func(f func(*Row)) Row { r := base; f(&r); return r }
	cases := []struct {
		name  string
		rules []ledger.Rule
		row   Row
		cat   *uuid.UUID
		src   string
		rev   string
	}{
		{"user rule first", []ledger.Rule{seedRule, userRule}, base, &w.dining, "rule", ""},
		{"seed rule", []ledger.Rule{seedRule}, base, &w.groceries, "rule", ""},
		{"statement hint names a category", nil, with(func(r *Row) { r.CategoryHint = "groceries" }), &w.groceries, "statement", ""},
		{"statement hint by key", nil, with(func(r *Row) { r.CategoryHint = "food.dining_out" }), &w.dining, "statement", ""},
		{"unknown statement hint is ignored", nil, with(func(r *Row) { r.CategoryHint = "MISC" }), nil, "", "new_merchant"},
		{"ambiguous hint is ignored", nil, with(func(r *Row) { r.CategoryHint = "dup" }), nil, "", "new_merchant"},
		{"archived hint is ignored", nil, with(func(r *Row) { r.CategoryHint = "old" }), nil, "", "new_merchant"},
		{"rule beats statement hint", []ledger.Rule{seedRule}, with(func(r *Row) { r.CategoryHint = "dining out" }), &w.groceries, "rule", ""},
		{"archived rule category is skipped", []ledger.Rule{archivedRule}, with(func(r *Row) { r.Descriptor = "OLD STORE" }), nil, "", "new_merchant"},
		{"confident suggestion waits for a yes", nil, with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.9 }), &w.dining, "llm", "new_merchant"},
		{"suggestion at the threshold counts", nil, with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.8 }), &w.dining, "llm", "new_merchant"},
		{"weak suggestion is unsure", nil, with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.5 }), nil, "", "unsure"},
		{"rule beats suggestion", []ledger.Rule{seedRule}, with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.99 }), &w.groceries, "rule", ""},
		{"archived suggestion is ignored", nil, with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.archived, 0.99 }), nil, "", "new_merchant"},
		{"user category stays", []ledger.Rule{userRule}, with(func(r *Row) { r.CategoryID, r.CategorySource = &w.groceries, "user" }), &w.groceries, "user", ""},
		{"link category stays", []ledger.Rule{userRule}, with(func(r *Row) { r.CategoryID, r.CategorySource = &w.groceries, "link" }), &w.groceries, "link", ""},
		{"reviewed stays out of Review", nil, with(func(r *Row) { r.Reviewed = true }), nil, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := w.cascade(t, c.rules, Options{}).Decide(c.row)
			if (d.Category == nil) != (c.cat == nil) || (c.cat != nil && *d.Category != *c.cat) || d.CategorySource != c.src || d.Review != c.rev {
				t.Fatalf("got cat %v/%q review %q, want %v/%q review %q", d.Category, d.CategorySource, d.Review, c.cat, c.src, c.rev)
			}
		})
	}
	t.Run("auto accept skips Review", func(t *testing.T) {
		r := with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.9 })
		d := w.cascade(t, nil, Options{AutoAccept: true, ConfidentAt: 0.8, AutoAt: 0.9}).Decide(r)
		if d.Category == nil || d.CategorySource != "llm" || d.Review != "" {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("auto accept wants more than confident", func(t *testing.T) {
		r := with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.85 })
		d := w.cascade(t, nil, Options{AutoAccept: true, ConfidentAt: 0.8, AutoAt: 0.9}).Decide(r)
		if d.Category == nil || d.Review != "new_merchant" {
			t.Fatalf("%+v", d)
		}
	})
	t.Run("auto accept leaves large charges and money in to a person", func(t *testing.T) {
		opt := Options{AutoAccept: true, ConfidentAt: 0.8, AutoAt: 0.9, AutoMaxCents: 50000}
		big := with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence, r.AmountCents = &w.dining, 0.99, -50001 })
		if d := w.cascade(t, nil, opt).Decide(big); d.Review != "new_merchant" {
			t.Fatalf("large: %+v", d)
		}
		opt.AutoMaxCents = 0 // no limit
		if d := w.cascade(t, nil, opt).Decide(big); d.Review != "" {
			t.Fatalf("no limit: %+v", d)
		}
	})
	t.Run("confident_at moves the line", func(t *testing.T) {
		r := with(func(r *Row) { r.SuggestedCategory, r.SuggestedConfidence = &w.dining, 0.9 })
		d := w.cascade(t, nil, Options{ConfidentAt: 0.95}).Decide(r)
		if d.Category != nil || d.Review != "unsure" {
			t.Fatalf("%+v", d)
		}
	})
}

func TestCascadeTransfersNeverNeedACategory(t *testing.T) {
	w := newWorld()
	rule := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchContains, Pattern: "TO SAVINGS", SetKind: "transfer"}
	d := w.cascade(t, []ledger.Rule{rule}, Options{}).Decide(Row{
		AccountID: w.chequing, AccountKind: "chequing", Descriptor: "TO SAVINGS", AmountCents: -10000,
		CategoryID: &w.dining, CategorySource: "rule",
	})
	if d.Kind != "transfer" || d.Category != nil || d.CategorySource != "" || d.Review != "" {
		t.Fatalf("%+v", d)
	}
	d = w.cascade(t, nil, Options{}).Decide(Row{AccountID: w.card, AccountKind: "credit", Descriptor: "X", AmountCents: -1, KindHint: "card_payment"})
	if d.Review != "" {
		t.Fatalf("card payment in Review: %+v", d)
	}
}

func TestCascadeReviewReasons(t *testing.T) {
	w := newWorld()
	payroll := ledger.Rule{ID: id(), Source: ledger.SourceSeed, MatchType: ledger.MatchContains, Pattern: "PAYROLL", AccountKind: "chequing", Direction: ledger.DirIn, SetCategory: &w.salary, SetKind: "income"}
	interest := ledger.Rule{ID: id(), Source: ledger.SourceSeed, MatchType: ledger.MatchPrefix, Pattern: "INTEREST", SetKind: "interest"}
	incomeRule := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchContains, Pattern: "GIFT", SetKind: "income"}
	c := func(opt Options, rs ...ledger.Rule) *Cascade { return w.cascade(t, rs, opt) }
	in := func(acct uuid.UUID, kind, desc string, amt int64) Row {
		return Row{AccountID: acct, AccountKind: kind, Descriptor: desc, MerchantKey: desc, AmountCents: amt}
	}
	if d := c(Options{}, payroll).Decide(in(w.chequing, "chequing", "PAYROLL ACME", 100000)); d.Review != "" || d.CategorySource != "rule" {
		t.Fatalf("payroll: %+v", d)
	}
	if d := c(Options{}, payroll).Decide(in(w.chequing, "chequing", "E-TRANSFER IN", 5000)); d.Review != "money_in" {
		t.Fatalf("unexplained money in: %+v", d)
	}
	if d := c(Options{}, incomeRule).Decide(in(w.chequing, "chequing", "GIFT FROM FRIEND", 5000)); d.Review != "" {
		t.Fatalf("a rule explained it: %+v", d)
	}
	if d := c(Options{}, interest).Decide(in(w.chequing, "chequing", "INTEREST PAID", 12)); d.Review != "" || d.Kind != "interest" {
		t.Fatalf("interest: %+v", d)
	}
	if d := c(Options{}).Decide(in(w.card, "credit", "CAFE", -400)); d.Review != "new_merchant" {
		t.Fatalf("new merchant: %+v", d)
	}
	if d := c(Options{}).Decide(in(w.card, "credit", "CAFE", 400)); d.Kind != "refund" || d.Review != "new_merchant" {
		t.Fatalf("uncategorised refund: %+v", d)
	}
	// Joint account: only primary applied.
	row := in(w.joint, "credit", "CAFE", -400)
	row.CategoryID, row.CategorySource = &w.dining, "user"
	if d := c(Options{}).Decide(row); d.Review != "" || d.PersonSource != "primary" {
		t.Fatalf("ask_person off: %+v", d)
	}
	if d := c(Options{AskPerson: true}).Decide(row); d.Review != "person" {
		t.Fatalf("ask_person on: %+v", d)
	}
	row.Cardholder = "CARDMEMBER TWO"
	if d := c(Options{AskPerson: true}).Decide(row); d.Review != "" || d.PersonSource != "cardholder" || *d.Person != w.p2 {
		t.Fatalf("cardholder named: %+v", d)
	}
	single := in(w.card, "credit", "CAFE", -400)
	single.CategoryID, single.CategorySource = &w.dining, "user"
	if d := c(Options{AskPerson: true}).Decide(single); d.Review != "" {
		t.Fatalf("single holder asked: %+v", d)
	}
}

func TestCascadePerson(t *testing.T) {
	w := newWorld()
	rule := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchContains, Pattern: "KIDS", SetPerson: &w.p2}
	c := w.cascade(t, []ledger.Rule{rule}, Options{})
	base := Row{AccountID: w.joint, AccountKind: "credit", Descriptor: "KIDS TOYS", AmountCents: -100}
	cases := []struct {
		name       string
		cardholder string
		want       uuid.UUID
		src        string
	}{
		{"cardholder name", "cardmember   one", w.p1, "cardholder"},
		{"cardholder last four", "•••• 2222", w.p2, "cardholder"},
		{"cardholder beats rule", "CARDMEMBER ONE", w.p1, "cardholder"},
		{"rule when the statement names nobody", "", w.p2, "rule"},
		{"unknown cardholder falls to the rule", "SOMEONE ELSE", w.p2, "rule"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			r.Cardholder = tc.cardholder
			d := c.Decide(r)
			if d.Person == nil || *d.Person != tc.want || d.PersonSource != tc.src {
				t.Fatalf("%+v", d)
			}
		})
	}
	r := base
	r.Descriptor = "CAFE"
	if d := c.Decide(r); d.PersonSource != "primary" || *d.Person != w.p1 {
		t.Fatalf("primary fallback: %+v", d)
	}
	r.PersonID, r.PersonSource = &w.p2, "user"
	if d := c.Decide(r); d.PersonSource != "user" || *d.Person != w.p2 {
		t.Fatalf("user person: %+v", d)
	}
	// Two holders sharing a printed name: it names nobody.
	w.holders[w.joint] = []Holder{{PersonID: w.p1, Primary: true, StatementName: "SAME"}, {PersonID: w.p2, StatementName: "SAME"}}
	r = base
	r.Descriptor, r.Cardholder = "CAFE", "SAME"
	if d := w.cascade(t, nil, Options{}).Decide(r); d.PersonSource != "primary" {
		t.Fatalf("ambiguous name: %+v", d)
	}
}

func TestCascadeShared(t *testing.T) {
	w := newWorld()
	shareRule := ledger.Rule{ID: id(), Source: ledger.SourceUser, MatchType: ledger.MatchContains, Pattern: "BEAUTY", SetShared: true}
	row := func(acct uuid.UUID, desc string) Row {
		return Row{AccountID: acct, AccountKind: "credit", Descriptor: desc, AmountCents: -100}
	}

	// A rule can say shared.
	d := w.cascade(t, []ledger.Rule{shareRule}, Options{}).Decide(row(w.card, "BEAUTY SHOP"))
	if !d.Shared || d.Person != nil || d.PersonSource != srcRule || d.Rule == nil {
		t.Fatalf("%+v", d)
	}
	// The statement's cardholder still wins over a rule.
	r := row(w.joint, "BEAUTY SHOP")
	r.Cardholder = "CARDMEMBER TWO"
	d = w.cascade(t, []ledger.Rule{shareRule}, Options{}).Decide(r)
	if d.Shared || d.Person == nil || *d.Person != w.p2 || d.PersonSource != srcCardholder {
		t.Fatalf("%+v", d)
	}
	// An account default applies when nothing names a person, and asks nothing of the user.
	c, err := NewCascade(nil, w.cats, w.holders, map[uuid.UUID]bool{w.joint: true}, Options{ConfidentAt: 0.8, AskPerson: true})
	if err != nil {
		t.Fatal(err)
	}
	d = c.Decide(row(w.joint, "ANYWHERE"))
	if !d.Shared || d.PersonSource != srcAccount || d.Review == reviewPerson {
		t.Fatalf("%+v", d)
	}
	// Other accounts keep the primary holder.
	d = c.Decide(row(w.card, "ANYWHERE"))
	if d.Shared || d.Person == nil || *d.Person != w.p1 || d.PersonSource != srcPrimary {
		t.Fatalf("%+v", d)
	}
	// The user's own choice stays, shared or not.
	u := row(w.joint, "ANYWHERE")
	u.PersonSource, u.Shared = srcUser, true
	d = c.Decide(u)
	if !d.Shared || d.PersonSource != srcUser {
		t.Fatalf("%+v", d)
	}
}
