package httpapi

// Handlers for the insights area. The numbers come from internal/insights;
// this file only maps types.

import (
	"context"
	"slices"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/insights"
)

// alloc returns a non-nil slice of n zero elements of the same type as like, so
// anonymous element types need not be spelled out.
func alloc[T any](_ []T, n int) []T { return slices.Grow([]T{}, n)[:n] }

// ListMonths lists the months with data.
func (s *Server) ListMonths(ctx context.Context, _ ListMonthsRequestObject) (ListMonthsResponseObject, error) {
	l, err := s.insights.Months(ctx)
	if err != nil {
		return nil, err
	}
	out := Months{Months: make([]MonthInfo, len(l.Months))}
	for i, m := range l.Months {
		out.Months[i] = MonthInfo{Month: m.Month, Complete: m.Complete, MissingAccountIds: m.MissingAccountIDs}
		if m.CoveredThrough != nil {
			out.Months[i].CoveredThrough = &openapi_types.Date{Time: *m.CoveredThrough}
		}
	}
	if l.Default != "" {
		out.Default = &l.Default
	}
	return ListMonths200JSONResponse(out), nil
}

func moneyStat(m insights.MoneyStat) MoneyStat {
	return MoneyStat{Cents: m.Cents, UsualCents: m.Usual, History: m.History}
}

// GetHome returns the Home screen's numbers.
func (s *Server) GetHome(ctx context.Context, req GetHomeRequestObject) (GetHomeResponseObject, error) {
	h, err := s.insights.Home(ctx, req.Params.Month, req.Params.PersonId)
	if err != nil {
		return nil, err
	}
	out := HomeSummary{
		Month: h.Month, Complete: h.Complete,
		In: moneyStat(h.In), Out: moneyStat(h.Out), Kept: moneyStat(h.Kept),
		Pace: Pace{
			Day: h.Pace.Day, DaysInMonth: h.Pace.DaysInMonth, SpentCents: h.Pace.SpentCents,
			UsualByDayCents: h.Pace.UsualByDay, UsualMonthCents: h.Pace.UsualMonth, ProjectedCents: h.Pace.Projected,
		},
		Categories:       make([]CategoryStat, len(h.Categories)),
		Upcoming:         make([]UpcomingCharge, len(h.Upcoming)),
		Wins:             make([]Win, len(h.Wins)),
		UnderUsualStreak: h.UnderUsualStreak,
		InFocus:          InFocus{UncertainCents: h.UncertainCents, AutoCents: h.AutoCents, SpentCents: max(h.Out.Cents, 0)},
	}
	for i, c := range h.Categories {
		out.Categories[i] = CategoryStat{CategoryId: c.ID, Cents: c.Cents, UsualCents: c.Usual, UsualByDayCents: c.UsualByDay}
	}
	for i, u := range h.Upcoming {
		out.Upcoming[i] = UpcomingCharge{SeriesId: u.SeriesID, Name: u.Name, On: openapi_types.Date{Time: u.On}, Cents: u.Cents, CategoryId: u.CategoryID}
	}
	for i, w := range h.Wins {
		out.Wins[i] = Win{CategoryId: w.CategoryID, SavedCents: w.SavedCents, Reason: WinReason(w.Reason)}
		if w.Months > 0 {
			out.Wins[i].Months = &h.Wins[i].Months
		}
	}
	out.NeedsYou.Review = h.NeedsYou.Review
	out.NeedsYou.AutoFiled = h.NeedsYou.AutoFiled
	out.NeedsYou.HeldImports = h.NeedsYou.HeldImports
	out.NeedsYou.DueStatements = h.NeedsYou.DueStatements
	out.NeedsYou.MissedBills = h.NeedsYou.MissedBills
	return GetHome200JSONResponse(out), nil
}

// GetFlow returns where a month's money went.
func (s *Server) GetFlow(ctx context.Context, req GetFlowRequestObject) (GetFlowResponseObject, error) {
	f, err := s.insights.Flow(ctx, req.Params.Month, req.Params.PersonId)
	if err != nil {
		return nil, err
	}
	out := FlowSummary{Month: f.Month, IncomeCents: f.IncomeCents, SpentCents: f.SpentCents}
	out.Income = alloc(out.Income, len(f.Income))
	for i, r := range f.Income {
		out.Income[i].Name, out.Income[i].CategoryId, out.Income[i].PersonId, out.Income[i].Cents = r.Name, r.CategoryID, r.PersonID, r.Cents
	}
	out.Categories = alloc(out.Categories, len(f.Categories))
	for i, r := range f.Categories {
		out.Categories[i].CategoryId, out.Categories[i].Cents = r.CategoryID, r.Cents
	}
	out.Accounts = alloc(out.Accounts, len(f.Accounts))
	for i, r := range f.Accounts {
		out.Accounts[i].AccountId, out.Accounts[i].TopCategoryId, out.Accounts[i].Cents = r.AccountID, r.TopCategoryID, r.Cents
	}
	return GetFlow200JSONResponse(out), nil
}

// GetTrends returns the monthly series.
func (s *Server) GetTrends(ctx context.Context, req GetTrendsRequestObject) (GetTrendsResponseObject, error) {
	t, err := s.insights.Trends(ctx, req.Params.Months, req.Params.PersonId)
	if err != nil {
		return nil, err
	}
	var out Trends
	out.Months = alloc(out.Months, len(t.Months))
	for i, m := range t.Months {
		o := &out.Months[i]
		o.Month, o.Complete = m.Month, m.Complete
		o.InCents, o.OneOffInCents, o.OutCents, o.OneOffOutCents, o.KeptCents = m.In, m.OneOffIn, m.Out, m.OneOffOut, m.Kept
		o.SteadyInCents, o.SteadyOutCents = m.SteadyIn, m.SteadyOut
	}
	out.Categories = alloc(out.Categories, len(t.Categories))
	for i, c := range t.Categories {
		out.Categories[i].CategoryId, out.Categories[i].Cents, out.Categories[i].UsualCents = c.ID, c.Cents, c.Usual
	}
	return GetTrends200JSONResponse(out), nil
}

// GetEstimates says how much of a month's spending is an estimate.
func (s *Server) GetEstimates(ctx context.Context, req GetEstimatesRequestObject) (GetEstimatesResponseObject, error) {
	e, err := s.insights.Estimates(ctx, req.Params.Month, req.Params.PersonId)
	if err != nil {
		return nil, err
	}
	return GetEstimates200JSONResponse(EstimateSummary{
		Month: e.Month, SpentCents: e.SpentCents, EstimatedCents: e.EstimatedCents, Charges: e.Charges, Share: e.Share,
	}), nil
}
