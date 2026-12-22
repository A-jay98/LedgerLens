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
	"encoding/json"
	"fmt"
	"log/slog"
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

// Queue is the River queue the pass runs on. It has one worker, so passes
// never overlap: a step may assume nothing else is running the pipeline.
const Queue = "pipeline"

// Queues returns the queue configuration the job client must be built with
// (jobs.Deps.Queues); without it passes are queued and never run.
func Queues() map[string]river.QueueConfig {
	return map[string]river.QueueConfig{Queue: {MaxWorkers: 1}}
}

// InsertOpts puts the job on the pipeline queue. There is deliberately no
// River uniqueness: River requires "running" among the unique states, so an
// enqueue made while a pass runs would be dropped and rows committed after
// that pass read its input would wait for the next unrelated trigger. Instead
// every commit inserts its own job and a pass cancels the same household's
// waiting jobs when it starts (see Work); whatever those jobs were asked to
// cover committed before the pass reads, so one pass covers them all.
func (AfterImportArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: Queue}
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
//
// Before it reads anything it cancels the household's other waiting jobs: a
// job is visible only once the transaction that inserted it committed, so
// whatever it was asked to cover is already readable by the steps below.
// Jobs inserted later are not cancelled and run as the next pass.
func (w *worker) Work(ctx context.Context, job *river.Job[AfterImportArgs]) error {
	coalesce(ctx, job)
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

// coalesce cancels the other waiting passes for the job's household. It is
// best effort: a failure only costs a redundant pass.
func coalesce(ctx context.Context, job *river.Job[AfterImportArgs]) {
	c, err := river.ClientFromContextSafely[pgx.Tx](ctx)
	if err != nil {
		return
	}
	res, err := c.JobList(ctx, river.NewJobListParams().
		Kinds(AfterImportArgs{}.Kind()).
		States(rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateScheduled, rivertype.JobStateRetryable).
		First(1000))
	if err != nil {
		slog.WarnContext(ctx, "pipeline: list waiting passes", "err", err)
		return
	}
	for _, other := range res.Jobs {
		if other.ID == job.ID {
			continue
		}
		var args AfterImportArgs
		if json.Unmarshal(other.EncodedArgs, &args) != nil || args.HouseholdID != job.Args.HouseholdID {
			continue
		}
		if _, err := c.JobCancel(ctx, other.ID); err != nil {
			slog.WarnContext(ctx, "pipeline: cancel waiting pass", "err", err)
		}
	}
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
