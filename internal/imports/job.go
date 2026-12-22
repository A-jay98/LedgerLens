package imports

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// ParseArgs is the import.parse job. It carries ids only.
type ParseArgs struct {
	HouseholdID uuid.UUID `json:"household_id"`
	ImportID    uuid.UUID `json:"import_id"`
}

// Kind names the job in River's tables.
func (ParseArgs) Kind() string { return "import.parse" }

// InsertOpts allows a few attempts: a job that only hit infrastructure
// trouble is retried, whereas a parse that fails is recorded on the import and
// the job succeeds.
func (ParseArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 6} }

// Workers registers the worker; pass it in jobs.Deps.Workers.
func (r *Runner) Workers() func(*river.Workers) error {
	return func(w *river.Workers) error {
		if err := river.AddWorkerSafely(w, &worker{runner: r}); err != nil {
			return err
		}
		return river.AddWorkerSafely(w, &ocrWorker{runner: r})
	}
}

type worker struct {
	river.WorkerDefaults[ParseArgs]
	runner *Runner
}

func (*worker) Timeout(*river.Job[ParseArgs]) time.Duration { return 5 * time.Minute }

func (w *worker) Work(ctx context.Context, job *river.Job[ParseArgs]) error {
	svc := w.runner.service()
	if svc == nil {
		return errors.New("imports: worker not bound to a service")
	}
	return svc.Process(ctx, job.Args.HouseholdID, job.Args.ImportID)
}

// enqueueParse inserts the job in tx, so it exists only if the change that
// asks for it commits.
func (s *Service) enqueueParse(ctx context.Context, tx pgx.Tx, hh, id uuid.UUID) error {
	if s.jobs == nil {
		return nil
	}
	if _, err := s.jobs.InsertTx(ctx, tx, ParseArgs{HouseholdID: hh, ImportID: id}, nil); err != nil {
		return fmt.Errorf("enqueue import.parse: %w", err)
	}
	return nil
}
