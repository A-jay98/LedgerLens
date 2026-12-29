package insights

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// MoneyStat is a month's total, what is usual, and the last months.
type MoneyStat struct {
	Cents   int64
	Usual   *int64
	History []int64 // up to HistoryMonths, oldest first, this month last
}

// Pace is spending so far against what is usual by the same day.
type Pace struct {
	Day         int
	DaysInMonth int
	SpentCents  int64
	UsualByDay  *int64
	UsualMonth  *int64
	Projected   *int64
}

// CategoryStat is a top-level category's month; ID nil = uncategorised.
type CategoryStat struct {
	ID         *uuid.UUID
	Cents      int64
	Usual      *int64
	UsualByDay *int64
}

// Win reasons.
const (
	WinLowestInMonths   = "lowest_in_months"
	WinStreakUnderUsual = "streak_under_usual"
	WinUnderUsual       = "under_usual"
)

// Win is a category worth celebrating.
type Win struct {
	CategoryID uuid.UUID
	SavedCents int64
	Reason     string
	Months     int
}

// Upcoming is a bill or subscription due soon.
type Upcoming struct {
	SeriesID   uuid.UUID
	Name       string
	On         time.Time
	Cents      int64
	CategoryID *uuid.UUID
}

// NeedsYou counts what is waiting for someone.
type NeedsYou struct {
	Review, AutoFiled, HeldImports, DueStatements, MissedBills int
}

// Home is everything the Home screen shows for a month.
type Home struct {
	Month            string
	Complete         bool
	In, Out, Kept    MoneyStat
	Pace             Pace
	Categories       []CategoryStat
	Upcoming         []Upcoming
	Wins             []Win
	UnderUsualStreak int
	NeedsYou         NeedsYou
	// UncertainCents is the month's spending that is a guess (waiting in Review, or
	// an estimate); the rest is "in focus".
	UncertainCents int64
	// AutoCents is the part of the month that the app categorised by itself.
	AutoCents int64
}

// daily is spending per month, top-level category and day of month (1..31).
type daily map[ym]map[uuid.UUID]*[32]int64

// through is a category's spending (all categories when all is set) up to a day.
func (d daily) through(m ym, root uuid.UUID, all bool, day int) int64 {
	if day > m.days() {
		day = m.days()
	}
	var t int64
	for r, days := range d[m] {
		if !all && r != root {
			continue
		}
		for i := 1; i <= day; i++ {
			t += days[i]
		}
	}
	return t
}

func (s *Service) loadDaily(ctx context.Context, hh uuid.UUID, person *uuid.UUID, until time.Time) (daily, error) {
	rows, err := dbq.New(s.pool).InsightsDailyOutByRoot(ctx, dbq.InsightsDailyOutByRootParams{HouseholdID: hh, PersonID: person, Until: pgDate(until)})
	if err != nil {
		return nil, fmt.Errorf("insights: daily: %w", err)
	}
	d := daily{}
	for _, r := range rows {
		m := monthOf(r.Month.Time)
		if d[m] == nil {
			d[m] = map[uuid.UUID]*[32]int64{}
		}
		id := rootID(r.CategoryID)
		if d[m][id] == nil {
			d[m][id] = new([32]int64)
		}
		d[m][id][r.Day] -= r.Cents
	}
	return d, nil
}

