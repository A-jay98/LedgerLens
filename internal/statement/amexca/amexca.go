// Package amexca parses American Express Canada card statements from the text
// of the PDF (pdftotext -layout). BETA: built from one public sample.
//
// Evidence: Amex Canada's public sample statement (an instalment-plan account
// with one cardholder), read as text through a web page reader, so exact
// column positions were never seen. The parser therefore matches words and
// their order, never columns. Assumptions, each unverified against a real
// Cobalt or multi-cardholder statement:
//
//  1. Summary labels "Previous Balance" and "New Balance" carry the opening and
//     closing balance as the last amount on their line.
//  2. The two full dates ("Mon DD, YYYY") that appear first in the document are
//     the period start and end. The end date supplies the year of every
//     transaction date (printed without a year); a transaction month later than
//     the end month belongs to the previous year.
//  3. Transactions sit under "New Payments", "New Transactions for <NAME>" and
//     "Other Account Transactions", each ending at a "Total of ..." line. A row
//     is "Mon DD  Mon DD  details  amount", the amount last on the line.
//  4. A row's details may wrap, and the amount may be on a later line (payment
//     rows are followed by a "Reference ..." line). Text after a completed row
//     that is not a new row is ignored; this covers foreign-currency detail
//     lines, whose CAD amount is assumed to be the one on the main row.
//     A wrapped line ending in a number with two decimals is taken as the
//     amount (it cannot be told apart without column positions).
//  5. Amounts print positive for charges and negative for credits, with a
//     leading or trailing minus (or CR). Household sign is the opposite.
//  6. "Plan It Installment" sections are skipped entirely. If the account's
//     summary moves money into or out of a plan, the balance gate will fail
//     loudly rather than the parser guessing.
//  7. Where a section prints a total, the parsed rows must add up to it.
//  8. The cardholder section name is taken as printed after "New Transactions
//     for"; payments and other-account rows carry no cardholder.
//  9. The statement's account number is shown after "Account Ending"; only the
//     last four digits are kept.
//
// Amounts are int64 cents; nothing is logged and errors carry no amounts.
package amexca

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

// ID is the parser id stored with imports.
const ID = "amex_ca_pdf"

// Parser implements statement.Parser for Amex Canada PDF statements.
type Parser struct{}

// New returns the parser.
func New() Parser { return Parser{} }

// ID returns the stored parser id.
func (Parser) ID() string { return ID }

// Version changes when the output for the same input may change.
func (Parser) Version() int { return 1 }

var markers = []string{
	"previous balance", "less payments", "plus purchases",
	"equals new balance", "your transactions", "plus fees",
}

// Detect needs the Amex name plus at least two summary labels.
func (Parser) Detect(d statement.Document) float64 {
	text := strings.ToLower(strings.Join(d.Pages, "\n"))
	if !strings.Contains(text, "american express") && !strings.Contains(text, "amex") {
		return 0
	}
	n := 0
	for _, m := range markers {
		if strings.Contains(text, m) {
			n++
		}
	}
	if n < 2 {
		return 0
	}
	return min(0.6+0.1*float64(n), 0.95)
}

