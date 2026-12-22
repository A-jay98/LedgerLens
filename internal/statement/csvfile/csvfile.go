// Package csvfile reads bank CSV exports into a statement.Statement.
//
// Nothing about a bank is assumed: the person maps the columns once (date,
// description, amount or debit and credit, optional balance, card and currency)
// and the mapping is saved on the account as a Profile. Guess only pre-fills
// that form from the header names and the shape of the data; it never decides.
//
// Parse errors are MappingErrors whose text names a row number and a column
// role, never file content, so they are safe to show and to store.
package csvfile

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

// ID is the parser id stored with imports.
const ID = "csv"

const (
	// MaxRows bounds one file; the import pipeline's own line limit is the same.
	MaxRows = 20000
	// maxCols bounds a row's width so a hostile file cannot blow up memory.
	maxCols = 256
)

// Profile says how to read an account's CSV exports (columns 0-based). Its
// JSON form is what is stored on the account; it matches ledger.CSVProfile.
type Profile struct {
	AmountColumn      *int   `json:"amountColumn,omitempty"`
	BalanceColumn     *int   `json:"balanceColumn,omitempty"`
	CardColumn        *int   `json:"cardColumn,omitempty"`
	CreditColumn      *int   `json:"creditColumn,omitempty"`
	CurrencyColumn    *int   `json:"currencyColumn,omitempty"`
	DateColumn        int    `json:"dateColumn"`
	DateFormat        string `json:"dateFormat"`
	DebitColumn       *int   `json:"debitColumn,omitempty"`
	DescriptionColumn int    `json:"descriptionColumn"`
	HasHeader         *bool  `json:"hasHeader,omitempty"`
	InvertAmount      *bool  `json:"invertAmount,omitempty"`
}

// header reports whether the first row is a header. Unset means yes, since
// that is how nearly every export is written; the mapping form always sets it.
func (p Profile) header() bool { return p.HasHeader == nil || *p.HasHeader }

// MappingError means the file does not read with the mapping given. Its text is
// safe to show: it never quotes the file.
type MappingError struct{ Msg string }

func (e *MappingError) Error() string { return "csv: " + e.Msg }

// UserDetail is the sentence shown to the person.
func (e *MappingError) UserDetail() string { return e.Msg }

func merr(format string, a ...any) error { return &MappingError{Msg: fmt.Sprintf(format, a...)} }

// Parser is a statement.Parser bound to one account's profile. It is never
// picked by layout detection: the import pipeline builds it from the account.
type Parser struct{ Profile Profile }

var _ statement.Parser = Parser{}

// ID returns "csv".
func (Parser) ID() string { return ID }

// Version changes when the output for the same input may change.
func (Parser) Version() int { return 1 }

// Detect is certain for CSV content, since the profile decides the rest.
func (Parser) Detect(d statement.Document) float64 {
	if d.MediaType == statement.MediaCSV {
		return 1
	}
	return 0
}

// Parse reads d with the bound profile.
func (p Parser) Parse(d statement.Document) (statement.Statement, error) {
	return Read(statement.DecodeText(d.Data), p.Profile)
}

// Validate checks a profile that came from a person, before it is saved.
func (p Profile) Validate() error {
	cols := []*int{p.AmountColumn, p.BalanceColumn, p.CardColumn, p.CreditColumn, p.CurrencyColumn, p.DebitColumn}
	for _, c := range cols {
		if c != nil && (*c < 0 || *c >= maxCols) {
			return errors.New("columns must be 0 to 255")
		}
	}
	if p.DateColumn < 0 || p.DateColumn >= maxCols || p.DescriptionColumn < 0 || p.DescriptionColumn >= maxCols {
		return errors.New("columns must be 0 to 255")
	}
	hasAmount := p.AmountColumn != nil
	hasSplit := p.DebitColumn != nil || p.CreditColumn != nil
	switch {
	case hasAmount && hasSplit:
		return errors.New("use an amount column or debit and credit columns, not both")
	case !hasAmount && (p.DebitColumn == nil || p.CreditColumn == nil):
		return errors.New("an amount column, or both debit and credit columns, is needed")
	}
	if !validLayout(p.DateFormat) {
		return errors.New("the date format is not one that can be read")
	}
	// The roles must be different columns, or one cell would be read twice.
	seen := map[int]bool{}
	for _, c := range append(cols, &p.DateColumn, &p.DescriptionColumn) {
		if c == nil {
			continue
		}
		if seen[*c] {
			return errors.New("each role needs its own column")
		}
		seen[*c] = true
	}
	return nil
}

