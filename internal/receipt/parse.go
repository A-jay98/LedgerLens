// Package receipt reads store receipts: a photo, scan or PDF becomes lines, the
// lines become items with prices, and the items are checked against the
// receipt's own subtotal, tax and total. It knows nothing about the household;
// internal/orders stores the result. Everything runs on this server.
package receipt

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Line is one line of text as read. Top and Bottom place it on the page, as
// fractions of its height; both are zero when the text had no picture.
type Line struct {
	Text        string
	Top, Bottom float64
}

// Item is one thing bought. Amounts are cents; Price is the printed line price
// (quantity included) and Discount what later lines took off it.
type Item struct {
	Code     string // the shop's item number, digits only; may be empty
	Name     string
	Quantity int
	Price    int64 // negative for something returned
	Discount int64
	TaxCode  string // as printed: "G", "GP", "H"; empty means untaxed
	// Unsure marks a line whose price readings disagree or fail the
	// quantity check: a person should look at it.
	Unsure      bool
	Top, Bottom float64
}

// Net is what the item cost before tax.
func (i Item) Net() int64 { return i.Price - i.Discount }

// Receipt is what was read. Amounts are positive for a refund receipt too.
type Receipt struct {
	Merchant string
	Date     time.Time // zero when not found
	Items    []Item
	Subtotal int64
	Tax      int64
	Total    int64
	// TaxByCode is the tax charged under each one-letter code, when printed.
	TaxByCode map[string]int64
	Refund    bool
	// HasSubtotal and HasTotal say whether those lines were found.
	HasSubtotal, HasTotal bool
	hasTax                bool
}

// Sum is what the items add up to before tax.
func (r Receipt) Sum() int64 {
	var s int64
	for _, i := range r.Items {
		s += i.Net()
	}
	return s
}

// Off is how far the items and tax are from the total: zero when the receipt adds up.
func (r Receipt) Off() int64 { return r.Total - r.Tax - r.Sum() }

// Balanced reports whether everything printed agrees, to the cent.
func (r Receipt) Balanced() bool {
	return r.HasTotal && len(r.Items) > 0 && r.Total > 0 && r.Off() == 0 &&
		(!r.HasSubtotal || r.Subtotal == r.Sum())
}

var (
	// "REFUND", "** REFUND **", "REFUND RECEIPT": the word with next to nothing around it.
	refundHead = regexp.MustCompile(`(?i)^\W*(?:(?:customer|merchandise|sale|item|store|card)\s+)?(?:refund|return)(?:\s+(?:receipt|slip|transaction))?\W*$`)
	// A price at the end of a line, with the minus either side and tax letters after it.
	priceEnd = regexp.MustCompile(`(^|\s)([-~]?)\s?\$?\s?(\d{1,3}(?:,\d{3})+|\d{1,5})\s?[.,]\s?(\d{2})[\s.]?([-~—–]?)[\s.‘'’]?([A-Za-z*]{0,2})\W{0,4}$`)
	noPoint  = regexp.MustCompile(`^(.*\S)\s+(\d{1,4})\s?(\d{2})(-?\s?[A-Za-z]{0,2})\W{0,3}$`)
	// "3 @ 12.99", possibly with the extended price after it.
	quantity = regexp.MustCompile(`(?i)(?:^|\s)(\d{1,3})\s*(?:@|©|®|x\s|at\s)\s*\$?(\d{1,5})\s?[.,]\s?(\d{2})`)
	leadCode = regexp.MustCompile(`^\W{0,3}(?:E\s+)?(\d{3,14})\s+(\S.*)$`)
	// A saving on an item: "TPD/1234567" (Costco) or "/1234567".
	discountOf = regexp.MustCompile(`(?:^|\s)\S{0,4}\s?/\s?(\d{4,8})`)
	discountWd = regexp.MustCompile(`(?i)\b(TPD|SAVINGS?|DISCOUNT|COUPON|REBATE|PROMO|YOU SAVED?)\b`)
	totalWords = regexp.MustCompile(`(?i)\b(NUMBER|ITEMS?|SAVINGS|SAVED|COUNT|POINTS|TAX)\b`)
	taxLegend  = regexp.MustCompile(`(?i)^\W*(?:([A-Z])\W\s?)?\s*(GST|HST|PST|QST|TVQ|TPS|RST|TVH|TVP|G\.S\.T|H\.S\.T|P\.S\.T)\b`)
	isoDate    = regexp.MustCompile(`\b(20\d\d)[-/.](\d{1,2})[-/.](\d{1,2})\b`)
	usDate     = regexp.MustCompile(`\b(\d{1,2})[-/](\d{1,2})[-/](20\d\d|\d\d)\b`)
	wordDate   = regexp.MustCompile(`(?i)\b(JAN|FEB|MAR|APR|MAY|JUN|JUL|AUG|SEP|OCT|NOV|DEC)[A-Z]*\.?\s+(\d{1,2}),?\s+(20\d\d)\b`)
)

