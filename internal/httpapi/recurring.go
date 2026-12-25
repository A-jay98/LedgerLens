package httpapi

// Handlers for the recurring area. The rules live in internal/recurring; this
// file only maps types.

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/recurring"
)

func recurringOut(x recurring.Series) Recurring {
	out := Recurring{
		Id: x.ID, Name: x.Name, MerchantId: &x.MerchantID, AccountId: &x.AccountID, CategoryId: x.CategoryID, PersonId: x.PersonID, Shared: x.Shared,
		Kind: RecurringKind(x.Kind), Cadence: Cadence(x.Cadence), Status: RecurringStatus(x.Status),
		AmountCents: x.Amount, MonthlyCents: x.Monthly, MinCents: x.Min, MaxCents: x.Max,
		NextOn: openapi_types.Date{Time: x.NextOn}, LastOn: openapi_types.Date{Time: x.LastOn},
		IsNew: x.IsNew, Missed: x.Missed, History: x.History, ChangeCents: x.Change,
	}
	if x.Reactivated {
		t := true
		out.Reactivated = &t
	}
	if x.ChangedOn != nil {
		out.ChangedOn = &openapi_types.Date{Time: *x.ChangedOn}
	}
	return out
}

// GetBills returns recurring charges, what is next and the monthly split.
func (s *Server) GetBills(ctx context.Context, req GetBillsRequestObject) (GetBillsResponseObject, error) {
	b, err := s.recurring.Bills(ctx, req.Params.PersonId)
	if err != nil {
		return nil, err
	}
	out := Bills{
		FixedMonthlyCents: b.FixedMonthly, SubscriptionsMonthlyCents: b.SubscriptionsMonthly, SteadyIncomeCents: &b.SteadyIncome,
		Series: make([]Recurring, len(b.Series)), Upcoming: make([]UpcomingCharge, len(b.Upcoming)),
	}
	for i, x := range b.Series {
		out.Series[i] = recurringOut(x)
	}
	for i, u := range b.Upcoming {
		out.Upcoming[i] = UpcomingCharge{SeriesId: u.SeriesID, Name: u.Name, On: openapi_types.Date{Time: u.On}, Cents: u.Cents, CategoryId: u.CategoryID}
	}
	out.Split.Month, out.Split.FixedCents, out.Split.SubscriptionsCents, out.Split.FlexibleCents = b.Split.Month, b.Split.Fixed, b.Split.Subscriptions, b.Split.Flexible
	return GetBills200JSONResponse(out), nil
}

// UpdateRecurring corrects a recurring charge's kind or status.
func (s *Server) UpdateRecurring(ctx context.Context, req UpdateRecurringRequestObject) (UpdateRecurringResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.Invalid("request body required")
	}
	in := recurring.Update{}
	if req.Body.Kind != nil {
		k := string(*req.Body.Kind)
		in.Kind = &k
	}
	if req.Body.Status != nil {
		st := string(*req.Body.Status)
		in.Status = &st
	}
	x, err := s.recurring.UpdateRecurring(ctx, req.Id, in)
	if err != nil {
		return nil, err
	}
	return UpdateRecurring200JSONResponse(recurringOut(x)), nil
}