// Read parses a CSV file's text with profile p.
func Read(text string, p Profile) (statement.Statement, error) {
	if err := p.Validate(); err != nil {
		return statement.Statement{}, merr("The mapping is not complete: %s.", err)
	}
	delim := detectDelimiter(text)
	rows, err := records(text, delim, MaxRows+2)
	if err != nil {
		return statement.Statement{}, merr("The file could not be read as a table.")
	}
	first := 0
	if p.header() {
		first = 1
	}
	if len(rows) > MaxRows+first {
		return statement.Statement{}, merr("The file has more than %d rows.", MaxRows)
	}
	need := p.maxColumn() + 1
	var lines []parsedRow
	currency := ""
	for i := first; i < len(rows); i++ {
		r := rows[i]
		n := i + 1 // 1-based row in the file, as a person counts
		if need > len(r) {
			return statement.Statement{}, merr("Row %d has %d columns but the mapping needs %d.", n, len(r), need)
		}
		date, err := parseDate(p.DateFormat, r[p.DateColumn])
		if err != nil {
			return statement.Statement{}, merr("Row %d: the date does not read as %s. Check the date column and format.", n, describeLayout(p.DateFormat))
		}
		amount, err := p.amount(r)
		if err != nil {
			return statement.Statement{}, merr("Row %d: %s.", n, err)
		}
		pr := parsedRow{date: date, amount: amount, desc: strings.TrimSpace(r[p.DescriptionColumn])}
		if p.CardColumn != nil {
			pr.card = strings.TrimSpace(r[*p.CardColumn])
		}
		if p.BalanceColumn != nil {
			if b, ok := parseCents(r[*p.BalanceColumn]); ok {
				pr.balance, pr.hasBal = b, true
			}
		}
		if p.CurrencyColumn != nil {
			if c := strings.ToUpper(strings.TrimSpace(r[*p.CurrencyColumn])); c != "" && (currency == "" || currency == "CAD") {
				currency = c
			}
		}
		lines = append(lines, pr)
	}
	st := statement.Statement{Currency: currency}
	for _, l := range lines {
		st.Lines = append(st.Lines, statement.Line{
			PostedOn: l.date, AmountCents: l.amount, Description: l.desc, Cardholder: l.card,
		})
	}
	if p.BalanceColumn != nil {
		st.Opening, st.Closing = balances(lines)
	}
	return st, nil
}

type parsedRow struct {
	date    time.Time
	amount  int64
	balance int64
	hasBal  bool
	desc    string
	card    string
}

func (p Profile) maxColumn() int {
	m := max(p.DateColumn, p.DescriptionColumn)
	for _, c := range []*int{p.AmountColumn, p.BalanceColumn, p.CardColumn, p.CreditColumn, p.CurrencyColumn, p.DebitColumn} {
		if c != nil {
			m = max(m, *c)
		}
	}
	return m
}

// amount returns the row's amount in the household's sign (out is negative).
func (p Profile) amount(r []string) (int64, error) {
	if p.AmountColumn != nil {
		v, ok := parseCents(r[*p.AmountColumn])
		if !ok {
			return 0, errors.New("the amount is missing or not a number")
		}
		if p.InvertAmount != nil && *p.InvertAmount {
			v = -v
		}
		return v, nil
	}
	// Debit and credit columns hold magnitudes: debit leaves the account,
	// credit enters it, whichever sign the bank printed.
	var out, in int64
	var haveOut, haveIn bool
	if s := strings.TrimSpace(r[*p.DebitColumn]); s != "" {
		v, ok := parseCents(s)
		if !ok {
			return 0, errors.New("the debit is not a number")
		}
		out, haveOut = abs(v), true
	}
	if s := strings.TrimSpace(r[*p.CreditColumn]); s != "" {
		v, ok := parseCents(s)
		if !ok {
			return 0, errors.New("the credit is not a number")
		}
		in, haveIn = abs(v), true
	}
	if !haveOut && !haveIn {
		return 0, errors.New("it has neither a debit nor a credit")
	}
	return in - out, nil
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// balances derives the opening and closing balance from a running-balance
// column: the balance after the chronologically last line, and the balance
// before the first. It works out which way the file is ordered, and whether
// the bank prints owed money as a positive balance, from how the balances
// chain; when nothing is certain it reports nothing for the gate to catch.
func balances(rows []parsedRow) (opening, closing *int64) {
	if len(rows) == 0 {
		return nil, nil
	}
	for _, r := range rows {
		if !r.hasBal {
			return nil, nil
		}
	}
	chrono := make([]parsedRow, len(rows))
	copy(chrono, rows)
	reverse := func(s []parsedRow) {
		for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
			s[i], s[j] = s[j], s[i]
		}
	}
	if rows[0].date.After(rows[len(rows)-1].date) {
		reverse(chrono)
	}
	same, opp := chain(chrono)
	if same+opp == 0 || same < len(chrono)-1 && opp < len(chrono)-1 {
		// Not a clean chain this way: try the other order.
		alt := make([]parsedRow, len(chrono))
		copy(alt, chrono)
		reverse(alt)
		s2, o2 := chain(alt)
		if max(s2, o2) > max(same, opp) {
			chrono, same, opp = alt, s2, o2
		}
	}
	if same+opp == 0 {
		return nil, nil // no step shows which way balances move: claim nothing
	}
	sign := int64(1)
	if opp > same {
		sign = -1
	}
	o := sign*chrono[0].balance - chrono[0].amount
	c := sign * chrono[len(chrono)-1].balance
	return &o, &c
}

