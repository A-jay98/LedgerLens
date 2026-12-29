package categorise

import (
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

// Where a decided field came from. These are the values stored in
// txn.kind_source, category_source and person_source.
const (
	srcRule       = "rule"
	srcStatement  = "statement"
	srcDefault    = "default"
	srcLLM        = "llm"
	srcCardholder = "cardholder"
	srcPrimary    = "primary"
	srcUser       = "user"
	srcAccount    = "account"
	srcLink       = "link"
)

// Review reasons.
const (
	reviewNewMerchant = "new_merchant"
	reviewUnsure      = "unsure"
	reviewPerson      = "person"
	reviewMoneyIn     = "money_in"
)

var kinds = []string{"spend", "income", "transfer", "card_payment", "refund", "fee", "interest"}

// Holder is one person on an account, as statements name them.
type Holder struct {
	PersonID      uuid.UUID
	Primary       bool
	CardLast4     string
	StatementName string
}

// Row is one transaction as the cascade sees it.
type Row struct {
	ID          uuid.UUID
	AccountID   uuid.UUID
	AccountKind string
	AmountCents int64
	Descriptor  string
	MerchantKey string

	// The LLM's one answer for the merchant, when there is one.
	SuggestedCategory   *uuid.UUID
	SuggestedConfidence float32

	// What is stored now.
	Kind           string
	KindSource     string
	CategoryID     *uuid.UUID
	CategorySource string
	PersonID       *uuid.UUID
	PersonSource   string
	Shared         bool

	// Read from the statement.
	CategoryHint string
	KindHint     string
	Cardholder   string // empty when absent or when the lines disagree

	// Reviewed is set once the user acted: it never goes back to Review.
	Reviewed bool
}

// Decision is what the cascade says a row should hold.
type Decision struct {
	Kind           string
	KindSource     string
	Category       *uuid.UUID
	CategorySource string
	Person         *uuid.UUID
	Shared         bool // counts for the whole household; Person is then nil
	PersonSource   string
	Rule           *uuid.UUID
	Review         string
}

// Options are the settings the cascade reads.
type Options struct {
	ConfidentAt float32 // 0..1
	AskPerson   bool
	AutoAccept  bool
	// AutoAt and AutoMaxCents further limit AutoAccept: a model's own
	// confidence is unreliable, so a suggestion is filed unasked only when it
	// clears AutoAt (0..1) and the charge is small enough (0 = no limit).
	AutoAt       float32
	AutoMaxCents int64
}

// Cascade decides rows against one household's rules, categories and holders.
type Cascade struct {
	rules   *ledger.RuleSet
	hints   map[string]uuid.UUID // folded category name or key → id; unambiguous, not archived
	usable  map[uuid.UUID]bool   // categories a decision may use
	holders map[uuid.UUID][]Holder
	shared  map[uuid.UUID]bool // accounts whose spending is shared by default
	opt     Options
}

// Category is what the cascade needs to know of one category.
type Category struct {
	ID       uuid.UUID
	Key      string
	Name     string
	Archived bool
}

// NewCascade builds the decider. Rules come from the rule rows themselves, so
// hidden filters on seeded rules apply.
func NewCascade(rules []ledger.Rule, cats []Category, holders map[uuid.UUID][]Holder, sharedAccounts map[uuid.UUID]bool, opt Options) (*Cascade, error) {
	set, err := ledger.Compile(rules)
	if err != nil {
		return nil, err
	}
	c := &Cascade{rules: set, hints: map[string]uuid.UUID{}, usable: map[uuid.UUID]bool{}, holders: holders, shared: sharedAccounts, opt: opt}
	seen := map[string]int{}
	for _, cat := range cats {
		if cat.Archived {
			continue
		}
		c.usable[cat.ID] = true
		for _, k := range []string{cat.Name, cat.Key} {
			if k = fold(k); k != "" {
				seen[k]++
				c.hints[k] = cat.ID
			}
		}
	}
	for k, n := range seen {
		if n > 1 {
			delete(c.hints, k) // two categories answer to it: guessing would be wrong
		}
	}
	return c, nil
}

// Decide runs the cascade for one row. Fields whose source is user (or link)
// come back as they are.
func (c *Cascade) Decide(r Row) Decision {
	matches := c.rules.Matching(ledger.Subject{
		Descriptor: r.Descriptor, MerchantKey: r.MerchantKey, AmountCents: r.AmountCents,
		AccountID: r.AccountID, AccountKind: r.AccountKind,
	})
	var d Decision
	var kindRule, catRule, personRule *uuid.UUID

	// Kind: rule → statement hint → default.
	switch r.KindSource {
	case srcUser, srcLink:
		d.Kind, d.KindSource = r.Kind, r.KindSource
	default:
		if i := slices.IndexFunc(matches, func(m ledger.Rule) bool { return m.SetKind != "" }); i >= 0 {
			d.Kind, d.KindSource, kindRule = matches[i].SetKind, srcRule, &matches[i].ID
		} else if hint := validKind(r.KindHint); hint != "" {
			d.Kind, d.KindSource = hint, srcStatement
		} else if r.KindSource == srcStatement && validKind(r.Kind) != "" {
			d.Kind, d.KindSource = r.Kind, srcStatement // the lines are gone; the import's own answer stands
		} else {
			d.Kind, d.KindSource = defaultKind(r), srcDefault
		}
	}
	moves := d.Kind == "transfer" || d.Kind == "card_payment"

	// Category: user rule → seed rule → statement hint → confident suggestion.
	switch {
	case r.CategorySource == srcUser || r.CategorySource == srcLink:
		d.Category, d.CategorySource = r.CategoryID, r.CategorySource
	case moves:
		// Money moving between own accounts has no category.
	default:
		if i := slices.IndexFunc(matches, func(m ledger.Rule) bool { return m.SetCategory != nil && c.usable[*m.SetCategory] }); i >= 0 {
			d.Category, d.CategorySource, catRule = matches[i].SetCategory, srcRule, &matches[i].ID
		} else if id, ok := c.hints[fold(r.CategoryHint)]; ok && r.CategoryHint != "" {
			d.Category, d.CategorySource = &id, srcStatement
		} else if s := r.SuggestedCategory; s != nil && c.usable[*s] && r.SuggestedConfidence >= c.opt.ConfidentAt {
			d.Category, d.CategorySource = s, srcLLM
		}
	}

	// Person: cardholder → rule → account's shared default → primary holder.
	if r.PersonSource == srcUser {
		d.Person, d.Shared, d.PersonSource = r.PersonID, r.Shared, srcUser
	} else {
		holders := c.holders[r.AccountID]
		if p := cardholder(holders, r.Cardholder); p != nil {
			d.Person, d.PersonSource = p, srcCardholder
		} else if i := slices.IndexFunc(matches, func(m ledger.Rule) bool { return m.SetPerson != nil || m.SetShared }); i >= 0 {
			d.Person, d.Shared, d.PersonSource, personRule = matches[i].SetPerson, matches[i].SetShared, srcRule, &matches[i].ID
		} else if c.shared[r.AccountID] {
			d.Shared, d.PersonSource = true, srcAccount
		} else if i := slices.IndexFunc(holders, func(h Holder) bool { return h.Primary }); i >= 0 {
			p := holders[i].PersonID
			d.Person, d.PersonSource = &p, srcPrimary
		}
	}

	switch {
	case catRule != nil:
		d.Rule = catRule
	case kindRule != nil:
		d.Rule = kindRule
	default:
		d.Rule = personRule
	}
	if !r.Reviewed && !moves {
		d.Review = c.review(r, d, len(c.holders[r.AccountID]))
	}
	return d
}

func (c *Cascade) review(r Row, d Decision, holders int) string {
	if d.Category != nil {
		if d.CategorySource == srcLLM && !c.autoFiles(r, d) {
			return reviewNewMerchant // only suggested: wait for a yes
		}
	} else {
		switch d.Kind {
		case "income":
			switch {
			case d.KindSource == srcRule: // a rule classified it: nothing left to explain
			case r.AccountKind != "credit":
				return reviewMoneyIn
			default:
				return reviewNewMerchant
			}
		case "spend", "fee", "refund":
			if s := r.SuggestedCategory; s != nil && c.usable[*s] {
				return reviewUnsure
			}
			return reviewNewMerchant
		}
	}
	if c.opt.AskPerson && d.PersonSource == srcPrimary && holders > 1 {
		return reviewPerson
	}
	return ""
}

// autoFiles reports whether an LLM suggestion may be used without asking:
// auto-accept is on, the model is sure enough, and the charge is an ordinary
// spend that is not unusually large.
func (c *Cascade) autoFiles(r Row, d Decision) bool {
	o := c.opt
	if !o.AutoAccept || r.SuggestedConfidence < max(o.AutoAt, o.ConfidentAt) {
		return false
	}
	if d.Kind != "spend" && d.Kind != "fee" {
		return false
	}
	if o.AutoMaxCents > 0 && (r.AmountCents > o.AutoMaxCents || -r.AmountCents > o.AutoMaxCents) {
		return false
	}
	return true
}

// defaultKind is what a line is when nothing else says: out is spending; in
// is a refund on a card and income elsewhere.
func defaultKind(r Row) string {
	switch {
	case r.AmountCents <= 0:
		return "spend"
	case r.AccountKind == "credit":
		return "refund"
	}
	return "income"
}

func validKind(k string) string {
	if slices.Contains(kinds, k) {
		return k
	}
	return ""
}

// cardholder finds the one holder a statement's cardholder text names, by
// printed name or by the card's last four digits.
func cardholder(holders []Holder, printed string) *uuid.UUID {
	printed = strings.TrimSpace(printed)
	if printed == "" {
		return nil
	}
	var digits []rune
	for _, r := range printed {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	last4 := ""
	if len(digits) >= 4 {
		last4 = string(digits[len(digits)-4:])
	}
	var found *uuid.UUID
	for _, h := range holders {
		byName := h.StatementName != "" && fold(h.StatementName) == fold(printed)
		byCard := h.CardLast4 != "" && h.CardLast4 == last4
		if !byName && !byCard {
			continue
		}
		if found != nil && *found != h.PersonID {
			return nil // two people answer to it
		}
		id := h.PersonID
		found = &id
	}
	return found
}

func fold(s string) string { return strings.ToUpper(strings.Join(strings.Fields(s), " ")) }
