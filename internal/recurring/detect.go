package recurring

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/insights"
)

// Detection rules; docs/recurring.md explains each one.
const (
	// LookbackMonths is how far back detection reads.
	LookbackMonths = 13
	// AmountTolerancePct is how far an amount may be from its cluster's median.
	AmountTolerancePct = 15
	// PriceChangePct is the smallest change between two charges that counts as a price change.
	PriceChangePct = 2
	// PriceChangeRecentDays is how long a price change is reported as recent.
	PriceChangeRecentDays = 180
	// EndedAfterMissed is how many missed cycles end a series.
	EndedAfterMissed = 2
	// NewMaxOccurrences: a series with this many charges or fewer was first seen within two cycles.
	NewMaxOccurrences = 3
	// MinChainSharePct is the least share of a merchant's charges a series must hold over its span.
	MinChainSharePct = 50
	// HistoryMax is how many past amounts a series reports.
	HistoryMax = 12
	// maxSeriesPerGroup bounds the series found for one merchant and account.
	maxSeriesPerGroup = 4
)

// Cadence names, as in the API.
const (
	Weekly    = "weekly"
	Biweekly  = "biweekly"
	Monthly   = "monthly"
	Quarterly = "quarterly"
	Yearly    = "yearly"
)

// Kinds, as in the API.
const (
	KindBill         = "bill"
	KindSubscription = "subscription"
	KindIncome       = "income"
)

type cadenceSpec struct {
	name   string
	days   int // fixed length in days, when not calendar based
	months int // calendar months otherwise
	tol    int // days a hit may be from its expected date
	min    int // hits needed
}

// Ordered shortest first: on a tie the shorter cadence wins.
var cadences = []cadenceSpec{
	{Weekly, 7, 0, 1, 3},
	{Biweekly, 14, 0, 2, 3},
	{Monthly, 0, 1, 3, 3},
	{Quarterly, 0, 3, 3, 3},
	{Yearly, 0, 12, 3, 2},
}

func specOf(name string) cadenceSpec {
	for _, c := range cadences {
		if c.name == name {
			return c
		}
	}
	return cadences[2]
}

// step moves a date n cycles on. Calendar cadences keep the anchor day of the
// month, clamped to the month's end (31 Jan + 1 month = 28 Feb).
func (c cadenceSpec) step(t time.Time, anchor, n int) time.Time {
	if c.days > 0 {
		return t.AddDate(0, 0, c.days*n)
	}
	first := time.Date(t.Year(), t.Month()+time.Month(c.months*n), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(anchor, last)-1)
}

// hit is one candidate transaction; cents are signed.
type hit struct {
	ID    uuid.UUID
	On    time.Time
	Cents int64
}

// Found is a series the detector has recognised.
type Found struct {
	Cadence string
	Hits    []hit // oldest first
	// Anchor is the usual day of the month for calendar cadences.
	Anchor int
}

func dayDiff(a, b time.Time) int {
	d := int(a.Sub(b).Hours() / 24)
	if d < 0 {
		return -d
	}
	return d
}

// chainFrom builds the longest run of hits one cycle apart, starting at hits[i],
// skipping hits that do not fall on a cycle (an extra charge, a duplicate). Once
// three charges are in, one missed cycle may be bridged, so a series that lapsed
// and came back is still one series; two missed cycles in a row end the chain.
func chainFrom(hits []hit, i int, c cadenceSpec, flexible bool) []int {
	chain := []int{i}
	next := func(last hit, cycles int) int {
		exp := c.step(last.On, last.On.Day(), cycles)
		best, bestDiff := -1, 1<<30
		for k := chain[len(chain)-1] + 1; k < len(hits); k++ {
			if hits[k].On.After(exp.AddDate(0, 0, c.tol)) {
				break
			}
			if !flexible && !similar(last.Cents, hits[k].Cents) {
				continue
			}
			if d := dayDiff(hits[k].On, exp); d <= c.tol && d < bestDiff {
				best, bestDiff = k, d
			}
		}
		return best
	}
	bridged := false
	for {
		last := hits[chain[len(chain)-1]]
		k := next(last, 1)
		if k < 0 && len(chain) >= 3 && !bridged && c.months < 12 {
			k = next(last, 2)
			bridged = k >= 0
		} else {
			bridged = false
		}
		if k < 0 {
			return chain
		}
		chain = append(chain, k)
	}
}

