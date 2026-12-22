package insights

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
)

// DefaultTrendMonths and the bounds of the months parameter.
const (
	DefaultTrendMonths = 12
	MinTrendMonths     = 3
	MaxTrendMonths     = 36
)

// TrendMonth is one month of the in, out and kept series.
type TrendMonth struct {
	Month          string
	Complete       bool
	In, OneOffIn   int64
	Out, OneOffOut int64
	Kept           int64
	SteadyIn       *int64
	SteadyOut      *int64
}

// TrendCategory is a top-level category's spending per month of the window.
type TrendCategory struct {
	ID    *uuid.UUID
	Cents []int64
	Usual *int64
}

// Trends is the monthly series ending at the latest month with data.
type Trends struct {
	Months     []TrendMonth
	Categories []TrendCategory
}

// Trends computes monthly totals over time for an optional person.
func (s *Service) Trends(ctx context.Context, months *int, person *uuid.UUID) (Trends, error) {
	n := DefaultTrendMonths
	if months != nil {
		n = *months
	}
	if n < MinTrendMonths || n > MaxTrendMonths {
		return Trends{}, apperr.Invalid(fmt.Sprintf("months must be %d to %d", MinTrendMonths, MaxTrendMonths))
	}
	hh, err := s.householdAndPerson(ctx, person)
	if err != nil {
		return Trends{}, err
	}
	sn, err := s.load(ctx, hh, person)
	if err != nil {
		return Trends{}, err
	}
	res := Trends{Months: []TrendMonth{}, Categories: []TrendCategory{}}
	if len(sn.months) == 0 {
		return res, nil
	}
	end := sn.months[len(sn.months)-1].m
	start := end - ym(n-1)
	if first := sn.months[0].m; first > start {
		start = first
	}

	q := dbq.New(s.pool)
	oneIn := map[ym]int64{}
	rowsIn, err := q.InsightsOneOffIn(ctx, dbq.InsightsOneOffInParams{HouseholdID: hh, SalaryKey: SalaryCategoryKey, PersonID: person})
	if err != nil {
		return Trends{}, fmt.Errorf("insights: one-off in: %w", err)
	}
	for _, r := range rowsIn {
		oneIn[monthOf(r.Month.Time)] = r.Cents
	}
	cand, err := q.InsightsOutCandidates(ctx, dbq.InsightsOutCandidatesParams{HouseholdID: hh, MinAbsCents: OneOffFloorCents, PersonID: person})
	if err != nil {
		return Trends{}, fmt.Errorf("insights: one-off out: %w", err)
	}
	// A spending part is a one-off at or over the larger of the floor and
	// OneOffMedianFactor x its category's median complete month.
	cm := sn.completeUpTo(end)
	threshold := map[uuid.UUID]int64{}
	limit := func(r uuid.UUID) int64 {
		if t, ok := threshold[r]; ok {
			return t
		}
		t := int64(OneOffFloorCents)
		if r != uuid.Nil && len(cm) > 0 {
			if v := OneOffMedianFactor * medianOver(cm, func(x ym) int64 { return sn.out[x][r] }); v > t {
				t = v
			}
		}
		threshold[r] = t
		return t
	}
	oneOut := map[ym]int64{}
	for _, c := range cand {
		if -c.AmountCents >= limit(rootID(c.CategoryID)) {
			oneOut[monthOf(c.Month.Time)] += -c.AmountCents
		}
	}

	steady := func(m ym, val func(ym) int64) *int64 {
		w := sn.completeUpTo(m)
		if len(w) > UsualMonths {
			w = w[len(w)-UsualMonths:]
		}
		if len(w) < UsualMin {
			return nil
		}
		return ptr(medianOver(w, val))
	}
	steadyIn := func(x ym) int64 { return sn.in[x] - oneIn[x] }
	steadyOut := func(x ym) int64 { return sn.outTotal(x) - oneOut[x] }
	for m := start; m <= end; m++ {
		complete, _, _, _ := sn.status(m)
		res.Months = append(res.Months, TrendMonth{
			Month: m.String(), Complete: complete,
			In: sn.in[m], OneOffIn: oneIn[m], Out: sn.outTotal(m), OneOffOut: oneOut[m], Kept: sn.kept(m),
			SteadyIn: steady(m, steadyIn), SteadyOut: steady(m, steadyOut),
		})
	}

	roots := map[uuid.UUID]struct{}{}
	for m := start; m <= end; m++ {
		for r, c := range sn.out[m] {
			if c != 0 {
				roots[r] = struct{}{}
			}
		}
	}
	earlier := sn.earlier(end, UsualMonths)
	type tot struct {
		c   TrendCategory
		sum int64
	}
	var cats []tot
	for _, r := range sortedRoots(roots) {
		c := TrendCategory{ID: optID(r), Cents: []int64{}}
		var sum int64
		for m := start; m <= end; m++ {
			c.Cents = append(c.Cents, sn.out[m][r])
			sum += sn.out[m][r]
		}
		if len(earlier) >= UsualMin {
			c.Usual = ptr(medianOver(earlier, func(x ym) int64 { return sn.out[x][r] }))
		}
		cats = append(cats, tot{c, sum})
	}
	slices.SortStableFunc(cats, func(a, b tot) int { return cmpDesc(a.sum, b.sum) })
	for _, c := range cats {
		res.Categories = append(res.Categories, c.c)
	}
	return res, nil
}
