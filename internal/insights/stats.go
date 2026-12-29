package insights

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// The numbers that decide what counts as usual, one-off or a win. They are all
// here and described in docs/insights.md; change them only together.
const (
	// UsualMonths is how many earlier complete months "usual" looks at.
	UsualMonths = 6
	// UsualMin is how many earlier complete months "usual" needs.
	UsualMin = 2
	// HistoryMonths is how many months a MoneyStat history holds.
	HistoryMonths = 7
	// ProjectionFromDay is the first day of the month a projection is shown.
	ProjectionFromDay = 5
	// OneOffFloorCents is the least a spending part must be to count as a one-off.
	OneOffFloorCents = 50000
	// OneOffMedianFactor: a one-off must also be at least this many times its
	// top-level category's median month.
	OneOffMedianFactor = 2
	// SalaryCategoryKey is the seeded key of the category whose income is never
	// a one-off.
	SalaryCategoryKey = "income.salary"
	// LowestMinMonths is how many months (this one included) a category must be
	// the lowest of for the "lowest in N months" win; LowestMaxMonths caps the look back.
	LowestMinMonths = 3
	LowestMaxMonths = 12
	// UnderUsualMinPct and UnderUsualMinCents: the least a category must be under
	// usual (both at once) for the "under usual" win.
	UnderUsualMinPct   = 10
	UnderUsualMinCents = 1000
	// StreakMinMonths is how many months in a row under usual make a streak win.
	StreakMinMonths = 2
	// MaxWins is how many wins Home shows.
	MaxWins = 3
	// UpcomingDays and UpcomingMax bound Home's list of upcoming charges.
	UpcomingDays = 30
	UpcomingMax  = 5
	// MissedGraceDays is how long after its expected date a bill may be late
	// before it counts as missed.
	MissedGraceDays = 5
)

// ym is a calendar month as year*12 + month-1, so months subtract and compare.
type ym int

func monthOf(t time.Time) ym { return ym(t.Year()*12 + int(t.Month()) - 1) }

func parseMonth(s string) (ym, error) {
	t, err := time.Parse("2006-01", s)
	if err != nil || t.Format("2006-01") != s {
		return 0, apperr.Invalid("month must be YYYY-MM")
	}
	return monthOf(t), nil
}

func (m ym) first() time.Time {
	return time.Date(int(m)/12, time.Month(int(m)%12+1), 1, 0, 0, 0, 0, time.UTC)
}
func (m ym) last() time.Time { return m.first().AddDate(0, 1, -1) }
func (m ym) days() int       { return m.last().Day() }
func (m ym) String() string  { return m.first().Format("2006-01") }

// floorDiv divides rounding towards negative infinity.
func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// median returns the middle value; of two middle values, their mean rounded half up.
func median(vals []int64) int64 {
	v := slices.Clone(vals)
	slices.Sort(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2]
	}
	return floorDiv(v[n/2-1]+v[n/2]+1, 2)
}

// mulDivRound returns a*b/c rounded half up, without overflowing.
func mulDivRound(a, b, c int64) int64 {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Mul(n, big.NewInt(2))
	n.Add(n, big.NewInt(c))
	d := new(big.Int).Mul(big.NewInt(c), big.NewInt(2))
	q := new(big.Int)
	q.Div(n, d) // Euclidean; d > 0 so this is floor
	return q.Int64()
}

func ptr[T any](v T) *T { return &v }

// accountCover is where one account's committed statements start and end.
type accountCover struct {
	id        uuid.UUID
	first, to time.Time
}

// monthData is what is known of a month with data.
type monthData struct {
	m          ym
	lastPosted time.Time
}

// snapshot is a household's monthly totals, read once per request. Spending is
// positive (a refund makes it smaller), income positive.
type snapshot struct {
	months []monthData                // months with data, ascending (never person-filtered)
	covers []accountCover             // by account id
	in     map[ym]int64               // money in per month
	out    map[ym]map[uuid.UUID]int64 // spending per month and top-level category; uuid.Nil = uncategorised
}

func (sn *snapshot) outTotal(m ym) int64 {
	var t int64
	for _, c := range sn.out[m] {
		t += c
	}
	return t
}

func (sn *snapshot) kept(m ym) int64 { return sn.in[m] - sn.outTotal(m) }

// status says whether account statements reach the end of m. An account is
// ignored before its first import. A month is complete when at least one account
// is in play and every one that is reaches the month's last day.
func (sn *snapshot) status(m ym) (complete bool, missing []uuid.UUID, through *time.Time, covered bool) {
	end := m.last()
	missing = []uuid.UUID{}
	var low time.Time
	included := 0
	for _, c := range sn.covers {
		if c.first.After(end) {
			continue
		}
		included++
		reach := c.to
		if reach.Before(end) {
			missing = append(missing, c.id)
		} else {
			covered = true
			reach = end
		}
		if included == 1 || reach.Before(low) {
			low = reach
		}
	}
	if included > 0 {
		through = &low
	}
	return included > 0 && len(missing) == 0, missing, through, covered
}

func (sn *snapshot) complete(m ym) bool {
	c, _, _, _ := sn.status(m)
	return c
}

// earlier returns up to n complete months with data before m, oldest first.
func (sn *snapshot) earlier(m ym, n int) []ym {
	var out []ym
	for i := len(sn.months) - 1; i >= 0 && len(out) < n; i-- {
		if d := sn.months[i].m; d < m && sn.complete(d) {
			out = append(out, d)
		}
	}
	slices.Reverse(out)
	return out
}