// dense reports whether the chain is at least MinChainSharePct of the merchant's
// charges between its first and last date: a merchant charged far more often
// than the cadence (a daily coffee, a transit fare) is not a bill.
func dense(hits []hit, chain []int) bool {
	from, to := hits[chain[0]].On, hits[chain[len(chain)-1]].On
	n := 0
	for _, h := range hits {
		if !h.On.Before(from) && !h.On.After(to) {
			n++
		}
	}
	return len(chain)*100 >= n*MinChainSharePct
}

// bestChain finds the longest chain over every cadence and start. Ties go to
// the later chain, then to the shorter cadence.
func bestChain(hits []hit, flexible bool) (cadenceSpec, []int, bool) {
	var bestSpec cadenceSpec
	var best []int
	for _, c := range cadences {
		for i := range hits {
			ch := chainFrom(hits, i, c, flexible)
			if len(ch) < c.min || !dense(hits, ch) {
				continue
			}
			switch {
			case len(ch) > len(best):
			case len(ch) == len(best) && best != nil && hits[ch[len(ch)-1]].On.After(hits[best[len(best)-1]].On):
			default:
				continue
			}
			bestSpec, best = c, ch
		}
	}
	return bestSpec, best, best != nil
}

// similar reports whether two amounts are within AmountTolerancePct of each
// other (measured from the earlier one), the same sign assumed.
func similar(prev, next int64) bool {
	return abs(abs(next)-abs(prev))*100 <= abs(prev)*AmountTolerancePct
}

// detect finds the series in one merchant's hits on one account. Each charge
// must be within 15 % of the one before it in its series, so a merchant that
// charges two different amounts yields two series. When flexible is set amounts
// may vary freely (a utility bill): only the dates must be regular.
func detect(hits []hit, flexible bool) []Found {
	var found []Found
	rest := slices.Clone(hits)
	slices.SortStableFunc(rest, func(a, b hit) int {
		if c := a.On.Compare(b.On); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	for range maxSeriesPerGroup {
		spec, idx, ok := bestChain(rest, flexible)
		if !ok {
			break
		}
		f := Found{Cadence: spec.name}
		used := map[int]bool{}
		var days []int
		for _, i := range idx {
			f.Hits = append(f.Hits, rest[i])
			days = append(days, rest[i].On.Day())
			used[i] = true
		}
		slices.Sort(days)
		f.Anchor = days[len(days)/2]
		found = append(found, f)
		next := rest[:0:0]
		for i, h := range rest {
			if !used[i] {
				next = append(next, h)
			}
		}
		rest = next
	}
	return found
}

// Summary is what a found series stores.
type Summary struct {
	Last, Min, Max int64 // signed
	Previous       *int64
	ChangedOn      *time.Time
	First, LastOn  time.Time
	NextOn         time.Time
	Occurrences    int
}

func summarise(f Found) Summary {
	h := f.Hits
	s := Summary{
		Last: h[len(h)-1].Cents, Min: h[0].Cents, Max: h[0].Cents,
		First: h[0].On, LastOn: h[len(h)-1].On, Occurrences: len(h),
	}
	for _, x := range h {
		s.Min, s.Max = min(s.Min, x.Cents), max(s.Max, x.Cents)
	}
	for i := len(h) - 1; i > 0; i-- {
		a, b := abs(h[i].Cents), abs(h[i-1].Cents)
		if abs(a-b)*100 > b*PriceChangePct {
			prev, on := h[i-1].Cents, h[i].On
			s.Previous, s.ChangedOn = &prev, &on
			break
		}
	}
	s.NextOn = specOf(f.Cadence).step(s.LastOn, f.Anchor, 1)
	return s
}

// missedCycles counts the cycles, from nextOn on, whose date plus the grace has
// passed while the account's statements cover that day.
func missedCycles(c cadenceSpec, nextOn time.Time, anchor int, today time.Time, covered func(time.Time) bool) int {
	n := 0
	for d := nextOn; n < 100; n++ {
		due := d.AddDate(0, 0, insights.MissedGraceDays)
		if !due.Before(today) || !covered(due) {
			break
		}
		d = c.step(d, anchor, 1)
	}
	return n
}

// monthly converts a per-cycle magnitude to a monthly one, rounded half up.
func monthly(cadence string, cents int64) int64 {
	num, den := int64(1), int64(1)
	switch cadence {
	case Weekly:
		num, den = 52, 12
	case Biweekly:
		num, den = 26, 12
	case Quarterly:
		den = 3
	case Yearly:
		den = 12
	}
	return (cents*num*2 + den) / (den * 2)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
