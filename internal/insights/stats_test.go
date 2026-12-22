package insights

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMedianRoundsHalfUp(t *testing.T) {
	for _, c := range []struct {
		in   []int64
		want int64
	}{
		{[]int64{5}, 5},
		{[]int64{3, 1, 2}, 2},
		{[]int64{1, 2}, 2},    // 1.5 -> 2
		{[]int64{1, 4}, 3},    // 2.5 -> 3
		{[]int64{-3, -2}, -2}, // -2.5 -> -2
		{[]int64{-4, 1}, -1},  // -1.5 -> -1
		{[]int64{10, 20, 30, 40}, 25},
	} {
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestMulDivRound(t *testing.T) {
	for _, c := range []struct{ a, b, c, want int64 }{
		{9000, 45000, 32500, 12462}, // 12461.54
		{1, 1, 2, 1},                // 0.5 -> 1
		{1, 1, 3, 0},
		{1 << 40, 1 << 40, 1 << 40, 1 << 40}, // no overflow in the product
	} {
		if got := mulDivRound(c.a, c.b, c.c); got != c.want {
			t.Errorf("mulDivRound(%d,%d,%d) = %d, want %d", c.a, c.b, c.c, got, c.want)
		}
	}
}

func TestMonthArithmetic(t *testing.T) {
	m, err := parseMonth("2024-02")
	if err != nil {
		t.Fatal(err)
	}
	eq(t, "days of leap february", m.days(), 29)
	eq(t, "string", (m - 2).String(), "2023-12")
	eq(t, "last", m.last().Format("2006-01-02"), "2024-02-29")
	for _, bad := range []string{"2024-2", "2024-13", "24-02", "", "2024-02-01"} {
		if _, err := parseMonth(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

// series builds a snapshot of complete months from Jan 2025 with one account
// covering everything, and per-category spending in dollars.
func series(cats map[uuid.UUID][]int64) *snapshot {
	sn := &snapshot{in: map[ym]int64{}, out: map[ym]map[uuid.UUID]int64{}}
	start := monthOf(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	n := 0
	for _, v := range cats {
		n = len(v)
	}
	for i := 0; i < n; i++ {
		m := start + ym(i)
		sn.months = append(sn.months, monthData{m: m, lastPosted: m.last()})
		sn.out[m] = map[uuid.UUID]int64{}
		for c, v := range cats {
			sn.out[m][c] = d(v[i])
		}
	}
	sn.covers = []accountCover{{id: uuid.New(), first: start.first(), to: (start + ym(n-1)).last()}}
	return sn
}

// Each category is built so that exactly one rule decides it. The last month is
// the 7th; "usual" there is the median of months 1..6.
func TestWinReasons(t *testing.T) {
	low, low2, under, streak := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pct, small, dollar := uuid.New(), uuid.New(), uuid.New()
	sn := series(map[uuid.UUID][]int64{
		// Beats the six months before it: lowest in 7, saved 100 - 80.
		low: {100, 100, 100, 100, 100, 100, 80},
		// Same, saving 5.
		low2: {100, 100, 100, 100, 100, 100, 95},
		// Usual 100. Month 5 (60) is below 85, so not the lowest of 3. Month 6 was not under
		// its usual, so no streak. 85 is $15 and 15 % under: under_usual.
		under: {100, 100, 100, 100, 60, 100, 85},
		// Months 5 (55 < 100), 6 (90 < 100) and 7 (90 < 100) are each under their own
		// usual and month 4 is not: a streak of 3, saving 100 - 90. Month 6 = 90 is not above 90,
		// so it is not the lowest either.
		streak: {100, 100, 100, 100, 55, 90, 90},
		// $9 under a usual of 100: under by 9 %, below both limits.
		pct: {100, 100, 100, 100, 60, 100, 91},
		// 12 against a usual of 20: 40 % under but only $8.
		small: {20, 20, 20, 20, 10, 20, 12},
		// 905 against 1000: $95 but 9.5 % under.
		dollar: {1000, 1000, 1000, 1000, 600, 1000, 905},
	})
	ws := wins(sn, sn.months[6].m)
	type w3 struct {
		id     uuid.UUID
		reason string
		saved  int64
		months int
	}
	var got []w3
	for _, w := range ws {
		got = append(got, w3{w.CategoryID, w.Reason, w.SavedCents, w.Months})
	}
	want := []w3{
		{low, WinLowestInMonths, d(20), 7},
		{under, WinUnderUsual, d(15), 0},
		{streak, WinStreakUnderUsual, d(10), 3},
	} // low2 (saving 5) is the fourth and is cut; pct, small and dollar win nothing
	if len(got) != len(want) {
		t.Fatalf("wins = %+v", ws)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("win %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// Without the cut the fourth is there.
	delete(sn.out[sn.months[6].m], low)
	sn.out[sn.months[6].m][low] = d(100) // no longer a win
	ws = wins(sn, sn.months[6].m)
	if len(ws) != 3 || ws[2].CategoryID != low2 || ws[2].SavedCents != d(5) {
		t.Errorf("after dropping low: %+v", ws)
	}
}

func TestWinsNeedACompleteMonthWithHistory(t *testing.T) {
	a := uuid.New()
	sn := series(map[uuid.UUID][]int64{a: {100, 80}})
	eq(t, "two months: no usual, no lowest-of-three", len(wins(sn, sn.months[1].m)), 0)
	sn = series(map[uuid.UUID][]int64{a: {100, 100, 80}})
	ws := wins(sn, sn.months[2].m)
	eq(t, "three months: lowest of 3", len(ws) == 1 && ws[0].Reason == WinLowestInMonths && ws[0].Months == 3, true)
	sn.covers[0].to = sn.months[2].m.first().AddDate(0, 0, 4) // the last month is not complete
	eq(t, "incomplete month", len(wins(sn, sn.months[2].m)), 0)
}

func TestStreakUnder(t *testing.T) {
	a := uuid.New()
	// Month usuals (median of up to 6 earlier complete months, needing two):
	//  m3: median(100,100)=100, 90 under; m4: median(100,100,90)=100, 90 under;
	//  m5: median(100,100,90,90)=95, 80 under; m6: median(100,100,90,90,80)=90, 85 under.
	sn := series(map[uuid.UUID][]int64{a: {100, 100, 90, 90, 80, 85}})
	val := sn.outTotal
	eq(t, "streak to month 6", streakUnder(sn, sn.months[5].m, val), 4)
	// Month 7 is 200: over usual, so the streak ends.
	sn2 := series(map[uuid.UUID][]int64{a: {100, 100, 90, 90, 80, 85, 200}})
	eq(t, "streak broken", streakUnder(sn2, sn2.months[6].m, sn2.outTotal), 0)
	// Months 1 and 2 have no usual (fewer than two earlier months), so never count.
	sn3 := series(map[uuid.UUID][]int64{a: {50, 40, 30}})
	eq(t, "needs two earlier months", streakUnder(sn3, sn3.months[2].m, sn3.outTotal), 1)
	// An incomplete month is skipped: the streak is read as of the latest complete one.
	sn.covers[0].to = sn.months[5].m.first().AddDate(0, 0, 9) // statements end on 10 June
	eq(t, "incomplete last month", streakUnder(sn, sn.months[5].m, sn.outTotal), 3)
}
