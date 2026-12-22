// Package pipeline runs the work that follows an import, on the whole
// household: categorise, then links, then recurring. Features contribute
// steps; this package owns the job that runs them in order.
//
// A step must be idempotent, work on the entire household, and never touch a
// field whose source is "user". One failing step fails the job so River
// retries it; steps already done run again, which idempotence makes safe.
package pipeline

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/a-jay98/ledgerlens/internal/jobs"
)

// Step is one named stage of the after-import pipeline.
type Step struct {
	Name string
	Run  func(ctx context.Context, household uuid.UUID) error
}

// AfterImportArgs is the job: run every step for one household.
type AfterImportArgs struct {
	HouseholdID uuid.UUID `json:"household_id"`
}

// Kind names the job in River's tables.
func (AfterImportArgs) Kind() string { return "pipeline.after_import" }

// InsertOpts keeps one job per household while one is waiting or running
// (River requires running among the unique states). An enqueue that arrives
// while a pass runs is therefore dropped; the import task (T05) must call
// Enqueue after its transaction commits and accept that a pass already
// running may have missed the new rows, or re-enqueue from a periodic check.
func (AfterImportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{UniqueOpts: river.UniqueOpts{
		ByArgs: true,
		ByState: []rivertype.JobState{
			rivertype.JobStateAvailable, rivertype.JobStatePending,
			rivertype.JobStateRunning, rivertype.JobStateRetryable, rivertype.JobStateScheduled,
		},
	}}
}

// Runner holds the steps and runs them as the job's worker. Steps are
// registered after the services that provide them exist, before the job
// client starts (the services need the client, the client needs this worker).
type Runner struct {
	mu    sync.RWMutex
	steps []Step
}

// NewRunner returns an empty runner.
func NewRunner() *Runner { return &Runner{} }

// Register appends steps. Names must be unique and set.
func (r *Runner) Register(steps ...Step) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range steps {
		if s.Name == "" || s.Run == nil {
			return fmt.Errorf("pipeline: step needs a name and a Run func")
		}
		if slices.ContainsFunc(r.steps, func(o Step) bool { return o.Name == s.Name }) {
			return fmt.Errorf("pipeline: step %q registered twice", s.Name)
		}
		r.steps = append(r.steps, s)
	}
	return nil
}

// Names lists the steps in run order.
func (r *Runner) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, len(r.steps))
	for i, s := range r.steps {
		out[i] = s.Name
	}
	return out
}

// Workers registers the job's worker; pass it in jobs.Deps.Workers.
func (r *Runner) Workers() func(*river.Workers) error {
	return func(w *river.Workers) error {
		return river.AddWorkerSafely(w, &worker{runner: r})
	}
}

type worker struct {
	river.WorkerDefaults[AfterImportArgs]
	runner *Runner
}

// Timeout bounds one pass.
func (*worker) Timeout(*river.Job[AfterImportArgs]) time.Duration { return 30 * time.Minute }

// Work runs the steps in order and stops at the first failure. The error
// names the step only; it never carries household data.
func (w *worker) Work(ctx context.Context, job *river.Job[AfterImportArgs]) error {
	w.runner.mu.RLock()
	steps := slices.Clone(w.runner.steps)
	w.runner.mu.RUnlock()
	for _, s := range steps {
		if err := s.Run(ctx, job.Args.HouseholdID); err != nil {
			return fmt.Errorf("pipeline step %s: %w", s.Name, err)
		}
	}
	return nil
}

// Enqueue schedules a pass for the household.
func Enqueue(ctx context.Context, c *jobs.Client, household uuid.UUID) error {
	_, err := c.Insert(ctx, AfterImportArgs{HouseholdID: household}, nil)
	return err
}

// EnqueueTx schedules a pass inside tx, so it exists only if the import that
// asks for it commits.
func EnqueueTx(ctx context.Context, c *jobs.Client, tx pgx.Tx, household uuid.UUID) error {
	_, err := c.InsertTx(ctx, tx, AfterImportArgs{HouseholdID: household}, nil)
	return err
}
