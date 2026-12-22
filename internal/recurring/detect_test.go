package recurring

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func hits(cents int64, dates ...string) []hit {
	out := make([]hit, len(dates))
	for i, s := range dates {
		out[i] = hit{ID: uuid.New(), On: d(s), Cents: cents}
	}
	return out
}

func TestDetectCadences(t *testing.T) {
	cases := []struct {
		name    string
		cadence string
		dates   []string
		next    string
	}{
		{"weekly", Weekly, []string{"2025-03-03", "2025-03-10", "2025-03-17", "2025-03-24", "2025-03-31"}, "2025-04-07"},
		{"weekly with a day of slip", Weekly, []string{"2025-03-03", "2025-03-10", "2025-03-18", "2025-03-24"}, "2025-03-31"},
		{"biweekly", Biweekly, []string{"2025-01-03", "2025-01-17", "2025-01-31", "2025-02-14"}, "2025-02-28"},
		{"monthly", Monthly, []string{"2025-01-15", "2025-02-15", "2025-03-14", "2025-04-16"}, "2025-05-15"},
		{"monthly at month end", Monthly, []string{"2025-01-31", "2025-02-28", "2025-03-31", "2025-04-30", "2025-05-31"}, "2025-06-30"},
		{"monthly across a leap February", Monthly, []string{"2024-01-30", "2024-02-29", "2024-03-30"}, "2024-04-30"},
		{"quarterly", Quarterly, []string{"2024-06-10", "2024-09-10", "2024-12-10"}, "2025-03-10"},
		{"yearly needs only two", Yearly, []string{"2023-11-02", "2024-11-02"}, "2025-11-02"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := detect(hits(-1500, c.dates...), false)
			if len(got) != 1 || got[0].Cadence != c.cadence || len(got[0].Hits) != len(c.dates) {
				t.Fatalf("found %+v", got)
			}
			if n := summarise(got[0]).NextOn.Format("2006-01-02"); n != c.next {
				t.Fatalf("next = %s, want %s", n, c.next)
			}
		})
	}
}

func TestDetectNeedsEnoughHits(t *testing.T) {
	if got := detect(hits(-1500, "2025-01-15", "2025-02-15"), false); len(got) != 0 {
		t.Fatalf("two monthly hits are not a series: %+v", got)
	}
	if got := detect(hits(-1500, "2025-01-15"), false); len(got) != 0 {
		t.Fatalf("one hit is not a series: %+v", got)
	}
}

func TestDetectIgnoresGroceries(t *testing.T) {
	// A supermarket: irregular days, amounts all over the place.
	var h []hit
	for i, s := range []string{"2025-01-02", "2025-01-05", "2025-01-11", "2025-01-12", "2025-01-19", "2025-01-27", "2025-02-01", "2025-02-04", "2025-02-13", "2025-02-20"} {
		h = append(h, hit{ID: uuid.New(), On: d(s), Cents: -int64(3000 + (i*2371)%9000)})
	}
	if got := detect(h, false); len(got) != 0 {
		t.Fatalf("groceries detected as recurring: %+v", got)
	}
}

func TestDetectSkipsAnExtraCharge(t *testing.T) {
	h := hits(-999, "2025-01-10", "2025-02-10", "2025-02-24", "2025-03-10", "2025-04-10")
	got := detect(h, false)
	if len(got) != 1 || len(got[0].Hits) != 4 {
		t.Fatalf("found %+v", got)
	}
	for _, x := range got[0].Hits {
		if x.ID == h[2].ID {
			t.Fatal("the off-cycle charge joined the series")
		}
	}
}

func TestDetectAmountTolerance(t *testing.T) {
	h := []hit{
		{uuid.New(), d("2025-01-05"), -1000},
		{uuid.New(), d("2025-02-05"), -1100},
		{uuid.New(), d("2025-03-05"), -1049},
		{uuid.New(), d("2025-04-05"), -4000}, // far outside 15 %: not part of it
	}
	got := detect(h, false)
	if len(got) != 1 || len(got[0].Hits) != 3 {
		t.Fatalf("found %+v", got)
	}
}

func TestDetectTwoSeriesAtOneMerchant(t *testing.T) {
	h := append(hits(-1000, "2025-01-05", "2025-02-05", "2025-03-05", "2025-04-05"),
		hits(-5000, "2025-01-20", "2025-02-20", "2025-03-20", "2025-04-20")...)
	got := detect(h, false)
	if len(got) != 2 {
		t.Fatalf("found %+v", got)
	}
	for _, f := range got {
		if f.Cadence != Monthly || len(f.Hits) != 4 {
			t.Fatalf("series %+v", f)
		}
	}
}

func TestDetectTwoSeriesSameAmount(t *testing.T) {
	// Two profiles on one service: same amount, different days.
	h := append(hits(-1000, "2025-01-05", "2025-02-05", "2025-03-05"), hits(-1000, "2025-01-25", "2025-02-25", "2025-03-25")...)
	if got := detect(h, false); len(got) != 2 {
		t.Fatalf("found %+v", got)
	}
}