var (
	amountRe  = `-?\$?\s?[\d,]+\.\d{2}(?:\s?-|\s?CR)?`
	tailAmt   = regexp.MustCompile(`(?:^|\s)(` + amountRe + `)\s*$`)
	refAmt    = regexp.MustCompile(`\s{2,}(` + amountRe + `)\s*$`)
	prevBalRe = regexp.MustCompile(`(?i)^\s*previous\s+balance\b`)
	newBalRe  = regexp.MustCompile(`(?i)^\s*(equals\s+)?new\s+balance\b`)
	planRe    = regexp.MustCompile(`(?i)^\s*plan\s*it\b`)
	contRe    = regexp.MustCompile(`(?i)\s*\(?\s*(continued|cont'?d\.?)\s*\)?\s*$`)
	monDay    = `(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)[a-z]*\.?\s+(\d{1,2})`
	rowRe     = regexp.MustCompile(`(?i)^\s*` + monDay + `\s+` + monDay + `\s+(.*)$`)
	fullDate  = regexp.MustCompile(`(?i)\b(Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)[a-z]*\.?\s+(\d{1,2}),?\s+(\d{4})\b`)
	acctRe    = regexp.MustCompile(`(?i)account\s+ending\s*(?:in)?[\s:#-]*([\d][\d -]*)`)
	totalRe   = regexp.MustCompile(`(?i)^\s*total\s+of\s+(.*?)\s*(` + amountRe + `)?\s*$`)
	newTxRe   = regexp.MustCompile(`(?i)^\s*new\s+transactions\s+for\s+(.+?)\s*$`)
	feeRe     = regexp.MustCompile(`(?i)\bfees?\b`)
	interestR = regexp.MustCompile(`(?i)\binterest\b`)
	months    = map[string]time.Month{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
)

// parseCents reads a printed amount into cents as printed (card convention).
func parseCents(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg, s = true, strings.TrimSpace(s[1:])
	}
	if strings.HasSuffix(s, "-") {
		neg, s = true, strings.TrimSpace(s[:len(s)-1])
	}
	if up := strings.ToUpper(s); strings.HasSuffix(up, "CR") {
		neg, s = true, strings.TrimSpace(s[:len(s)-2])
	}
	s = strings.NewReplacer("$", "", ",", "", " ", "").Replace(s)
	i := strings.IndexByte(s, '.')
	if i < 0 || len(s)-i != 3 {
		return 0, false
	}
	v, err := strconv.ParseInt(s[:i]+s[i+1:], 10, 64)
	if err != nil {
		return 0, false
	}
	if neg {
		v = -v
	}
	return v, true
}

type section int

const (
	none section = iota
	payments
	newTx
	other
	plan
)

type pending struct {
	posted, txn time.Time
	desc        string
	holder      string
	sec         section
}