// amount reads a price at the end of s: its value, tax letters and what stands before it.
func amount(s string) (cents int64, code, before string, ok bool) {
	m := priceEnd.FindStringSubmatchIndex(s)
	if m == nil {
		// Letters read inside the number: "1O.99", "l2.49".
		if t := fixDigits(s); t != s {
			m, s = priceEnd.FindStringSubmatchIndex(t), t
		}
		if m == nil {
			return 0, "", s, false
		}
	}
	g := func(i int) string { return s[m[2*i]:m[2*i+1]] }
	d, _ := strconv.ParseInt(strings.ReplaceAll(g(3), ",", ""), 10, 64)
	c, _ := strconv.ParseInt(g(4), 10, 64)
	cents = d*100 + c
	if g(2) != "" || g(5) != "" {
		cents = -cents
	}
	return cents, taxLetters(g(6)), strings.TrimSpace(s[:m[0]]), true
}

// taxLetters cleans the letters after a price: a poor photo turns GP into Gp, CP or oP.
func taxLetters(s string) string {
	s = strings.ToUpper(strings.Trim(s, "*"))
	switch s {
	case "GR", "CP", "GF", "GB", "OP", "GZ", "QP", "PG":
		return "GP"
	case "C", "Q", "O":
		return "G"
	}
	return s
}

var digitLike = strings.NewReplacer("O", "0", "o", "0", "l", "1", "I", "1", "S", "5", "B", "8", "|", "1")

// fixDigits repairs the last price-shaped word of a line.
func fixDigits(s string) string {
	f := strings.Fields(s)
	for i := len(f) - 1; i >= 0 && i >= len(f)-2; i-- {
		if !strings.ContainsAny(f[i], ".,") || !strings.ContainsAny(f[i], "0123456789") {
			continue
		}
		at := strings.LastIndex(s, f[i])
		return s[:at] + digitLike.Replace(f[i]) + s[at+len(f[i]):]
	}
	return s
}

// letters is s reduced to upper-case letters, with digits read as the letters they resemble.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case '0':
			return 'O'
		case '1', '|', '!':
			return 'I'
		case '5', '$':
			return 'S'
		case '8':
			return 'B'
		}
		if r = unicode.ToUpper(r); r >= 'A' && r <= 'Z' {
			return r
		}
		return -1
	}, s)
}

// near reports whether a and b differ by at most n edits.
func near(a, b string, n int) bool {
	if len(a)-len(b) > n || len(b)-len(a) > n {
		return false
	}
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := range len(a) {
		cur := make([]int, len(b)+1)
		cur[0] = i + 1
		for j := range len(b) {
			c := prev[j]
			if a[i] != b[j] {
				c++
			}
			cur[j+1] = min(c, prev[j+1]+1, cur[j]+1)
		}
		prev = cur
	}
	return prev[len(b)] <= n
}

type role int

const (
	other role = iota
	subtotal
	tax
	total
	tender
)

// roleOf says what a priced line of the summary is, from the words before the price.
func roleOf(before string) role {
	l := letters(before)
	switch {
	case near(l, "SUBTOTAL", 2):
		return subtotal
	case totalWords.MatchString(before) && strings.Contains(l, "TOTAL") && !strings.Contains(l, "TAX"):
		return other // "TOTAL NUMBER OF ITEMS", "TOTAL SAVINGS"
	case l == "TAX", near(l, "TOTALTAX", 1), near(l, "SALESTAX", 1), l == "TAXES":
		return tax
	case near(l, "TOTAL", 1), near(l, "GRANDTOTAL", 2), near(l, "BALANCEDUE", 2), near(l, "AMOUNTDUE", 2), near(l, "TOTALDUE", 1):
		return total
	}
	for _, w := range []string{"MASTERCARD", "VISA", "AMEX", "INTERAC", "DEBIT", "AMOUNT", "CREDIT", "PURCHASE", "COSTCOVISA"} {
		if near(l, w, len(w)/5) {
			return tender
		}
	}
	return other
}