// Home computes the Home screen for a month (default: see Months) and an
// optional person.
func (s *Service) Home(ctx context.Context, month *string, person *uuid.UUID) (Home, error) {
	hh, err := s.householdAndPerson(ctx, person)
	if err != nil {
		return Home{}, err
	}
	sn, err := s.load(ctx, hh, person)
	if err != nil {
		return Home{}, err
	}
	m, err := s.pickMonth(sn, month)
	if err != nil {
		return Home{}, err
	}
	dl, err := s.loadDaily(ctx, hh, person, m.last())
	if err != nil {
		return Home{}, err
	}
	complete := sn.complete(m)
	h := Home{Month: m.String(), Complete: complete}

	h.In = s.moneyStat(sn, m, func(x ym) int64 { return sn.in[x] })
	h.Out = s.moneyStat(sn, m, sn.outTotal)
	h.Kept = s.moneyStat(sn, m, sn.kept)

	// Pace.
	day := 0
	switch {
	case complete:
		day = m.days()
	default:
		for _, d := range sn.months {
			if d.m == m {
				day = d.lastPosted.Day()
			}
		}
	}
	earlier := sn.earlier(m, UsualMonths)
	h.Pace = Pace{Day: day, DaysInMonth: m.days(), SpentCents: h.Out.Cents, UsualMonth: h.Out.Usual}
	if len(earlier) >= UsualMin && day > 0 {
		h.Pace.UsualByDay = ptr(medianOver(earlier, func(x ym) int64 { return dl.through(x, uuid.Nil, true, day) }))
	}
	if !complete && day >= ProjectionFromDay && h.Pace.UsualByDay != nil && h.Pace.UsualMonth != nil &&
		*h.Pace.UsualByDay > 0 && h.Out.Cents > 0 {
		h.Pace.Projected = ptr(mulDivRound(h.Out.Cents, *h.Pace.UsualMonth, *h.Pace.UsualByDay))
	}

	// Categories.
	roots := map[uuid.UUID]struct{}{}
	for _, x := range append([]ym{m}, earlier...) {
		for r := range sn.out[x] {
			roots[r] = struct{}{}
		}
	}
	catUsual := func(r uuid.UUID) *int64 {
		if len(earlier) < UsualMin {
			return nil
		}
		return ptr(medianOver(earlier, func(x ym) int64 { return sn.out[x][r] }))
	}
	h.Categories = []CategoryStat{}
	for _, r := range sortedRoots(roots) {
		st := CategoryStat{ID: optID(r), Cents: sn.out[m][r], Usual: catUsual(r)}
		if len(earlier) >= UsualMin && day > 0 {
			st.UsualByDay = ptr(medianOver(earlier, func(x ym) int64 { return dl.through(x, r, false, day) }))
		}
		if st.Cents != 0 || (st.Usual != nil && *st.Usual > 0) {
			h.Categories = append(h.Categories, st)
		}
	}
	slices.SortStableFunc(h.Categories, func(a, b CategoryStat) int { return int(sign(b.Cents - a.Cents)) })

	if complete {
		h.Wins = wins(sn, m)
	} else {
		h.Wins = []Win{}
	}
	h.UnderUsualStreak = streakUnder(sn, m, sn.outTotal)

	now := s.now().In(time.Local)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	q := dbq.New(s.pool)
	up, err := q.InsightsUpcoming(ctx, dbq.InsightsUpcomingParams{
		HouseholdID: hh, PersonID: person, FromOn: pgDate(today), ToOn: pgDate(today.AddDate(0, 0, UpcomingDays)), MaxRows: UpcomingMax,
	})
	if err != nil {
		return Home{}, fmt.Errorf("insights: upcoming: %w", err)
	}
	h.Upcoming = make([]Upcoming, 0, len(up))
	for _, r := range up {
		h.Upcoming = append(h.Upcoming, Upcoming{SeriesID: r.SeriesID, Name: r.Name, On: dateOf(r.NextOn), Cents: abs(r.LastCents), CategoryID: r.CategoryID})
	}
	unc, err := q.InsightsUncertainOut(ctx, dbq.InsightsUncertainOutParams{HouseholdID: hh, Month: pgDate(m.first()), PersonID: person})
	if err != nil {
		return Home{}, fmt.Errorf("insights: uncertain: %w", err)
	}
	h.UncertainCents = max(unc, 0)
	auto, err := q.InsightsAutoFiledOut(ctx, dbq.InsightsAutoFiledOutParams{HouseholdID: hh, Month: pgDate(m.first()), PersonID: person})
	if err != nil {
		return Home{}, fmt.Errorf("insights: auto filed: %w", err)
	}
	h.AutoCents = max(auto, 0)
	ny, err := q.InsightsNeedsYou(ctx, hh)
	if err != nil {
		return Home{}, fmt.Errorf("insights: needs you: %w", err)
	}
	missed, err := q.InsightsMissedBills(ctx, dbq.InsightsMissedBillsParams{HouseholdID: hh, PersonID: person, Today: pgDate(today), Grace: MissedGraceDays})
	if err != nil {
		return Home{}, fmt.Errorf("insights: missed bills: %w", err)
	}
	h.NeedsYou = NeedsYou{Review: int(ny.Review), AutoFiled: int(ny.AutoFiled), HeldImports: int(ny.HeldImports), MissedBills: int(missed)}
	if s.dueStatements != nil {
		n, err := s.dueStatements(ctx, hh)
		if err != nil {
			return Home{}, fmt.Errorf("insights: due statements: %w", err)
		}
		h.NeedsYou.DueStatements = n
	}
	return h, nil
}