// chain counts the steps where the balance moved by the line's amount (same)
// or by its negation (opp).
func chain(rows []parsedRow) (same, opp int) {
	for i := 1; i < len(rows); i++ {
		d := rows[i].balance - rows[i-1].balance
		switch {
		case d == rows[i].amount && d == -rows[i].amount: // zero amount: no evidence
		case d == rows[i].amount:
			same++
		case d == -rows[i].amount:
			opp++
		}
	}
	return same, opp
}

// parseCents reads a money cell: $1,234.56, 1 234,56, (12.30), -12.30, 12.30-,
// 12.30 CR is not guessed. It reports false for blank or unreadable text.
func parseCents(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	neg := false
	s = strings.TrimSpace(strings.TrimPrefix(s, "$")) // "$-12.30"
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg, s = true, strings.TrimSpace(s[1:len(s)-1])
	}
	if t, ok := strings.CutSuffix(s, "-"); ok {
		neg, s = !neg, strings.TrimSpace(t)
	}
	for _, sign := range []string{"-", "\u2212", "\u2013"} { // hyphen, minus sign, en dash
		if t, ok := strings.CutPrefix(s, sign); ok {
			neg, s = !neg, strings.TrimSpace(t)
			break
		}
	}
	if t, ok := strings.CutPrefix(s, "+"); ok {
		s = strings.TrimSpace(t)
	}
	s = strings.TrimLeft(s, "$")
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\u00a0", ""), " ", "")
	// Decimal comma ("12,30") only when it is the last separator and has 1 or 2 digits after it.
	dot, comma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
	if comma > dot && len(s)-comma-1 <= 2 && len(s)-comma-1 >= 1 && dot < 0 && strings.Count(s, ",") == 1 {
		s = strings.Replace(s, ",", ".", 1)
	}
	s = strings.ReplaceAll(s, ",", "")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" && frac == "" || len(whole) > 14 || !digits(whole) || !digits(frac) {
		return 0, false
	}
	if len(frac) > 2 {
		if strings.Trim(frac[2:], "0") != "" {
			return 0, false // not a whole number of cents
		}
		frac = frac[:2]
	}
	var v int64
	for _, r := range whole {
		v = v*10 + int64(r-'0')
	}
	f := (frac + "00")[:2]
	v = v*100 + int64(f[0]-'0')*10 + int64(f[1]-'0')
	if neg {
		v = -v
	}
	return v, true
}

// detectDelimiter picks among comma, semicolon, tab and pipe the one that
// splits the first rows into the same number of columns, more than one.
func detectDelimiter(text string) rune {
	head := text
	if len(head) > 32<<10 {
		head = head[:32<<10]
	}
	best, bestScore := ',', 0
	for _, d := range []rune{',', ';', '\t', '|'} {
		rows, _ := records(head, d, 30)
		counts := map[int]int{}
		for _, r := range rows {
			counts[len(r)]++
		}
		for width, n := range counts {
			if width < 2 {
				continue
			}
			if score := n*1000 + width; score > bestScore {
				best, bestScore = d, score
			}
		}
	}
	return best
}

// records splits text into rows (quotes, CRLF and embedded newlines handled),
// dropping blank rows, reading at most limit rows.
func records(text string, delim rune, limit int) ([][]string, error) {
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	var out [][]string
	for len(out) < limit {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return out, err
		}
		if len(rec) > maxCols {
			rec = rec[:maxCols]
		}
		blank := true
		for i := range rec {
			rec[i] = strings.TrimSpace(strings.TrimPrefix(rec[i], "\ufeff"))
			if rec[i] != "" {
				blank = false
			}
		}
		if !blank {
			out = append(out, rec)
		}
	}
	return out, nil
}

// clipCell shortens a cell for display.
func clipCell(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "\u2026"
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// CardLast4 returns the last four digits shared by every card cell of the file,
// when the profile has a card column. It reports false when there is no card
// column, a cell has fewer than four digits, or the cells differ: a file with
// two cards says nothing about which account it is.
func CardLast4(text string, p Profile) (string, bool) {
	if p.CardColumn == nil {
		return "", false
	}
	rows, err := records(text, detectDelimiter(text), MaxRows+2)
	if err != nil {
		return "", false
	}
	if p.header() && len(rows) > 0 {
		rows = rows[1:]
	}
	found := ""
	for _, r := range rows {
		if *p.CardColumn >= len(r) || strings.TrimSpace(r[*p.CardColumn]) == "" {
			continue
		}
		var digits []rune
		for _, c := range r[*p.CardColumn] {
			if c >= '0' && c <= '9' {
				digits = append(digits, c)
			}
		}
		if len(digits) < 4 {
			return "", false
		}
		l4 := string(digits[len(digits)-4:])
		if found != "" && found != l4 {
			return "", false
		}
		found = l4
	}
	return found, found != ""
}
