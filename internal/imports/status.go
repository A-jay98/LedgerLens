package imports

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Statement reminders are computed on read from the imports; nothing is
// stored or scheduled, and nothing leaves the app.
var (
	// RemindersDueAfterDays is how long after a period ends its statement is due.
	RemindersDueAfterDays = settings.Define(settings.Def[int]{
		Key:         "reminders.due_after_days",
		Default:     3,
		Validate:    settings.Between(0, 31),
		Description: "Days after a statement period ends before the statement shows as due.",
	})
	// RemindersOverdueAfterDays is how long a due statement may wait before it is overdue.
	RemindersOverdueAfterDays = settings.Define(settings.Def[int]{
		Key:         "reminders.overdue_after_days",
		Default:     10,
		Validate:    settings.Between(1, 90),
		Description: "Days a due statement may wait before it shows as overdue.",
	})
)

// Statement states, as the API names them.
const (
	StateCurrent = "current"
	StateDue     = "due"
	StateOverdue = "overdue"
	StateHeld    = "held"
	StateUnknown = "unknown"
)

// maxMissingMonths bounds the gap list of one account.
const maxMissingMonths = 24

// AccountStatus is whether one account's statement for the current cycle is in.
type AccountStatus struct {
	AccountID     uuid.UUID
	State         string
	ExpectedOn    *time.Time // when the next statement should be available
	LastPeriodEnd *time.Time
	HeldImportID  *uuid.UUID
	MissingMonths []string // YYYY-MM of months between imports with no statement
}

// statusInput is what the clock-free computation needs for one account.
type statusInput struct {
	AccountID    uuid.UUID
	CycleDay     int         // 0 = learn it
	PeriodEnds   []time.Time // committed imports, newest first
	HeldImportID *uuid.UUID
}

// StatementStatus reports, for each live account, whether this cycle's
// statement is in.
func (s *Service) StatementStatus(ctx context.Context, household uuid.UUID) ([]AccountStatus, error) {
	accts, err := s.q.ReminderAccounts(ctx, household)
	if err != nil {
		return nil, fmt.Errorf("imports: reminder accounts: %w", err)
	}
	ends, err := s.q.ReminderPeriodEnds(ctx, household)
	if err != nil {
		return nil, fmt.Errorf("imports: reminder period ends: %w", err)
	}
	latest, err := s.q.ReminderLatestImports(ctx, household)
	if err != nil {
		return nil, fmt.Errorf("imports: reminder latest imports: %w", err)
	}
	held := map[uuid.UUID]uuid.UUID{}
	for _, l := range latest {
		if l.AccountID != nil && (l.Status == StatusNeedsInput || l.Status == StatusUnbalanced) {
			held[*l.AccountID] = l.ID
		}
	}
	byAccount := map[uuid.UUID][]time.Time{}
	for _, e := range ends {
		if d := dateOf(e.PeriodEnd); d != nil && e.AccountID != nil {
			byAccount[*e.AccountID] = append(byAccount[*e.AccountID], *d)
		}
	}
	dueAfter := RemindersDueAfterDays.Get(s.settings)
	overdueAfter := RemindersOverdueAfterDays.Get(s.settings)
	now := s.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	out := make([]AccountStatus, 0, len(accts))
	for _, a := range accts {
		in := statusInput{AccountID: a.ID, PeriodEnds: byAccount[a.ID]}
		if a.CycleDay != nil {
			in.CycleDay = int(*a.CycleDay)
		}
		if id, ok := held[a.ID]; ok {
			in.HeldImportID = &id
		}
		out = append(out, computeStatus(in, today, dueAfter, overdueAfter))
	}
	return out, nil
}

// DueStatements counts the accounts whose statement is due or overdue. It
// feeds Home's "needs you" row. Held uploads have their own count there (heldImports), so an account can show in both.
func (s *Service) DueStatements(ctx context.Context, household uuid.UUID) (int, error) {
	list, err := s.StatementStatus(ctx, household)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range list {
		if a.State == StateDue || a.State == StateOverdue {
			n++
		}
	}
	return n, nil
}

// computeStatus is the whole rule set, free of the database and the clock.
// today is a UTC date at midnight.
func computeStatus(in statusInput, today time.Time, dueAfter, overdueAfter int) AccountStatus {
	st := AccountStatus{AccountID: in.AccountID, State: StateUnknown, HeldImportID: in.HeldImportID}
	ends := slices.Clone(in.PeriodEnds)
	slices.SortFunc(ends, func(a, b time.Time) int { return b.Compare(a) })
	if len(ends) > 0 {
		last := ends[0]
		st.LastPeriodEnd = &last
		day := in.CycleDay
		if day == 0 {
			day = medianDay(ends[:min(3, len(ends))])
		}
		exp := nextPeriodEnd(last, day).AddDate(0, 0, dueAfter)
		st.ExpectedOn = &exp
		switch {
		case today.After(exp.AddDate(0, 0, overdueAfter)):
			st.State = StateOverdue
		case !today.Before(exp):
			st.State = StateDue
		default:
			st.State = StateCurrent
		}
		st.MissingMonths = missingMonths(ends)
	}
	if in.HeldImportID != nil {
		st.State = StateHeld
	}
	return st
}

// medianDay is the median day of month of the period ends (the upper middle
// for an even count, so a late close is never reported early).
func medianDay(ends []time.Time) int {
	days := make([]int, len(ends))
	for i, e := range ends {
		days[i] = e.Day()
		if e.Day() == clampDay(e.Year(), e.Month(), 31) {
			// A statement closing on a month's last day is most likely a "31"
			// clamped by a short month; reading it as day 30 or 28 would
			// make the next one look due early.
			days[i] = 31
		}
	}
	slices.Sort(days)
	return days[len(days)/2]
}

// nextPeriodEnd is the period end one month after last's month: day of that
// month, or its last day when it is shorter (day 31 in February). One
// statement per month, so a period that ended off-cycle does not add one.
func nextPeriodEnd(last time.Time, day int) time.Time {
	y, m, _ := time.Date(last.Year(), last.Month()+1, 1, 0, 0, 0, 0, time.UTC).Date()
	return time.Date(y, m, clampDay(y, m, day), 0, 0, 0, 0, time.UTC)
}

func clampDay(y int, m time.Month, day int) int {
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return min(day, last)
}

// missingMonths lists the months strictly between the oldest and newest
// period end that have no import, oldest first, newest 24 at most.
func missingMonths(newestFirst []time.Time) []string {
	if len(newestFirst) < 2 {
		return nil
	}
	have := map[int]bool{}
	idx := func(t time.Time) int { return t.Year()*12 + int(t.Month()) - 1 }
	for _, e := range newestFirst {
		have[idx(e)] = true
	}
	lo, hi := idx(newestFirst[len(newestFirst)-1]), idx(newestFirst[0])
	var out []string
	for i := hi - 1; i > lo && len(out) < maxMissingMonths; i-- {
		if !have[i] {
			out = append(out, fmt.Sprintf("%04d-%02d", i/12, i%12+1))
		}
	}
	slices.Reverse(out)
	return out
}
