// Package ofx parses OFX statements (1.x SGML and 2.x XML, also QFX) into a
// statement.Statement. It reads bank and credit-card statement responses only.
//
// The tokenizer is hand-written on purpose: OFX 1.x leaves leaf tags unclosed,
// which encoding/xml rejects, and nothing here resolves entities beyond the
// five predefined ones, so there is no DTD or external-entity handling at all.
package ofx

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

// ID is the parser id stored with imports.
const ID = "ofx"

const (
	maxElements = 200_000
	maxDepth    = 32
)

// ErrParse wraps every parse failure; messages never contain file content.
var ErrParse = errors.New("ofx")

func perr(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrParse, fmt.Sprintf(format, a...))
}

// Parser implements statement.Parser for OFX/QFX.
type Parser struct{}

var _ statement.Parser = Parser{}

// ID returns "ofx".
func (Parser) ID() string { return ID }

// Version changes when the output for the same input may change.
func (Parser) Version() int { return 1 }

// Detect is certain for content sniffed as OFX.
func (Parser) Detect(d statement.Document) float64 {
	if d.MediaType == statement.MediaOFX || (d.MediaType == "" && statement.Sniff(d.Data) == statement.MediaOFX) {
		return 1
	}
	return 0
}

// Parse reads one account statement. A file holding several statements is an
// error rather than a silent pick of one.
func (Parser) Parse(d statement.Document) (statement.Statement, error) {
	root, err := tokenize(statement.DecodeText(d.Data))
	if err != nil {
		return statement.Statement{}, err
	}
	var rs []*node
	if m := root.find("BANKMSGSRSV1"); m != nil {
		rs = append(rs, m.findAll("STMTRS")...)
	}
	if m := root.find("CREDITCARDMSGSRSV1"); m != nil {
		rs = append(rs, m.findAll("CCSTMTRS")...)
	}
	switch len(rs) {
	case 0:
		return statement.Statement{}, perr("no bank or credit-card statement found")
	case 1:
	default:
		return statement.Statement{}, perr("the file holds %d statements; one account per file is supported", len(rs))
	}
	st, err := parseStatement(rs[0])
	if err != nil {
		return statement.Statement{}, err
	}
	if org := root.find("SONRS"); org != nil {
		if o := org.find("ORG"); o != nil {
			st.Institution = clean(o.value)
		}
	}
	return st, nil
}

func parseStatement(rs *node) (statement.Statement, error) {
	var st statement.Statement
	credit := rs.name == "CCSTMTRS"
	st.Currency = strings.ToUpper(clean(rs.child("CURDEF")))
	if st.Currency == "" {
		return st, perr("CURDEF is missing")
	}

	acct := rs.find("CCACCTFROM")
	if !credit {
		acct = rs.find("BANKACCTFROM")
	}
	if acct == nil {
		return st, perr("account block is missing")
	}
	st.Last4 = last4(acct.child("ACCTID"))
	switch {
	case credit:
		st.AccountKind = "credit"
	default:
		switch strings.ToUpper(clean(acct.child("ACCTTYPE"))) {
		case "CHECKING":
			st.AccountKind = "chequing"
		case "SAVINGS", "MONEYMRKT", "CD":
			st.AccountKind = "savings"
		case "CREDITLINE":
			st.AccountKind = "credit"
		default:
			return st, perr("unsupported ACCTTYPE")
		}
	}

	if tl := rs.find("BANKTRANLIST"); tl != nil {
		var err error
		if st.PeriodStart, err = optDate(tl.child("DTSTART")); err != nil {
			return st, err
		}
		if st.PeriodEnd, err = optDate(tl.child("DTEND")); err != nil {
			return st, err
		}
		type fl struct {
			line statement.Line
			fit  string
		}
		var lines []fl
		for _, t := range tl.findAll("STMTTRN") {
			l, fit, err := parseTxn(t)
			if err != nil {
				return st, fmt.Errorf("%w (transaction %d)", err, len(lines)+1)
			}
			lines = append(lines, fl{l, fit})
		}
		// FITID only breaks ties between lines posted on the same day.
		sort.SliceStable(lines, func(i, j int) bool {
			a, b := lines[i], lines[j]
			if !a.line.PostedOn.Equal(b.line.PostedOn) {
				return a.line.PostedOn.Before(b.line.PostedOn)
			}
			if a.fit == "" || b.fit == "" || a.fit == b.fit {
				return false
			}
			return fitLess(a.fit, b.fit)
		})
		for _, l := range lines {
			st.Lines = append(st.Lines, l.line)
		}
	}
	if lb := rs.find("LEDGERBAL"); lb != nil {
		c, err := parseCents(lb.child("BALAMT"))
		if err != nil {
			return st, perr("LEDGERBAL: %v", err)
		}
		st.Closing = &c
		if st.PeriodEnd.IsZero() {
			if st.PeriodEnd, err = optDate(lb.child("DTASOF")); err != nil {
				return st, err
			}
		}
	}
	for _, l := range st.Lines {
		if st.PeriodStart.IsZero() || l.PostedOn.Before(st.PeriodStart) {
			st.PeriodStart = l.PostedOn
		}
		if st.PeriodEnd.IsZero() || l.PostedOn.After(st.PeriodEnd) {
			st.PeriodEnd = l.PostedOn
		}
	}
	return st, nil
}

// Types whose sign is unambiguous (DEBIT out, CREDIT in). A file that contradicts them uses the
// opposite convention (or is corrupt); importing it would flip every total, so
// it fails instead.
var (
	// Only the two generic types: PAYMENT, FEE, POS and friends legitimately
	// carry either sign (card payments, refunds, reversals).
	debitTypes  = map[string]bool{"DEBIT": true}
	creditTypes = map[string]bool{"CREDIT": true}
)

func parseTxn(t *node) (statement.Line, string, error) {
	var l statement.Line
	var err error
	if l.PostedOn, err = parseDate(t.child("DTPOSTED")); err != nil {
		return l, "", err
	}
	if u := t.child("DTUSER"); clean(u) != "" {
		if l.TxnOn, err = parseDate(u); err != nil {
			return l, "", err
		}
	}
	if l.AmountCents, err = parseCents(t.child("TRNAMT")); err != nil {
		return l, "", perr("TRNAMT: %v", err)
	}
	typ := strings.ToUpper(clean(t.child("TRNTYPE")))
	if (debitTypes[typ] && l.AmountCents > 0) || (creditTypes[typ] && l.AmountCents < 0) {
		return l, "", perr("amount sign contradicts TRNTYPE %s", typ)
	}
	l.KindHint = typ
	l.Description = clean(t.child("NAME"))
	if l.Description == "" {
		l.Description = clean(t.child("MEMO"))
	}
	return l, clean(t.child("FITID")), nil
}

func fitLess(a, b string) bool {
	if len(a) != len(b) && isDigits(a) && isDigits(b) {
		return len(a) < len(b)
	}
	return a < b
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func last4(id string) string {
	var keep []rune
	for _, r := range id {
		if r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' {
			keep = append(keep, r)
		}
	}
	if len(keep) > 4 {
		keep = keep[len(keep)-4:]
	}
	return string(keep)
}

func clean(s string) string { return strings.Join(strings.Fields(s), " ") }
