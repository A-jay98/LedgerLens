package csvfile

import (
	"strings"
)

// Preview is what the mapping form needs to show: the first rows of the file
// and a guess at the mapping. The guess is only a pre-fill; the person always
// confirms it the first time.
type Preview struct {
	Delimiter string
	// Rows are the first rows as written, cells shortened for display.
	Rows [][]string
	// Columns is the widest row among Rows.
	Columns int
	// Guess is a pre-filled mapping. Its DateFormat is empty when the dates
	// could be read in more than one way; see DateFormats.
	Guess Profile
	// DateFormats are the layouts (Go) that read every date in the guessed
	// date column. More than one means day and month are ambiguous.
	DateFormats []string
	// Preset names the pre-fill when the shape matched a reported layout.
	Preset string
}

const (
	previewRows = 8
	sampleRows  = 400
)

// Inspect reads the start of a CSV file and builds the mapping form's preview.
func Inspect(text string) Preview {
	delim := detectDelimiter(text)
	rows, _ := records(text, delim, sampleRows)
	p := Preview{Delimiter: string(delim)}
	for i, r := range rows {
		if i < previewRows {
			cells := make([]string, len(r))
			for j, c := range r {
				cells[j] = clipCell(c, 60)
			}
			p.Rows = append(p.Rows, cells)
		}
		p.Columns = max(p.Columns, len(r))
	}
	if len(rows) == 0 || p.Columns == 0 {
		return p
	}
	hasHeader := looksLikeHeader(rows[0])
	g := Profile{HasHeader: &hasHeader, DateColumn: -1, DescriptionColumn: -1}
	body := rows
	if hasHeader {
		body = rows[1:]
		guessFromHeader(&g, rows[0])
	} else {
		p.Preset = guessHeaderless(&g, body, p.Columns)
	}
	guessFromData(&g, body, p.Columns)
	if g.DateColumn < 0 {
		g.DateColumn = 0
	}
	if g.DescriptionColumn < 0 {
		g.DescriptionColumn = pickDescription(&g, body, p.Columns)
	}
	if g.AmountColumn == nil && g.DebitColumn == nil && g.CreditColumn == nil {
		if c := firstNumericColumn(&g, body, p.Columns); c >= 0 {
			g.AmountColumn = &c
		}
	}
	// Cards often print charges as positive numbers: no negative amount at all
	// in a column with many rows suggests that.
	if g.AmountColumn != nil && len(body) >= 3 {
		neg := false
		for _, r := range body {
			if *g.AmountColumn < len(r) {
				if v, ok := parseCents(r[*g.AmountColumn]); ok && v < 0 {
					neg = true
					break
				}
			}
		}
		if !neg {
			t := true
			g.InvertAmount = &t
		}
	}
	var samples []string
	for _, r := range body {
		if g.DateColumn < len(r) {
			samples = append(samples, r[g.DateColumn])
		}
	}
	p.DateFormats = dateFormats(samples)
	if len(p.DateFormats) == 1 {
		g.DateFormat = p.DateFormats[0]
	}
	p.Guess = g
	return p
}

func norm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '_' || r == '-' || r == '#' }), " ")
}

// looksLikeHeader: a first row with no date and no amount in it.
func looksLikeHeader(row []string) bool {
	for _, c := range row {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if len(dateFormats([]string{c})) > 0 {
			return false
		}
		if _, ok := parseCents(c); ok {
			return false
		}
	}
	return true
}

// guessFromHeader fills columns from common English header names.
func guessFromHeader(g *Profile, head []string) {
	find := func(names ...string) int {
		for _, n := range names {
			for i, h := range head {
				if norm(h) == n {
					return i
				}
			}
		}
		return -1
	}
	set := func(dst **int, names ...string) {
		if i := find(names...); i >= 0 {
			*dst = &i
		}
	}
	if i := find("posted date", "posting date", "post date", "date", "transaction date", "trans date", "booking date", "date and time", "transaction date and time"); i >= 0 {
		g.DateColumn = i
	}
	if i := find("description", "transaction description", "details", "memo", "payee", "merchant", "narrative", "name", "payee", "transaction", "activity sub type"); i >= 0 {
		g.DescriptionColumn = i
	}
	set(&g.AmountColumn, "amount", "transaction amount", "amount cad", "cad", "cad$", "amount (cad)", "net cash amount")
	set(&g.DebitColumn, "debit", "debit amount", "withdrawal", "withdrawals", "money out", "paid out", "charges")
	set(&g.CreditColumn, "credit", "credit amount", "deposit", "deposits", "money in", "paid in", "payments")
	set(&g.BalanceColumn, "balance", "running balance", "account balance", "ending balance")
	set(&g.CardColumn, "card", "card number", "card no", "card holder", "cardholder", "card member", "member name")
	set(&g.CurrencyColumn, "currency", "ccy")
	if g.AmountColumn != nil && (g.DebitColumn != nil || g.CreditColumn != nil) {
		// Both kinds present: trust the split columns only if both exist.
		if g.DebitColumn != nil && g.CreditColumn != nil {
			g.AmountColumn = nil
		} else {
			g.DebitColumn, g.CreditColumn = nil, nil
		}
	}
	if g.AmountColumn == nil && (g.DebitColumn == nil) != (g.CreditColumn == nil) {
		g.DebitColumn, g.CreditColumn = nil, nil
	}
}