// moneyStat builds a stat for month m from a per-month value.
func (s *Service) moneyStat(sn *snapshot, m ym, val func(ym) int64) MoneyStat {
	st := MoneyStat{Cents: val(m)}
	if u, ok := sn.usualOf(m, val); ok {
		st.Usual = &u
	}
	start := m - (HistoryMonths - 1)
	if len(sn.months) == 0 {
		start = m
	} else if sn.months[0].m > start {
		start = sn.months[0].m
	}
	if start > m {
		start = m
	}
	st.History = []int64{}
	for x := start; x <= m; x++ {
		st.History = append(st.History, val(x))
	}
	return st
}

func medianOver(months []ym, val func(ym) int64) int64 {
	v := make([]int64, len(months))
	for i, x := range months {
		v[i] = val(x)
	}
	return median(v)
}

func sign(v int64) int64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// completeUpTo returns the complete months with data up to and including m, oldest first.
func (sn *snapshot) completeUpTo(m ym) []ym {
	var out []ym
	for _, d := range sn.months {
		if d.m <= m && sn.complete(d.m) {
			out = append(out, d.m)
		}
	}
	return out
}

// streakUnder counts the complete months in a row, ending at m (or the latest
// complete one before it), whose value is under that month's own usual.
func streakUnder(sn *snapshot, m ym, val func(ym) int64) int {
	cm := sn.completeUpTo(m)
	n := 0
	for i := len(cm) - 1; i >= 0; i-- {
		u, ok := sn.usualOf(cm[i], val)
		if !ok || val(cm[i]) >= u {
			break
		}
		n++
	}
	return n
}

// wins picks up to MaxWins categories of a complete month m worth celebrating.
// Per category the first that applies is used: lowest in the last N months, a
// streak under usual, or well under usual.
func wins(sn *snapshot, m ym) []Win {
	cm := sn.completeUpTo(m)
	if len(cm) == 0 || cm[len(cm)-1] != m {
		return []Win{}
	}
	roots := map[uuid.UUID]struct{}{}
	for _, x := range cm {
		for r := range sn.out[x] {
			if r != uuid.Nil {
				roots[r] = struct{}{}
			}
		}
	}
	res := []Win{}
	for _, r := range sortedRoots(roots) {
		val := func(x ym) int64 { return sn.out[x][r] }
		cents := val(m)
		usual, hasUsual := sn.usualOf(m, val)
		var w *Win
		// Lowest in N months: strictly below each of the previous N-1 complete months.
		n, floor := 0, int64(0)
		for i := len(cm) - 2; i >= 0 && n < LowestMaxMonths-1; i-- {
			if v := val(cm[i]); v > cents {
				if n == 0 || v < floor {
					floor = v
				}
				n++
				continue
			}
			break
		}
		if n+1 >= LowestMinMonths {
			w = &Win{CategoryID: r, SavedCents: floor - cents, Reason: WinLowestInMonths, Months: n + 1}
		}
		if w == nil && hasUsual && cents < usual {
			if k := streakUnder(sn, m, val); k >= StreakMinMonths {
				w = &Win{CategoryID: r, SavedCents: usual - cents, Reason: WinStreakUnderUsual, Months: k}
			}
		}
		if w == nil && hasUsual {
			if gap := usual - cents; gap >= UnderUsualMinCents && gap*100 >= usual*UnderUsualMinPct {
				w = &Win{CategoryID: r, SavedCents: gap, Reason: WinUnderUsual}
			}
		}
		if w != nil {
			res = append(res, *w)
		}
	}
	slices.SortStableFunc(res, func(a, b Win) int { return int(sign(b.SavedCents - a.SavedCents)) })
	if len(res) > MaxWins {
		res = res[:MaxWins]
	}
	return res
}