// Parse reads the lines of a receipt.
func Parse(lines []Line) Receipt {
	r := Receipt{TaxByCode: map[string]int64{}}
	var pendQty int
	var pendUnit int64
	var pendName string // a name whose price is on the next line
	var pendCode string
	var tenders []int64
	done := false                               // past the last item
	heading, plus, minus := false, false, false // what says whether money was paid or came back
	for n, ln := range lines {
		s := strings.TrimSpace(ln.Text)
		if s == "" {
			continue
		}
		if r.Date.IsZero() {
			r.Date = findDate(s)
		}
		// A heading says it is a refund. Below the items the word is about the shop's rules.
		if n > 0 && !done && len(r.Items) == 0 && refundHead.MatchString(s) {
			heading = true
		}
		cents, code, before, priced := amount(s)
		bare := false // the decimal point was not read
		if !priced && !done && leadCode.MatchString(s) {
			if m := noPoint.FindStringSubmatch(s); m != nil {
				if cents, code, before, priced = amount(m[1] + " " + m[2] + "." + m[3] + m[4]); priced {
					bare = true
				}
			}
		}
		if priced {
			// Tax lines by name: "(G)GST 5%  7.12".
			if m := taxLegend.FindStringSubmatch(before); m != nil {
				key := strings.ToUpper(m[1])
				if key == "" {
					key = strings.ToUpper(m[2][:1])
				}
				r.TaxByCode[key] = abs(cents)
				if len(r.Items) > 0 {
					done = true
				}
				continue
			}
			switch roleOf(before) {
			case subtotal:
				if !r.HasSubtotal {
					r.Subtotal, r.HasSubtotal = abs(cents), true
				}
				plus, minus = plus || cents > 0, minus || cents < 0
				done = true
				continue
			case tax:
				r.Tax, r.hasTax = abs(cents), true
				done = true
				continue
			case total:
				if !r.HasTotal {
					r.Total, r.HasTotal = abs(cents), true
				}
				minus = minus || cents < 0
				done = true
				continue
			case tender:
				tenders = append(tenders, abs(cents))
				continue
			}
		}
		if done {
			continue
		}

		if q := quantity.FindStringSubmatchIndex(s); q != nil {
			nq, _ := strconv.Atoi(s[q[2]:q[3]])
			d, _ := strconv.ParseInt(s[q[4]:q[5]], 10, 64)
			c, _ := strconv.ParseInt(s[q[6]:q[7]], 10, 64)
			rest := strings.TrimSpace(s[q[1]:])
			if ext, _, _, ok := amount(rest); ok && pendName != "" {
				// The name came first and this line has the money.
				it := Item{Code: pendCode, Name: pendName, Quantity: max(1, nq), Price: ext, Top: ln.Top, Bottom: ln.Bottom}
				it.TaxCode = taxCode(rest)
				it.Unsure = int64(nq)*(d*100+c) != ext
				r.Items = append(r.Items, it)
				pendName, pendCode = "", ""
				continue
			}
			if rest == "" || !hasLetters(rest) {
				pendQty, pendUnit = nq, d*100+c
				continue
			}
		}
		if !priced {
			pendName, pendCode = "", ""
			if c, name := split(s); hasLetters(name) && len(name) >= 3 {
				pendName, pendCode = name, c
			}
			continue
		}

		itemCode, name := split(before)
		ref := discountOf.FindStringSubmatch(before)
		if len(r.Items) > 0 && (ref != nil || cents < 0 && discountWd.MatchString(before)) {
			k := len(r.Items) - 1
			if ref != nil {
				for j := len(r.Items) - 1; j >= 0; j-- {
					if near(r.Items[j].Code, ref[1], 1) {
						k = j
						break
					}
				}
			}
			r.Items[k].Discount += abs(cents)
			// The minus is easily lost in a photo; without it the reading is a guess.
			r.Items[k].Unsure = r.Items[k].Unsure || cents > 0 || bare
			continue
		}
		if name == "" || !hasLetters(name) {
			if pendName == "" {
				if itemCode == "" {
					continue // a stray amount
				}
				name = "Item " + itemCode
			} else {
				name, itemCode = pendName, pendCode
			}
		}
		it := Item{Code: itemCode, Name: name, Quantity: 1, Price: cents, TaxCode: code, Unsure: bare, Top: ln.Top, Bottom: ln.Bottom}
		if pendQty > 0 {
			it.Quantity = pendQty
			it.Unsure = it.Unsure || int64(pendQty)*pendUnit != cents
		}
		pendQty, pendUnit, pendName, pendCode = 0, 0, "", ""
		r.Items = append(r.Items, it)
	}
	r.Refund = minus || heading && !plus
	r.Merchant = merchant(lines)
	r.settle(tenders)
	return r
}