// usualOf is the median of val over the earlier complete months of m, absent
// with fewer than UsualMin of them.
func (sn *snapshot) usualOf(m ym, val func(ym) int64) (int64, bool) {
	e := sn.earlier(m, UsualMonths)
	if len(e) < UsualMin {
		return 0, false
	}
	v := make([]int64, len(e))
	for i, x := range e {
		v[i] = val(x)
	}
	return median(v), true
}

// defaultMonth is the latest month at least one account covers to its end, else
// the latest with data.
func (sn *snapshot) defaultMonth() (ym, bool) {
	for i := len(sn.months) - 1; i >= 0; i-- {
		if _, _, _, covered := sn.status(sn.months[i].m); covered {
			return sn.months[i].m, true
		}
	}
	if n := len(sn.months); n > 0 {
		return sn.months[n-1].m, true
	}
	return 0, false
}

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func dateOf(d pgtype.Date) time.Time {
	return time.Date(d.Time.Year(), d.Time.Month(), d.Time.Day(), 0, 0, 0, 0, time.UTC)
}

// householdAndPerson resolves the caller's household and checks that a person
// filter names someone in it.
func (s *Service) householdAndPerson(ctx context.Context, person *uuid.UUID) (uuid.UUID, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if person != nil {
		ok, err := dbq.New(s.pool).InsightsPersonExists(ctx, dbq.InsightsPersonExistsParams{ID: *person, HouseholdID: hh})
		if err != nil {
			return uuid.Nil, fmt.Errorf("insights: person: %w", err)
		}
		if !ok {
			return uuid.Nil, apperr.Invalid("unknown person")
		}
	}
	return hh, nil
}

// load reads a household's monthly totals, filtered to one person when given.
func (s *Service) load(ctx context.Context, hh uuid.UUID, person *uuid.UUID) (*snapshot, error) {
	q := dbq.New(s.pool)
	sn := &snapshot{in: map[ym]int64{}, out: map[ym]map[uuid.UUID]int64{}}
	months, err := q.InsightsMonthsWithData(ctx, hh)
	if err != nil {
		return nil, fmt.Errorf("insights: months: %w", err)
	}
	for _, r := range months {
		sn.months = append(sn.months, monthData{m: monthOf(r.Month.Time), lastPosted: dateOf(r.LastPosted)})
	}
	covers, err := q.InsightsAccountCoverage(ctx, hh)
	if err != nil {
		return nil, fmt.Errorf("insights: coverage: %w", err)
	}
	for _, r := range covers {
		sn.covers = append(sn.covers, accountCover{id: r.AccountID, first: dateOf(r.FirstOn), to: dateOf(r.CoveredTo)})
	}
	slices.SortFunc(sn.covers, func(a, b accountCover) int { return slices.Compare(a.id[:], b.id[:]) })
	in, err := q.InsightsMonthlyIn(ctx, dbq.InsightsMonthlyInParams{HouseholdID: hh, PersonID: person})
	if err != nil {
		return nil, fmt.Errorf("insights: in: %w", err)
	}
	for _, r := range in {
		sn.in[monthOf(r.Month.Time)] = r.Cents
	}
	out, err := q.InsightsMonthlyOutByRoot(ctx, dbq.InsightsMonthlyOutByRootParams{HouseholdID: hh, PersonID: person})
	if err != nil {
		return nil, fmt.Errorf("insights: out: %w", err)
	}
	for _, r := range out {
		m := monthOf(r.Month.Time)
		if sn.out[m] == nil {
			sn.out[m] = map[uuid.UUID]int64{}
		}
		sn.out[m][rootID(r.CategoryID)] -= r.Cents
	}
	return sn, nil
}

func rootID(id *uuid.UUID) uuid.UUID {
	if id == nil {
		return uuid.Nil
	}
	return *id
}

func optID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// sortedRoots returns the keys of a category map, uncategorised last.
func sortedRoots(m map[uuid.UUID]struct{}) []uuid.UUID {
	r := make([]uuid.UUID, 0, len(m))
	for k := range m {
		r = append(r, k)
	}
	slices.SortFunc(r, func(a, b uuid.UUID) int {
		if (a == uuid.Nil) != (b == uuid.Nil) {
			if a == uuid.Nil {
				return 1
			}
			return -1
		}
		return slices.Compare(a[:], b[:])
	})
	return r
}

// Estimates is how much of a month's spending is an estimate.
type Estimates struct {
	Month          string
	SpentCents     int64
	EstimatedCents int64
	Charges        int
	Share          float64
}

// Estimates answers for a month (default: see Months) and an optional person.
func (s *Service) Estimates(ctx context.Context, month *string, person *uuid.UUID) (Estimates, error) {
	hh, err := s.householdAndPerson(ctx, person)
	if err != nil {
		return Estimates{}, err
	}
	sn, err := s.load(ctx, hh, nil)
	if err != nil {
		return Estimates{}, err
	}
	m, err := s.pickMonth(sn, month)
	if err != nil {
		return Estimates{}, err
	}
	r, err := dbq.New(s.pool).InsightsEstimatedOut(ctx, dbq.InsightsEstimatedOutParams{HouseholdID: hh, Month: pgDate(m.first()), PersonID: person})
	if err != nil {
		return Estimates{}, fmt.Errorf("insights: estimates: %w", err)
	}
	out := Estimates{Month: m.String(), SpentCents: r.SpentCents, EstimatedCents: r.EstimatedCents, Charges: int(r.Charges)}
	if r.SpentCents > 0 {
		out.Share = min(1, max(0, float64(r.EstimatedCents)/float64(r.SpentCents)))
	}
	return out, nil
}
