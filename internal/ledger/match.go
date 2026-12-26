package ledger

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
)

// Rule match types.
const (
	MatchMerchant = "merchant"
	MatchPrefix   = "prefix"
	MatchContains = "contains"
	MatchRegex    = "regex"
)

// Rule sources, in the order they run.
const (
	SourceUser = "user"
	SourceLLM  = "llm"
	SourceSeed = "seed"
)

// Rule directions. In is money coming in (positive amount), out is money
// going out (negative).
const (
	DirIn  = "in"
	DirOut = "out"
)

// Rule is one categorisation rule as stored. Nil or empty fields do not
// constrain the match; Set* fields are what the rule decides.
type Rule struct {
	ID          uuid.UUID
	Source      string
	Priority    int
	MatchType   string
	Pattern     string
	AccountID   *uuid.UUID
	AccountKind string
	Direction   string
	MinAbsCents *int64
	MaxAbsCents *int64

	SetCategory *uuid.UUID
	SetPerson   *uuid.UUID
	SetShared   bool // the rule marks matches as shared by the whole household
	SetKind     string
}

// Subject is what a rule is matched against: one transaction as the matcher
// sees it. MerchantKey is the NormaliseMerchant key of the descriptor.
type Subject struct {
	Descriptor  string
	MerchantKey string
	AmountCents int64
	AccountID   uuid.UUID
	AccountKind string
}

// ErrBadPattern marks a rule pattern that cannot be compiled.
var ErrBadPattern = errors.New("invalid rule pattern")

// RuleSet is a compiled, ordered set of rules. It is immutable and safe for
// concurrent use; T08's categoriser and the preview endpoint both build one
// per run.
type RuleSet struct {
	rules []compiled
}

type compiled struct {
	Rule
	pattern string // folded pattern for merchant, prefix and contains
	re      *regexp.Regexp
}

// Compile validates and orders rules. The result runs user rules first, then
// llm, then seed; inside a source by priority (lower first), then by
// specificity (merchant, prefix, contains, regex; longer patterns first
// among prefix and among contains), then by id.
func Compile(rules []Rule) (*RuleSet, error) {
	out := make([]compiled, 0, len(rules))
	for _, r := range rules {
		c, err := compileRule(r)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b compiled) int { return CompareRules(a.Rule, b.Rule) })
	return &RuleSet{rules: out}, nil
}

func compileRule(r Rule) (compiled, error) {
	c := compiled{Rule: r}
	switch r.MatchType {
	case MatchMerchant, MatchPrefix, MatchContains:
		c.pattern = fold(r.Pattern)
		if c.pattern == "" {
			return c, fmt.Errorf("%w: empty", ErrBadPattern)
		}
	case MatchRegex:
		re, err := regexp.Compile("(?i)" + r.Pattern)
		if err != nil {
			return c, fmt.Errorf("%w: %w", ErrBadPattern, err)
		}
		c.re = re
	default:
		return c, fmt.Errorf("%w: unknown match type", ErrBadPattern)
	}
	return c, nil
}

// CompareRules is the order rules run in. Rules with an unknown source or
// match type sort last.
func CompareRules(a, b Rule) int {
	if c := sourceRank(a.Source) - sourceRank(b.Source); c != 0 {
		return c
	}
	if a.Priority != b.Priority {
		if a.Priority < b.Priority {
			return -1
		}
		return 1
	}
	if c := typeRank(a.MatchType) - typeRank(b.MatchType); c != 0 {
		return c
	}
	if a.MatchType == MatchPrefix || a.MatchType == MatchContains {
		// Longer, so more specific, first.
		if la, lb := len(fold(a.Pattern)), len(fold(b.Pattern)); la != lb {
			return lb - la
		}
	}
	return strings.Compare(a.ID.String(), b.ID.String())
}

func sourceRank(s string) int {
	switch s {
	case SourceUser:
		return 0
	case SourceLLM:
		return 1
	case SourceSeed:
		return 2
	}
	return 3
}

func typeRank(t string) int {
	switch t {
	case MatchMerchant:
		return 0
	case MatchPrefix:
		return 1
	case MatchContains:
		return 2
	case MatchRegex:
		return 3
	}
	return 4
}

// Rules returns the rules in the order they run.
func (s *RuleSet) Rules() []Rule {
	out := make([]Rule, len(s.rules))
	for i, c := range s.rules {
		out[i] = c.Rule
	}
	return out
}

// First returns the first rule that matches, or false.
func (s *RuleSet) First(sub Subject) (Rule, bool) {
	for i := range s.rules {
		if s.rules[i].matches(sub) {
			return s.rules[i].Rule, true
		}
	}
	return Rule{}, false
}

// Matching returns every rule that matches, in running order. The cascade
// decides per field (kind, category, person), so a caller walks this list and
// takes the first rule that sets each field.
func (s *RuleSet) Matching(sub Subject) []Rule {
	var out []Rule
	for i := range s.rules {
		if s.rules[i].matches(sub) {
			out = append(out, s.rules[i].Rule)
		}
	}
	return out
}

func (c *compiled) matches(sub Subject) bool {
	if c.AccountID != nil && *c.AccountID != sub.AccountID {
		return false
	}
	if c.AccountKind != "" && c.AccountKind != sub.AccountKind {
		return false
	}
	switch c.Direction {
	case DirIn:
		if sub.AmountCents <= 0 {
			return false
		}
	case DirOut:
		if sub.AmountCents >= 0 {
			return false
		}
	}
	abs := sub.AmountCents
	if abs < 0 {
		abs = -abs
	}
	if c.MinAbsCents != nil && abs < *c.MinAbsCents {
		return false
	}
	if c.MaxAbsCents != nil && abs > *c.MaxAbsCents {
		return false
	}
	switch c.MatchType {
	case MatchMerchant:
		return strings.EqualFold(sub.MerchantKey, c.pattern)
	case MatchPrefix:
		return strings.HasPrefix(fold(sub.Descriptor), c.pattern)
	case MatchContains:
		return strings.Contains(fold(sub.Descriptor), c.pattern)
	case MatchRegex:
		return c.re.MatchString(collapse(sub.Descriptor))
	}
	return false
}

var spaces = regexp.MustCompile(`\s+`)

// collapse trims and squeezes runs of whitespace.
func collapse(s string) string { return spaces.ReplaceAllString(strings.TrimSpace(s), " ") }

// fold is the comparison form of descriptors and patterns: upper case,
// whitespace squeezed.
func fold(s string) string { return strings.ToUpper(collapse(s)) }