// Parse reads the statement. Errors name the problem, never an amount.
func (Parser) Parse(d statement.Document) (statement.Statement, error) {
	var lines []string
	for _, p := range d.Pages {
		lines = append(lines, strings.Split(p, "\n")...)
	}
	st := statement.Statement{Institution: "American Express Canada", AccountKind: "credit", Currency: "CAD"}

	// Header: account, dates, summary balances.
	var dates []time.Time
	pairFound := false // a single line with two dates beats two scattered ones
	var prev, next *int64
	for _, l := range lines {
		if st.Last4 == "" {
			if m := acctRe.FindStringSubmatch(l); m != nil {
				digits := strings.Map(func(r rune) rune {
					if r >= '0' && r <= '9' {
						return r
					}
					return -1
				}, m[1])
				if len(digits) >= 4 {
					st.Last4 = digits[len(digits)-4:]
				}
			}
		}
		var onLine []time.Time
		for _, m := range fullDate.FindAllStringSubmatch(l, -1) {
			day, _ := strconv.Atoi(m[2])
			y, _ := strconv.Atoi(m[3])
			onLine = append(onLine, statement.Day(y, months[strings.ToLower(m[1][:3])], day))
		}
		if len(onLine) >= 2 && !pairFound {
			dates, pairFound = onLine[:2], true
		} else if !pairFound && len(dates) < 2 {
			dates = append(dates, onLine...)
			if len(dates) > 2 {
				dates = dates[:2]
			}
		}
		if m := tailAmt.FindStringSubmatch(l); m != nil {
			if c, ok := parseCents(m[1]); ok {
				switch {
				case prev == nil && prevBalRe.MatchString(l):
					v := -c
					prev = &v
				case next == nil && newBalRe.MatchString(l):
					v := -c
					next = &v
				}
			}
		}
	}
	if prev == nil || next == nil {
		return st, fmt.Errorf("amexca: summary balances not found (previous=%t new=%t)", prev != nil, next != nil)
	}
	if len(dates) < 2 {
		return st, fmt.Errorf("amexca: statement period dates not found")
	}
	if dates[1].Before(dates[0]) {
		dates[0], dates[1] = dates[1], dates[0]
	}
	st.PeriodStart, st.PeriodEnd = dates[0], dates[1]
	st.Opening, st.Closing = prev, next
	end := st.PeriodEnd

	resolve := func(mon string, day string) (time.Time, error) {
		m := months[strings.ToLower(mon[:3])]
		dd, _ := strconv.Atoi(day)
		y := end.Year()
		if m > end.Month() {
			y--
		}
		t := statement.Day(y, m, dd)
		if t.Month() != m {
			return t, fmt.Errorf("amexca: invalid transaction date")
		}
		return t, nil
	}

	var (
		sec    = none
		holder string
		cur    *pending
		sum    int64 // sum of printed amounts in current section
	)
	emit := func(p *pending, amt int64) {
		l := statement.Line{
			PostedOn: p.posted, TxnOn: p.txn, AmountCents: -amt,
			Description: strings.Join(strings.Fields(p.desc), " "), Cardholder: p.holder,
		}
		switch {
		case p.sec == payments:
			l.KindHint = "card_payment"
		case p.sec == other && interestR.MatchString(l.Description) && amt > 0:
			l.KindHint = "interest"
		case p.sec == other && feeRe.MatchString(l.Description) && amt > 0:
			l.KindHint = "fee"
		case amt < 0:
			l.KindHint = "refund"
		}
		st.Lines = append(st.Lines, l)
		sum += amt
	}
	var perr error
	for _, raw := range lines {
		l := strings.TrimRight(raw, " \t\r")
		low := strings.ToLower(strings.TrimSpace(l))
		if low == "" {
			continue
		}
		// Section boundaries.
		if m := totalRe.FindStringSubmatch(l); m != nil && strings.HasPrefix(low, "total of") {
			if cur != nil {
				return st, fmt.Errorf("amexca: incomplete row before a total line")
			}
			if sec != none && sec != plan && m[2] != "" {
				want, ok := parseCents(m[2])
				if ok && want != sum {
					return st, fmt.Errorf("amexca: section %q does not add up to its printed total", strings.TrimSpace(m[1]))
				}
			}
			sec, sum = none, 0
			continue
		}
		switch {
		case cur == nil && planRe.MatchString(l) && !rowRe.MatchString(l):
			sec, cur, sum = plan, nil, 0
			continue
		case cur == nil && strings.HasPrefix(low, "new payments"):
			if sec != payments {
				sum = 0
			}
			sec, holder = payments, ""
			continue
		case cur == nil && newTxRe.MatchString(l):
			name := strings.TrimSpace(contRe.ReplaceAllString(newTxRe.FindStringSubmatch(l)[1], ""))
			if sec != newTx || holder != name {
				sum = 0
			}
			sec, holder = newTx, name
			continue
		case cur == nil && strings.HasPrefix(low, "other account transactions"):
			if sec != other {
				sum = 0
			}
			sec, holder = other, ""
			continue
		}
		if sec == none || sec == plan {
			continue
		}
		if m := rowRe.FindStringSubmatch(l); m != nil {
			if cur != nil {
				return st, fmt.Errorf("amexca: a transaction row has no amount")
			}
			p := &pending{holder: holder, sec: sec}
			if p.posted, perr = resolve(m[1], m[2]); perr != nil {
				return st, perr
			}
			if p.txn, perr = resolve(m[3], m[4]); perr != nil {
				return st, perr
			}
			// Amex prints Transaction Date first, then Posting Date.
			p.posted, p.txn = p.txn, p.posted
			rest := m[5]
			if a := tailAmt.FindStringSubmatchIndex(rest); a != nil {
				if c, ok := parseCents(rest[a[2]:a[3]]); ok {
					p.desc = rest[:a[0]]
					emit(p, c)
					continue
				}
			}
			p.desc = rest
			cur = p
			continue
		}
		if cur == nil {
			continue // wrapped or foreign-currency text after a finished row
		}
		isRef := strings.HasPrefix(low, "reference")
		re := tailAmt
		if isRef {
			re = refAmt // a reference number must not be read as the amount
		}
		if a := re.FindStringSubmatchIndex(l); a != nil {
			if c, ok := parseCents(l[a[2]:a[3]]); ok {
				if !isRef {
					cur.desc += " " + l[:a[0]]
				}
				emit(cur, c)
				cur = nil
				continue
			}
		}
		if !isRef {
			cur.desc += " " + l
		}
	}
	if cur != nil {
		return st, fmt.Errorf("amexca: last transaction row has no amount")
	}
	return st, nil
}