// settle fills in a summary line that was not read from the ones that were.
func (r *Receipt) settle(tenders []int64) {
	if r.Refund {
		for i := range r.Items {
			r.Items[i].Price = abs(r.Items[i].Price)
		}
	}
	var legend int64
	for _, v := range r.TaxByCode {
		legend += v
	}
	if r.Tax == 0 && legend > 0 && (!r.HasSubtotal || !r.HasTotal || r.Total-r.Subtotal == legend) {
		r.Tax = legend
	}
	if d := r.Total - r.Subtotal; !r.hasTax && r.Tax == 0 && r.HasSubtotal && r.HasTotal && d > 0 && d*5 < r.Subtotal {
		r.Tax = d // the tax line was not read, but the two around it were
	}
	count := func(v int64) (n int) {
		for _, t := range tenders {
			if t == v {
				n++
			}
		}
		return n
	}
	// The card slip repeats the total: it settles a misread or missing one.
	for _, t := range tenders {
		if t > 0 && r.HasSubtotal && r.Subtotal+r.Tax == t || !r.HasTotal && count(t) > 1 {
			r.Total, r.HasTotal = t, true
			break
		}
	}
	if !r.HasTotal && r.HasSubtotal {
		r.Total, r.HasTotal = r.Subtotal+r.Tax, true
	}
	if r.HasTotal && r.HasSubtotal && r.Subtotal+r.Tax != r.Total {
		switch sum := r.Sum(); {
		case sum+r.Tax == r.Total: // the subtotal was misread
			r.Subtotal = sum
		case sum == r.Subtotal && r.Total > r.Subtotal && legend == r.Total-r.Subtotal: // the tax was
			r.Tax = legend
		}
	}
}

func taxCode(s string) string { _, c, _, _ := amount(s); return c }

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func hasLetters(s string) bool {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			if n++; n >= 2 {
				return true
			}
		}
	}
	return false
}

// split separates the shop's item number from the name.
func split(s string) (code, name string) {
	s = strings.TrimSpace(s)
	if m := leadCode.FindStringSubmatch(s); m != nil {
		code, s = m[1], m[2]
	} else if f := strings.Fields(s); len(f) == 1 && len(f[0]) >= 3 && strings.Trim(f[0], "0123456789") == "" {
		return f[0], ""
	}
	return code, strings.Trim(strings.Join(strings.Fields(s), " "), " .,:;-_|'\"*=~")
}

func findDate(s string) time.Time {
	mk := func(y, m, d int) time.Time {
		if y < 100 {
			y += 2000
		}
		t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
		if m < 1 || m > 12 || t.Day() != d {
			return time.Time{}
		}
		return t
	}
	at := func(s string) int { n, _ := strconv.Atoi(s); return n }
	if m := isoDate.FindStringSubmatch(s); m != nil {
		return mk(at(m[1]), at(m[2]), at(m[3]))
	}
	if m := wordDate.FindStringSubmatch(s); m != nil {
		if t, err := time.Parse("Jan", m[1][:1]+strings.ToLower(m[1][1:3])); err == nil {
			return mk(at(m[3]), int(t.Month()), at(m[2]))
		}
	}
	if m := usDate.FindStringSubmatch(s); m != nil {
		// Month first, as Canadian and US tills print it, unless that cannot be.
		if t := mk(at(m[3]), at(m[1]), at(m[2])); !t.IsZero() {
			return t
		}
		return mk(at(m[3]), at(m[2]), at(m[1]))
	}
	return time.Time{}
}

// shops are names worth recognising through a poor reading of the header, as
// the card charge writes them.
var shops = []string{
	"COSTCO", "WALMART", "SUPERSTORE", "SAFEWAY", "LOBLAWS", "NO FRILLS", "METRO", "SOBEYS", "SAVE ON FOODS",
	"CANADIAN TIRE", "SHOPPERS DRUG MART", "LONDON DRUGS", "HOME DEPOT", "IKEA", "WINNERS", "DOLLARAMA", "T&T", "FARM BOY",
	"FRESHCO", "FOOD BASICS", "WHOLE FOODS", "THRIFTY FOODS", "REAL CANADIAN", "LOWES", "RONA", "STAPLES", "BEST BUY",
}

func merchant(lines []Line) string {
	head := lines[:min(len(lines), 10)]
	for _, l := range head {
		t := letters(l.Text)
		for _, s := range shops {
			k := letters(s)
			if strings.Contains(t, k) || len(k) >= 6 && len(t) >= len(k) && near(t[:len(k)], k, 1) {
				return title(s)
			}
		}
	}
	for _, l := range head {
		if s := strings.Trim(strings.Join(strings.Fields(l.Text), " "), " .,:;-_|*=~"); len(letters(s)) >= 4 {
			if r := []rune(s); len(r) > 60 {
				s = string(r[:60])
			}
			return s
		}
	}
	return ""
}

func title(s string) string {
	b := []byte(strings.ToLower(s))
	for i := range b {
		if (i == 0 || b[i-1] == ' ' || b[i-1] == '&') && b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

// NameKey is an item name reduced to what a second reading of the same print
// gives again: letters only, with look-alike digits as letters.
func NameKey(name string) string { return letters(name) }