// guessHeaderless recognises headerless bank layouts by column count and
// shape, and names the preset it used. Both are reported by third-party
// projects and users, not by the bank (see docs/imports.md): a pre-fill only.
//
//	5 columns: date, description, debit, credit, card   (CIBC credit card)
//	4 columns: date, description, debit, credit         (CIBC chequing)
func guessHeaderless(g *Profile, body [][]string, cols int) string {
	if (cols != 5 && cols != 4) || len(body) == 0 {
		return ""
	}
	var debits, credits int
	for _, r := range body {
		if len(r) != cols || len(dateFormats([]string{r[0]})) == 0 || r[1] == "" {
			return ""
		}
		for _, c := range r[2:4] {
			if _, ok := parseCents(c); c != "" && !ok {
				return ""
			}
		}
		// A debit and a credit on one line is not this layout.
		if r[2] != "" && r[3] != "" {
			return ""
		}
		if r[2] != "" {
			debits++
		}
		if r[3] != "" {
			credits++
		}
	}
	// Four columns are common: only a file that uses both money columns, never
	// together, is taken for this layout (not "date, text, amount, <blank>").
	if cols == 4 && (debits == 0 || credits == 0) {
		return ""
	}
	d, c := 2, 3
	g.DateColumn, g.DescriptionColumn = 0, 1
	g.DebitColumn, g.CreditColumn = &d, &c
	if cols == 4 {
		return "date, description, debit, credit"
	}
	card := 4
	g.CardColumn = &card
	return "date, description, debit, credit, card"
}

// guessFromData finds the date column from the data when the header did not.
func guessFromData(g *Profile, body [][]string, cols int) {
	if len(body) == 0 {
		return
	}
	if g.DateColumn < 0 {
		findDateColumn(g, body, cols)
	}
	// Two numeric columns of which at most one is filled per row: debit and credit.
	if g.AmountColumn == nil && g.DebitColumn == nil {
		var num []int
		for c := range cols {
			if c != g.DateColumn && isNumericColumn(body, c) {
				num = append(num, c)
			}
		}
		if len(num) == 2 && exclusive(body, num[0], num[1]) {
			a, b := num[0], num[1]
			g.DebitColumn, g.CreditColumn = &a, &b
		}
	}
}

func findDateColumn(g *Profile, body [][]string, cols int) {
	for c := range cols {
		ok, n := 0, 0
		for _, r := range body {
			if c >= len(r) || strings.TrimSpace(r[c]) == "" {
				continue
			}
			n++
			if len(dateFormats([]string{r[c]})) > 0 {
				ok++
			}
		}
		if n > 0 && ok*10 >= n*9 {
			g.DateColumn = c
			return
		}
	}
}

func isNumericColumn(body [][]string, c int) bool {
	n, ok := 0, 0
	for _, r := range body {
		if c >= len(r) || strings.TrimSpace(r[c]) == "" {
			continue
		}
		n++
		if _, k := parseCents(r[c]); k {
			ok++
		}
	}
	return n > 0 && ok*10 >= n*9
}

func exclusive(body [][]string, a, b int) bool {
	for _, r := range body {
		if a < len(r) && b < len(r) && strings.TrimSpace(r[a]) != "" && strings.TrimSpace(r[b]) != "" {
			return false
		}
	}
	return true
}

func used(g *Profile) map[int]bool {
	u := map[int]bool{g.DateColumn: true}
	for _, c := range []*int{g.AmountColumn, g.DebitColumn, g.CreditColumn, g.BalanceColumn, g.CardColumn, g.CurrencyColumn} {
		if c != nil {
			u[*c] = true
		}
	}
	return u
}

// pickDescription takes the unused column with the longest text on average.
func pickDescription(g *Profile, body [][]string, cols int) int {
	u := used(g)
	best, bestLen := -1, -1.0
	for c := range cols {
		if u[c] || isNumericColumn(body, c) {
			continue
		}
		total := 0
		for _, r := range body {
			if c < len(r) {
				total += len(r[c])
			}
		}
		if avg := float64(total) / float64(max(len(body), 1)); avg > bestLen {
			best, bestLen = c, avg
		}
	}
	if best < 0 {
		for c := range cols {
			if !u[c] {
				return c
			}
		}
		return 0
	}
	return best
}

func firstNumericColumn(g *Profile, body [][]string, cols int) int {
	u := used(g)
	for c := range cols {
		if !u[c] && c != g.DescriptionColumn && isNumericColumn(body, c) {
			return c
		}
	}
	return -1
}
