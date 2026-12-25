package recurring

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/insights"
)

// Series is one recurring charge as the API shows it. Amounts are magnitudes.
type Series struct {
	ID         uuid.UUID
	Name       string
	MerchantID uuid.UUID
	AccountID  uuid.UUID
	CategoryID *uuid.UUID
	PersonID   *uuid.UUID
	Shared     bool
	Kind       string
	Cadence    string
	Status     string

	Amount, Monthly, Min, Max int64
	Change                    *int64
	ChangedOn                 *time.Time
	NextOn, LastOn            time.Time

	IsNew, Missed, Reactivated bool
	History                    []int64
}

// Upcoming is a charge due in the next 30 days.
type Upcoming struct {
	SeriesID   uuid.UUID
	Name       string
	On         time.Time
	Cents      int64
	CategoryID *uuid.UUID
}

// Split is what a month's spending was made of.
type Split struct {
	Month                          string
	Fixed, Subscriptions, Flexible int64
}

// Bills is the Bills screen's data.
type Bills struct {
	FixedMonthly, SubscriptionsMonthly, SteadyIncome int64
	Series                                           []Series
	Upcoming                                         []Upcoming
	Split                                            Split
}

func seriesOf(r dbq.RecurringListRow, today time.Time, history []int64) Series {
	amount := abs(r.LastCents)
	s := Series{
		ID: r.ID, Name: r.Name, MerchantID: r.MerchantID, AccountID: r.AccountID, CategoryID: r.CategoryID, PersonID: r.PersonID, Shared: r.Shared,
		Kind: r.Kind, Cadence: r.Cadence, Status: r.Status,
		Amount: amount, Monthly: monthly(r.Cadence, amount),
		Min: min(abs(r.MinCents), abs(r.MaxCents)), Max: max(abs(r.MinCents), abs(r.MaxCents)),
		NextOn: dateOf(r.NextOn), LastOn: dateOf(r.LastOn),
		IsNew: r.Status == "active" && int(r.Occurrences) <= NewMaxOccurrences, Missed: r.Missed,
		Reactivated: r.ReactivatedOn.Valid && r.Status == "active", History: history,
	}
	if r.PreviousCents != nil && r.ChangedOn.Valid {
		on := dateOf(r.ChangedOn)
		if !on.Before(today.AddDate(0, 0, -PriceChangeRecentDays)) {
			ch := amount - abs(*r.PreviousCents)
			s.Change, s.ChangedOn = &ch, &on
		}
	}
	return s
}

var statusOrder = map[string]int{"active": 0, "ended": 1, "cancelled": 2, "dismissed": 3}

