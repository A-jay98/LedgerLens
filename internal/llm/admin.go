package llm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/jobs"
)

// ProviderInfo is a provider as the admin page shows it.
type ProviderInfo struct {
	ID         string
	Configured bool
	Model      string
}

// Usage is requests over a period.
type Usage struct{ Calls, Failed, Merchants, InputTokens, OutputTokens int }

// RecentError is a failed request; Error is a short code.
type RecentError struct {
	Time     time.Time
	Provider string
	Error    string
}

// Status is what Admin → LLM shows.
type Status struct {
	Enabled          bool
	Providers        []ProviderInfo
	Today, Month     Usage
	PendingMerchants int
	RecentErrors     []RecentError
	// LastOKAt and LastErrorAt are the latest successful and failed requests in the last 30 days.
	LastOKAt, LastErrorAt *time.Time
}

// Status reports providers, use and failures. Keys are never included.
func (s *Service) Status(ctx context.Context) (Status, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return Status{}, err
	}
	q := dbq.New(s.pool)
	st := Status{Enabled: Enabled.Get(s.settings)}
	cfg := map[string]Provider{}
	for _, p := range s.configured() {
		cfg[p.ID] = p
	}
	for _, d := range []struct{ id, model string }{
		{"gemini", s.model("gemini")}, {"groq", s.model("groq")}, {"custom", CustomModel.Get(s.settings)},
	} {
		_, ok := cfg[d.id]
		st.Providers = append(st.Providers, ProviderInfo{ID: d.id, Configured: ok, Model: d.model})
	}
	var err error
	if st.Today, err = s.usage(ctx, q, s.dayStart()); err != nil {
		return st, err
	}
	if st.Month, err = s.usage(ctx, q, s.monthStart()); err != nil {
		return st, err
	}
	n, err := q.LlmCountPendingMerchants(ctx, personToPersonPattern)
	if err != nil {
		return st, err
	}
	st.PendingMerchants = int(n)
	out, err := q.LlmLastOutcome(ctx, s.now().AddDate(0, 0, -30))
	if err != nil {
		return st, err
	}
	if v, ok := out.LastOk.(time.Time); ok {
		st.LastOKAt = &v
	}
	if v, ok := out.LastError.(time.Time); ok {
		st.LastErrorAt = &v
	}
	errs, err := q.LlmRecentErrors(ctx)
	if err != nil {
		return st, err
	}
	st.RecentErrors = make([]RecentError, len(errs))
	for i, e := range errs {
		st.RecentErrors[i] = RecentError{Time: e.Time, Provider: e.Provider, Error: e.Error}
	}
	return st, nil
}

func (s *Service) usage(ctx context.Context, q *dbq.Queries, since time.Time) (Usage, error) {
	r, err := q.LlmUsageSince(ctx, since)
	return Usage{int(r.Calls), int(r.Failed), int(r.Merchants), int(r.InputTokens), int(r.OutputTokens)}, err
}

// TestResult is one provider's answer to Test.
type TestResult struct {
	Provider   string
	OK         bool
	Error      string
	DurationMs int
}

// Test sends one made-up merchant to every configured provider.
func (s *Service) Test(ctx context.Context) ([]TestResult, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	q := dbq.New(s.pool)
	paths, names := testShape()
	valid := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		valid[p] = struct{}{}
	}
	var out []TestResult
	for _, p := range s.configured() {
		used, err := q.LlmCallsSince(ctx, s.dayStart())
		if err != nil {
			return nil, err
		}
		if int(used) >= MaxCallsPerDay.Get(s.settings) {
			out = append(out, TestResult{Provider: p.ID, Error: "daily_cap"})
			continue
		}
		start := s.now()
		_, err = s.attempt(ctx, q, p, "test", names, paths, valid)
		var db *dbError
		if errors.As(err, &db) {
			return nil, db.err
		}
		code := ""
		if err != nil {
			code = errCode(err)
		}
		ms := int(s.now().Sub(start).Milliseconds())
		out = append(out, TestResult{Provider: p.ID, OK: code == "", Error: code, DurationMs: ms})
	}
	return out, nil
}

// RunNow queues categorisation for every household's merchants never asked
// about. It refuses when no provider is configured, so the page can say why.
func (s *Service) RunNow(ctx context.Context) error {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return err
	}
	if len(s.Providers()) == 0 {
		return apperr.Conflict("no language model provider is configured")
	}
	q := dbq.New(s.pool)
	hhs, err := q.ListAllHouseholdIDs(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, h := range hhs {
			if _, err := s.jobs.InsertTx(ctx, tx, SuggestArgs{HouseholdID: h}, nil); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, "llm.run", audit.Target{Type: "llm", ID: "suggest"}, nil, map[string]any{"households": len(hhs)})
	})
}

const sweepBatch = 5000

// Sweepers prunes llm_call per retention.llm_call_days.
func Sweepers(pool dbq.DBTX) []jobs.Sweeper {
	q := dbq.New(pool)
	return []jobs.Sweeper{{
		Name: "llm_call",
		Days: RetentionLLMCallDays,
		Sweep: func(ctx context.Context, before time.Time) (int64, error) {
			return jobs.SweepInBatches(ctx, sweepBatch, func(ctx context.Context) (int64, error) {
				return q.DeleteLlmCallsBefore(ctx, dbq.DeleteLlmCallsBeforeParams{Before: before, BatchSize: sweepBatch})
			})
		},
	}}
}

// testShape is a made-up request about as big as a real one: a household's
// worth of category paths and a few merchants, so Test hits the same limits
// (schema size, tokens) that a real run does.
func testShape() (paths, names []string) {
	groups := []string{"Food", "Transport", "Home", "Health", "Fun", "Shopping", "Bills", "Travel"}
	for _, g := range groups {
		for i := 1; i <= 8; i++ {
			paths = append(paths, fmt.Sprintf("%s > Sub %d", g, i))
		}
	}
	names = []string{"BLUE DOOR COFFEE ROASTERS", "NORTHSIDE GAS BAR", "MAPLE LANE PHARMACY", "CORNER BAKERY", "RIVERSIDE CINEMA"}
	return paths, names
}
