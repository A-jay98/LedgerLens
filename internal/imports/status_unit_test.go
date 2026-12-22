package imports

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestComputeStatus(t *testing.T) {
	held := uuid.New()
	tests := []struct {
		name     string
		in       statusInput
		today    string
		state    string
		expected string
		missing  []string
	}{
		{"no imports", statusInput{}, "2026-11-10", StateUnknown, "", nil},
		{"current before due date", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31")}}, "2026-12-02", StateCurrent, "2026-12-03", nil},
		{"due on the due date", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31")}}, "2026-12-03", StateDue, "2026-12-03", nil},
		{"still due on the last grace day", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31")}}, "2026-12-13", StateDue, "2026-12-03", nil},
		{"overdue after the grace", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31")}}, "2026-12-14", StateOverdue, "2026-12-03", nil},
		{"day 31 clamps to a 30-day month", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31")}}, "2026-11-30", StateCurrent, "2026-12-03", nil},
		{"day 31 clamps to 28 in February", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-01-31")}}, "2026-03-01", StateCurrent, "2026-03-03", nil},
		{"day 31 clamps to 29 in a leap February", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2028-01-31")}}, "2028-03-02", StateCurrent, "2028-03-03", nil},
		{"day 30 in February", statusInput{CycleDay: 30, PeriodEnds: []time.Time{d("2026-01-30")}}, "2026-03-02", StateCurrent, "2026-03-03", nil},
		{"configured day later than last end", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-15")}}, "2026-12-04", StateDue, "2026-12-03", nil},
		{"configured day earlier than last end", statusInput{CycleDay: 5, PeriodEnds: []time.Time{d("2026-10-15")}}, "2026-11-07", StateCurrent, "2026-11-08", nil},
		{"learns the day: median of the last three", statusInput{PeriodEnds: []time.Time{d("2026-10-28"), d("2026-09-30"), d("2026-08-29")}}, "2026-11-30", StateCurrent, "2026-12-02", nil},
		{"learns day 31 despite short months", statusInput{PeriodEnds: []time.Time{d("2026-04-30"), d("2026-03-31"), d("2026-02-28")}}, "2026-05-31", StateCurrent, "2026-06-03", nil},
		{"learns the day from one import", statusInput{PeriodEnds: []time.Time{d("2026-10-12")}}, "2026-11-15", StateDue, "2026-11-15", nil},
		{"year end", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-12-31")}}, "2027-02-03", StateDue, "2027-02-03", nil},
		{"held wins over due", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31")}, HeldImportID: &held}, "2026-12-20", StateHeld, "2026-12-03", nil},
		{"held with no committed import", statusInput{HeldImportID: &held}, "2026-12-20", StateHeld, "", nil},
		{"gaps between imports", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-10-31"), d("2026-07-31"), d("2026-06-30")}}, "2026-11-05", StateCurrent, "2026-12-03", []string{"2026-08", "2026-09"}},
		{"no gap for consecutive months", statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-03-31"), d("2026-02-28"), d("2026-01-31")}}, "2026-04-01", StateCurrent, "2026-05-03", nil},
		{"gap across a year", statusInput{CycleDay: 15, PeriodEnds: []time.Time{d("2027-02-15"), d("2026-11-15")}}, "2027-02-16", StateCurrent, "2027-03-18", []string{"2026-12", "2027-01"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := computeStatus(tc.in, d(tc.today), 3, 10)
			if got.State != tc.state {
				t.Errorf("state = %s, want %s", got.State, tc.state)
			}
			switch {
			case tc.expected == "" && got.ExpectedOn != nil:
				t.Errorf("expectedOn = %v, want none", got.ExpectedOn)
			case tc.expected != "" && (got.ExpectedOn == nil || !got.ExpectedOn.Equal(d(tc.expected))):
				t.Errorf("expectedOn = %v, want %s", got.ExpectedOn, tc.expected)
			}
			if !slices.Equal(got.MissingMonths, tc.missing) {
				t.Errorf("missing = %v, want %v", got.MissingMonths, tc.missing)
			}
		})
	}
}

func TestComputeStatusUnsortedInput(t *testing.T) {
	got := computeStatus(statusInput{CycleDay: 31, PeriodEnds: []time.Time{d("2026-08-31"), d("2026-10-31"), d("2026-09-30")}}, d("2026-11-05"), 3, 10)
	if got.LastPeriodEnd == nil || !got.LastPeriodEnd.Equal(d("2026-10-31")) {
		t.Fatalf("lastPeriodEnd = %v", got.LastPeriodEnd)
	}
}
