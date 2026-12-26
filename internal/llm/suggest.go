package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
)

// SuggestArgs is the job: ask about one household's new merchants.
type SuggestArgs struct {
	HouseholdID uuid.UUID `json:"household_id"`
}

// Kind names the job in River's tables.
func (SuggestArgs) Kind() string { return "llm.suggest" }

// InsertOpts keeps one job per household while one waits or runs.
func (SuggestArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{
		ByArgs: true,
		ByState: []rivertype.JobState{
			rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled,
		},
	}}
}

// Enqueue is the pipeline step after recurring: it schedules the job when a
// provider is configured, and does nothing otherwise.
func (s *Service) Enqueue(ctx context.Context, household uuid.UUID) error {
	if len(s.Providers()) == 0 {
		return nil
	}
	_, err := s.jobs.Insert(ctx, SuggestArgs{HouseholdID: household}, nil)
	return err
}

// errCap stops a run when today's request budget is spent.
var errCap = errors.New("daily cap reached")

// Suggest asks the providers about the household's merchants that were never
// asked about, in batches, until none are left, the day's cap is spent or
// every provider fails. Provider failures are recorded in llm_call and are
// not errors of the job (the next import or "Run now" tries again); only
// database failures are.
func (s *Service) Suggest(ctx context.Context, household uuid.UUID) error {
	provs := s.Providers()
	if len(provs) == 0 {
		return nil
	}
	q := dbq.New(s.pool)
	cats, err := q.LlmSuggestCategories(ctx, household)
	if err != nil {
		return err
	}
	paths, byPath := categoryPaths(cats)
	if len(paths) == 0 {
		return nil
	}
	valid := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		valid[p] = struct{}{}
	}
	stored := 0
	lastFull := false
	for batch := 0; ; batch++ {
		if batch > 0 && s.pause > 0 && lastFull {
			select {
			case <-time.After(s.pause):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		rows, err := q.LlmPendingMerchants(ctx, dbq.LlmPendingMerchantsParams{
			HouseholdID: household, SkipPattern: personToPersonPattern, MaxRows: int32(BatchSize.Get(s.settings)), //nolint:gosec // validated 1..200
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		names := make([]string, len(rows))
		for i, r := range rows {
			names[i] = MaskName(r.DisplayName)
		}
		answers, err := s.ask(ctx, provs, names, paths, valid)
		if errors.Is(err, errCap) {
			break
		}
		if err != nil {
			slog.WarnContext(ctx, "llm suggest stopped", "household", household, "reason", err.Error())
			break
		}
		at := s.now()
		err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
			tq := q.WithTx(tx)
			for i, r := range rows {
				p := dbq.LlmSetSuggestionParams{ID: r.ID, HouseholdID: household, At: &at}
				if a, ok := answers[i+1]; ok {
					id, c := byPath[a.Path], float32(a.Confidence)
					p.CategoryID, p.Confidence = &id, &c
				}
				if _, err := tq.LlmSetSuggestion(ctx, p); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		stored += len(rows)
		lastFull = len(rows) >= BatchSize.Get(s.settings)
	}
	slog.InfoContext(ctx, "llm suggest", "household", household, "merchants", stored)
	if stored > 0 && s.categorise != nil {
		return s.categorise(ctx, household)
	}
	return nil
}

// ask tries each provider in order until one returns a valid answer. Every
// attempt is recorded in llm_call and counts against the daily cap.
func (s *Service) ask(ctx context.Context, provs []Provider, names, paths []string, valid map[string]struct{}) (map[int]answer, error) {
	q := dbq.New(s.pool)
	last := errors.New("no provider answered")
	for _, p := range provs {
		used, err := q.LlmCallsSince(ctx, s.dayStart())
		if err != nil {
			return nil, err
		}
		if int(used) >= MaxCallsPerDay.Get(s.settings) {
			return nil, errCap
		}
		ans, err := s.attempt(ctx, q, p, "suggest", names, paths, valid)
		if err == nil {
			return ans, nil
		}
		var db *dbError
		if errors.As(err, &db) {
			return nil, db.err
		}
		last = fmt.Errorf("%s: %s", p.ID, errCode(err))
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, last
}

// dbError marks a failure to record a call, which stops the run.
type dbError struct{ err error }

func (e *dbError) Error() string { return e.err.Error() }

// attempt asks one provider, recording each request in llm_call. When the
// provider answers 400 to the strict-schema request (a model or endpoint that
// refuses the schema), it asks once more in plain JSON mode; the answer is
// validated as data either way.
func (s *Service) attempt(ctx context.Context, q *dbq.Queries, p Provider, purpose string, names, paths []string, valid map[string]struct{}) (map[int]answer, error) {
	for schema := true; ; schema = false {
		body, err := buildSuggestRequest(p.Model, names, paths, schema)
		if err != nil {
			return nil, err
		}
		start := s.now()
		content, u, ex, err := chat(ctx, s.hc, p, body)
		var ans map[int]answer
		if err == nil {
			ans, err = parseAnswer(content, len(names), valid)
		}
		code := ""
		if err != nil {
			code = errCode(err)
			if !schema {
				code += " (json mode)"
			}
		}
		ms := int(s.now().Sub(start).Milliseconds())
		s.calls.record(s.settings, p, callMeta{Time: start, Purpose: purpose, Usage: u, DurationMs: ms, Error: code}, body, ex)
		if rerr := q.LlmInsertCall(ctx, dbq.LlmInsertCallParams{
			Time: start, Provider: p.ID, Model: p.Model, Purpose: purpose, Items: int32(len(names)), //nolint:gosec // ≤200
			InputTokens: int32(u.In), OutputTokens: int32(u.Out), //nolint:gosec // token counts
			DurationMs: int32(ms), Error: code, //nolint:gosec // bounded by the client timeout
		}); rerr != nil {
			return nil, &dbError{rerr}
		}
		if err == nil {
			return ans, nil
		}
		var ce *callError
		if !schema || ctx.Err() != nil || !errors.As(err, &ce) || ce.code != "http_400" || s.capReached(ctx, q) {
			return nil, err
		}
	}
}

func (s *Service) capReached(ctx context.Context, q *dbq.Queries) bool {
	used, err := q.LlmCallsSince(ctx, s.dayStart())
	return err != nil || int(used) >= MaxCallsPerDay.Get(s.settings)
}

func errCode(err error) string {
	var ce *callError
	switch {
	case errors.As(err, &ce):
		return ce.Error()
	case errors.Is(err, errInvalidOutput):
		return "invalid_output"
	default:
		return "error"
	}
}

// categoryPaths turns the flat category list into "Parent > Child" paths.
func categoryPaths(rows []dbq.LlmSuggestCategoriesRow) ([]string, map[string]uuid.UUID) {
	byID := make(map[uuid.UUID]dbq.LlmSuggestCategoriesRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	var paths []string
	ids := map[string]uuid.UUID{}
	for _, r := range rows {
		parts := []string{r.Name}
		for cur, depth := r, 0; cur.ParentID != nil && depth < 6; depth++ {
			p, ok := byID[*cur.ParentID]
			if !ok {
				break
			}
			parts = append([]string{p.Name}, parts...)
			cur = p
		}
		path := strings.Join(parts, " > ")
		if _, dup := ids[path]; dup {
			continue
		}
		paths = append(paths, path)
		ids[path] = r.ID
	}
	return paths, ids
}

// Worker runs llm.suggest. It is registered before the job client exists and
// bound to the service afterwards (Config.Worker).
type Worker struct {
	river.WorkerDefaults[SuggestArgs]
	svc atomicService
}

// NewWorker returns an unbound worker.
func NewWorker() *Worker { return &Worker{} }

// Workers registers the worker; pass it in jobs.Deps.Workers.
func (w *Worker) Workers() func(*river.Workers) error {
	return func(ws *river.Workers) error { return river.AddWorkerSafely(ws, w) }
}

// Timeout bounds one run: many batches, each with its own client timeout.
func (*Worker) Timeout(*river.Job[SuggestArgs]) time.Duration { return 15 * time.Minute }

// Work asks about the household's new merchants.
func (w *Worker) Work(ctx context.Context, job *river.Job[SuggestArgs]) error {
	s := w.svc.Load()
	if s == nil {
		return errors.New("llm: worker not bound to a service")
	}
	return s.Suggest(ctx, job.Args.HouseholdID)
}

// AskAgain reopens the caller's household merchants that were asked about
// without getting a category (a fitting category may exist now) and queues a
// run. It returns how many were reopened. The run obeys the daily request cap
// and sends only what any run sends: merchant names and the category tree.
func (s *Service) AskAgain(ctx context.Context) (int, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return 0, err
	}
	if len(s.Providers()) == 0 {
		return 0, apperr.Conflict("no language model provider is configured")
	}
	var n int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		n, err = dbq.New(tx).LlmReopenUnmatched(ctx, dbq.LlmReopenUnmatchedParams{HouseholdID: hh, SkipPattern: personToPersonPattern})
		if err != nil || n == 0 {
			return err
		}
		_, err = s.jobs.InsertTx(ctx, tx, SuggestArgs{HouseholdID: hh}, nil)
		return err
	})
	return int(n), err
}
