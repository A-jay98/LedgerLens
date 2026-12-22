package csvfile

import (
	"strings"
	"time"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

// Layout is a date format a person can pick, as a Go layout. The layouts use
// unpadded fields ("1", "2"), which Go reads with or without a leading zero.
type Layout struct {
	Go    string // Go reference layout, stored in the profile
	Label string // how a person reads it
	Order string // "ymd", "dmy" or "mdy": what makes two layouts ambiguous
}

// Layouts lists the formats offered, most common first.
var Layouts = []Layout{
	{"2006-1-2", "YYYY-MM-DD", "ymd"},
	{"2/1/2006", "DD/MM/YYYY", "dmy"},
	{"1/2/2006", "MM/DD/YYYY", "mdy"},
	{"2006/1/2", "YYYY/MM/DD", "ymd"},
	{"2-1-2006", "DD-MM-YYYY", "dmy"},
	{"1-2-2006", "MM-DD-YYYY", "mdy"},
	{"2.1.2006", "DD.MM.YYYY", "dmy"},
	{"2/1/06", "DD/MM/YY", "dmy"},
	{"1/2/06", "MM/DD/YY", "mdy"},
	{"2-Jan-2006", "DD-Mon-YYYY", "dmy"},
	{"2 Jan 2006", "DD Mon YYYY", "dmy"},
	{"Jan 2, 2006", "Mon DD, YYYY", "mdy"},
	{"20060102", "YYYYMMDD", "ymd"},
}

func describeLayout(goLayout string) string {
	for _, l := range Layouts {
		if l.Go == goLayout {
			return l.Label
		}
	}
	return "the chosen date format"
}

// validLayout: formatting a known date and reading it back must give that date
// (a layout of only literals would read as year 0).
func validLayout(l string) bool {
	if l == "" || len(l) > 40 {
		return false
	}
	ref := time.Date(2006, 1, 2, 0, 0, 0, 0, time.UTC)
	t, err := time.Parse(l, ref.Format(l))
	return err == nil && t.Year() == 2006 && t.Month() == 1 && t.Day() == 2
}

// parseDate reads s with a layout, ignoring a trailing time of day.
func parseDate(layout, s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	t, err := time.Parse(layout, s)
	if err != nil {
		i := strings.IndexAny(s, " T")
		if i <= 0 || !strings.Contains(s[i:], ":") {
			return time.Time{}, err
		}
		if t, err = time.Parse(layout, s[:i]); err != nil {
			return time.Time{}, err
		}
	}
	if t.Year() < 1970 || t.Year() > 2100 {
		return time.Time{}, errBadYear
	}
	return statement.Day(t.Year(), t.Month(), t.Day()), nil
}

type dateErr string

func (e dateErr) Error() string { return string(e) }

const errBadYear = dateErr("year out of range")

// dateFormats returns the layouts that read every non-blank sample.
func dateFormats(samples []string) []string {
	var out []string
	found := false
	for _, s := range samples {
		if strings.TrimSpace(s) != "" {
			found = true
		}
	}
	if !found {
		return nil
	}
	for _, l := range Layouts {
		ok := true
		for _, s := range samples {
			if strings.TrimSpace(s) == "" {
				continue
			}
			if _, err := parseDate(l.Go, s); err != nil {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, l.Go)
		}
	}
	return out
}