func (s *Service) list(ctx context.Context, q *dbq.Queries, hh uuid.UUID, person, id *uuid.UUID) ([]Series, error) {
	today := s.today()
	rows, err := q.RecurringList(ctx, dbq.RecurringListParams{
		HouseholdID: hh, Grace: insights.MissedGraceDays, Today: pgDate(today), PersonID: person, SeriesID: id,
	})
	if err != nil {
		return nil, fmt.Errorf("recurring: list: %w", err)
	}
	hist, err := q.RecurringHistory(ctx, hh)
	if err != nil {
		return nil, fmt.Errorf("recurring: history: %w", err)
	}
	byS := map[uuid.UUID][]int64{}
	for _, h := range hist {
		byS[h.SeriesID] = append(byS[h.SeriesID], abs(h.AmountCents))
	}
	out := make([]Series, 0, len(rows))
	for _, r := range rows {
		h := byS[r.ID]
		if len(h) > HistoryMax {
			h = h[len(h)-HistoryMax:]
		}
		if h == nil {
			h = []int64{}
		}
		out = append(out, seriesOf(r, today, h))
	}
	slices.SortStableFunc(out, func(a, b Series) int {
		if c := statusOrder[a.Status] - statusOrder[b.Status]; c != 0 {
			return c
		}
		if a.Monthly != b.Monthly {
			if a.Monthly > b.Monthly {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return strings.Compare(a.ID.String(), b.ID.String())
	})
	return out, nil
}

// Bills lists the household's recurring charges, what is due in the next 30
// days, monthly totals (yearly counted ÷ 12) and how the month's spending splits.
func (s *Service) Bills(ctx context.Context, person *uuid.UUID) (Bills, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return Bills{}, err
	}
	q := dbq.New(s.pool)
	if person != nil {
		ok, err := q.RecurringPersonExists(ctx, dbq.RecurringPersonExistsParams{ID: *person, HouseholdID: hh})
		if err != nil {
			return Bills{}, fmt.Errorf("recurring: person: %w", err)
		}
		if !ok {
			return Bills{}, apperr.Invalid("unknown person")
		}
	}
	series, err := s.list(ctx, q, hh, person, nil)
	if err != nil {
		return Bills{}, err
	}
	b := Bills{Series: series, Upcoming: []Upcoming{}}
	for _, x := range series {
		if x.Status != "active" {
			continue
		}
		switch x.Kind {
		case KindBill:
			b.FixedMonthly += x.Monthly
		case KindSubscription:
			b.SubscriptionsMonthly += x.Monthly
		case KindIncome:
			b.SteadyIncome += x.Monthly
		}
	}
	today := s.today()
	up, err := q.InsightsUpcoming(ctx, dbq.InsightsUpcomingParams{
		HouseholdID: hh, PersonID: person, FromOn: pgDate(today), ToOn: pgDate(today.AddDate(0, 0, insights.UpcomingDays)), MaxRows: 100,
	})
	if err != nil {
		return Bills{}, fmt.Errorf("recurring: upcoming: %w", err)
	}
	for _, r := range up {
		b.Upcoming = append(b.Upcoming, Upcoming{SeriesID: r.SeriesID, Name: r.Name, On: dateOf(r.NextOn), Cents: abs(r.LastCents), CategoryID: r.CategoryID})
	}
	month := today.Format("2006-01")
	if ml, err := s.insights.Months(ctx); err != nil {
		return Bills{}, err
	} else if ml.Default != "" {
		month = ml.Default
	}
	first, err := time.Parse("2006-01", month)
	if err != nil {
		return Bills{}, fmt.Errorf("recurring: month %q: %w", month, err)
	}
	sp, err := q.RecurringSplit(ctx, dbq.RecurringSplitParams{HouseholdID: hh, Month: pgDate(first), PersonID: person})
	if err != nil {
		return Bills{}, fmt.Errorf("recurring: split: %w", err)
	}
	b.Split = Split{Month: month, Fixed: sp.FixedCents, Subscriptions: sp.SubscriptionsCents, Flexible: sp.FlexibleCents}
	return b, nil
}

// Update is a user's correction: the kind and/or the status (active, cancelled,
// dismissed). A kind the user picks is kept by detection.
type Update struct {
	Kind   *string
	Status *string
}

// UpdateRecurring applies a correction to one series of the caller's household.
func (s *Service) UpdateRecurring(ctx context.Context, id uuid.UUID, in Update) (Series, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return Series{}, err
	}
	if in.Kind == nil && in.Status == nil {
		return Series{}, apperr.Invalid("kind or status required")
	}
	if in.Kind != nil && !slices.Contains([]string{KindBill, KindSubscription, KindIncome}, *in.Kind) {
		return Series{}, apperr.Invalid("kind must be bill, subscription or income")
	}
	if in.Status != nil && !slices.Contains([]string{"active", "cancelled", "dismissed"}, *in.Status) {
		return Series{}, apperr.Invalid("status must be active, cancelled or dismissed")
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "recurring:"+hh.String()); err != nil {
			return err
		}
		q := dbq.New(tx)
		cur, err := s.list(ctx, q, hh, nil, &id)
		if err != nil {
			return err
		}
		if len(cur) != 1 {
			return apperr.NotFound()
		}
		if in.Kind != nil && (*in.Kind == KindIncome) != (cur[0].Kind == KindIncome) {
			return apperr.Invalid("kind income is for money coming in, bill and subscription for money going out")
		}
		row, err := q.RecurringUpdateUser(ctx, dbq.RecurringUpdateUserParams{ID: id, HouseholdID: hh, Kind: in.Kind, Status: in.Status})
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, "recurring.update", audit.Target{Type: "recurring", ID: id.String()},
			map[string]any{"kind": cur[0].Kind, "status": cur[0].Status}, map[string]any{"kind": row.Kind, "status": row.Status})
	})
	if err != nil {
		if _, ok := apperr.As(err); ok {
			return Series{}, err
		}
		return Series{}, fmt.Errorf("recurring: update: %w", err)
	}
	cur, err := s.list(ctx, dbq.New(s.pool), hh, nil, &id)
	if err != nil || len(cur) != 1 {
		if err == nil {
			err = apperr.NotFound()
		}
		return Series{}, err
	}
	return cur[0], nil
}