func TestDetectFlexibleAmounts(t *testing.T) {
	var h []hit
	for i, c := range []int64{-8000, -12500, -6000, -15000} {
		h = append(h, hit{ID: uuid.New(), On: d("2025-01-12").AddDate(0, i, 0), Cents: c})
	}
	if got := detect(h, false); len(got) != 0 {
		t.Fatalf("a varying amount is not a series unless flexible: %+v", got)
	}
	got := detect(h, true)
	if len(got) != 1 || got[0].Cadence != Monthly || len(got[0].Hits) != 4 {
		t.Fatalf("flexible: %+v", got)
	}
	s := summarise(got[0])
	if s.Min != -15000 || s.Max != -6000 || s.Last != -15000 {
		t.Fatalf("summary %+v", s)
	}
}

func TestSummarisePriceChange(t *testing.T) {
	h := hits(-1549, "2025-01-05", "2025-02-05", "2025-03-05")
	h = append(h, hit{uuid.New(), d("2025-04-05"), -1699}, hit{uuid.New(), d("2025-05-05"), -1699})
	got := detect(h, false)
	if len(got) != 1 {
		t.Fatalf("found %+v", got)
	}
	s := summarise(got[0])
	if s.Previous == nil || *s.Previous != -1549 || s.ChangedOn == nil || s.ChangedOn.Format("2006-01-02") != "2025-04-05" || s.Last != -1699 {
		t.Fatalf("summary %+v", s)
	}
	// 1 % is not a price change.
	got = detect(hits(-10000, "2025-01-05", "2025-02-05", "2025-03-05"), false)
	if s := summarise(got[0]); s.Previous != nil {
		t.Fatalf("no change expected: %+v", s)
	}
	got = detect(append(hits(-10000, "2025-01-05", "2025-02-05"), hit{uuid.New(), d("2025-03-05"), -10100}), false)
	if s := summarise(got[0]); s.Previous != nil {
		t.Fatalf("1%% is not a change: %+v", s)
	}
}

func TestMissedCycles(t *testing.T) {
	always := func(time.Time) bool { return true }
	m := specOf(Monthly)
	today := d("2025-07-20")
	// Due 1 Jul: grace to 6 Jul, passed. Due 1 Aug is in the future.
	if n := missedCycles(m, d("2025-07-01"), 1, today, always); n != 1 {
		t.Fatalf("missed = %d", n)
	}
	// Due 1 Jun and 1 Jul.
	if n := missedCycles(m, d("2025-06-01"), 1, today, always); n != 2 {
		t.Fatalf("missed = %d", n)
	}
	// Three days late is within the grace.
	if n := missedCycles(m, d("2025-07-17"), 17, today, always); n != 0 {
		t.Fatalf("missed = %d", n)
	}
	// A statement that stops before the date proves nothing.
	if n := missedCycles(m, d("2025-07-01"), 1, today, func(x time.Time) bool { return x.Before(d("2025-07-05")) }); n != 0 {
		t.Fatalf("uncovered missed = %d", n)
	}
}

func TestMonthlyEquivalent(t *testing.T) {
	for _, c := range []struct {
		cadence string
		in, out int64
	}{{Monthly, 1000, 1000}, {Weekly, 1200, 5200}, {Biweekly, 1200, 2600}, {Quarterly, 3000, 1000}, {Yearly, 12000, 1000}, {Yearly, 12006, 1001}} {
		if got := monthly(c.cadence, c.in); got != c.out {
			t.Errorf("%s %d = %d, want %d", c.cadence, c.in, got, c.out)
		}
	}
}

func TestDetectBridgesOneMissedCycle(t *testing.T) {
	// Lapsed in July, back in August: still one series.
	got := detect(hits(-9000, "2025-01-01", "2025-02-01", "2025-03-01", "2025-04-01", "2025-05-01", "2025-06-01", "2025-08-01"), false)
	if len(got) != 1 || len(got[0].Hits) != 7 {
		t.Fatalf("found %+v", got)
	}
	// Two cycles lost in a row end it.
	got = detect(hits(-9000, "2025-01-01", "2025-02-01", "2025-03-01", "2025-06-01"), false)
	if len(got) != 1 || len(got[0].Hits) != 3 {
		t.Fatalf("found %+v", got)
	}
	// A bridge needs an established series: two charges and a gap are not one.
	if got := detect(hits(-9000, "2025-01-01", "2025-02-01", "2025-04-01"), false); len(got) != 0 {
		t.Fatalf("found %+v", got)
	}
}

func TestDetectIgnoresFrequentSameAmountCharges(t *testing.T) {
	var dates []string
	for day := d("2025-01-01"); day.Before(d("2025-10-01")); day = day.AddDate(0, 0, 1) {
		dates = append(dates, day.Format("2006-01-02"))
	}
	if got := detect(hits(-500, dates...), false); len(got) != 0 {
		t.Fatalf("a daily charge is not a series: %d found", len(got))
	}
	// A weekly habit with extra visits between is not one either.
	h := hits(-500, "2025-01-06", "2025-01-08", "2025-01-10", "2025-01-13", "2025-01-15", "2025-01-17", "2025-01-20", "2025-01-22", "2025-01-24")
	if got := detect(h, false); len(got) != 0 {
		t.Fatalf("found %+v", got)
	}
}
