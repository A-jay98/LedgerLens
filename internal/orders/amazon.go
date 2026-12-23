package orders

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// AmazonExport reads the order history of Amazon's "Request My Data" export
// (the Retail.OrderHistory CSV). Its layout was not verified against a real
// file, so every column is found by its header name and a file without the
// required ones is refused with the list of what is missing. Each line is one
// item; "Total Owed" is the line's total with tax and its share of shipping.
type AmazonExport struct{}

// ID implements Importer.
func (AmazonExport) ID() string { return OrderSourceAmazon }

var amazonRequired = []string{"Order ID", "Order Date", "Product Name", "Total Owed"}

// maxImportRows bounds one file so a mistaken upload cannot fill the database.
const maxImportRows = 200000

// Parse implements Importer.
func (AmazonExport) Parse(r io.Reader) (Parsed, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxImportBytes+1))
	if err != nil {
		return Parsed{}, err
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	cr := csv.NewReader(bytes.NewReader(raw))
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if errors.Is(err, io.EOF) {
		return Parsed{}, &MissingColumnsError{Missing: amazonRequired}
	} else if err != nil {
		return Parsed{}, fmt.Errorf("orders: reading the header: %w", err)
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	var missing []string
	for _, h := range amazonRequired {
		if _, ok := col[strings.ToLower(h)]; !ok {
			missing = append(missing, h)
		}
	}
	if len(missing) > 0 {
		return Parsed{}, &MissingColumnsError{Missing: missing}
	}
	get := func(rec []string, name string) string {
		i, ok := col[strings.ToLower(name)]
		if !ok || i >= len(rec) {
			return ""
		}
		return clean(rec[i])
	}

	var out Parsed
	byRef := map[string]int{} // merchant + ref -> index in out.Orders
	for n := 0; ; n++ {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			out.SkippedRows++
			continue
		}
		if n >= maxImportRows {
			return Parsed{}, errors.New("orders: the file has too many rows")
		}
		ref := get(rec, "Order ID")
		day, okDay := parseDay(get(rec, "Order Date"))
		total, okTotal := parseMoney(get(rec, "Total Owed"))
		name := get(rec, "Product Name")
		cur := strings.ToUpper(get(rec, "Currency"))
		if ref == "" || !okDay || !okTotal || total <= 0 || (cur != "" && cur != "CAD") ||
			strings.Contains(strings.ToLower(get(rec, "Order Status")), "cancel") {
			out.SkippedRows++
			continue
		}
		if name == "" {
			name = "Item"
		}
		qty := 1
		if q, err := strconv.Atoi(get(rec, "Quantity")); err == nil && q > 0 {
			qty = q
		}
		merchant := get(rec, "Website")
		if merchant == "" {
			merchant = "Amazon"
		}
		item := ParsedItem{Name: truncate(name, 300), Quantity: qty, TotalCents: total}
		if sd, ok := parseDay(get(rec, "Ship Date")); ok {
			item.ShippedOn = &sd
			item.Shipment = sd.Format("2006-01-02")
			if tr := get(rec, "Carrier Name & Tracking Number"); tr != "" && !strings.EqualFold(tr, "not available") {
				item.Shipment += " " + truncate(tr, 60)
			}
		}
		key := merchant + "\x00" + ref
		i, ok := byRef[key]
		if !ok {
			i = len(out.Orders)
			byRef[key] = i
			out.Orders = append(out.Orders, ParsedOrder{
				Source: OrderSourceAmazon, Merchant: merchant, Ref: ref, OrderedOn: day,
				PaymentHint: truncate(get(rec, "Payment Instrument Type"), 80),
			})
		}
		out.Orders[i].Items = append(out.Orders[i].Items, item)
	}
	return out, nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// parseMoney reads "12.34", "$1,234.56" or "1234" as cents, without floats.
func parseMoney(s string) (int64, bool) {
	s = strings.TrimSpace(strings.NewReplacer("$", "", ",", "", "CAD", "", "\u00a0", " ").Replace(s))
	if s == "" {
		return 0, false
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 2 {
		if strings.Trim(frac[2:], "0") != "" {
			return 0, false
		}
		frac = frac[:2]
	}
	frac += strings.Repeat("0", 2-len(frac))
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 || w > 1<<40 {
		return 0, false
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, false
	}
	v := w*100 + f
	if neg {
		v = -v
	}
	return v, true
}

var dayLayouts = []string{time.RFC3339, "2006-01-02T15:04:05Z0700", "2006-01-02 15:04:05", "2006-01-02", "2006/01/02", "01/02/2006", "1/2/2006", "02-Jan-2006"}

// parseDay reads a date, keeping the calendar day as written.
func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, l := range dayLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

// clean trims a field and turns control characters (newlines and tabs
// included) into spaces, so file text is safe to store and show.
func clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)), " ")
}
