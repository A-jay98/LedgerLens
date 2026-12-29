package orders

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
)

// ReceiptQueue is the River queue for receipt.read: one at a time, because
// reading is CPU-heavy, and apart from the scans of statements, which can take
// minutes while someone waits for their receipt.
const ReceiptQueue = "receipt"

// ReceiptQueues returns the queue configuration for jobs.Deps.Queues.
func ReceiptQueues() map[string]river.QueueConfig {
	return map[string]river.QueueConfig{ReceiptQueue: {MaxWorkers: 1}}
}

// ReceiptArgs is the receipt.read job. It carries ids only.
type ReceiptArgs struct {
	HouseholdID uuid.UUID `json:"household_id"`
	ReceiptID   uuid.UUID `json:"receipt_id"`
}

// Kind names the job in River's tables.
func (ReceiptArgs) Kind() string { return "receipt.read" }

// InsertOpts allows a retry for infrastructure trouble; a file that cannot be
// read is recorded on the receipt instead.
func (ReceiptArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: ReceiptQueue, MaxAttempts: 3}
}

// ReceiptRunner is the receipt.read worker, bound to the service once both exist.
type ReceiptRunner struct {
	mu  sync.RWMutex
	svc *Service
}

// NewReceiptRunner returns an unbound runner.
func NewReceiptRunner() *ReceiptRunner { return &ReceiptRunner{} }

// Bind connects the runner to the service.
func (r *ReceiptRunner) Bind(s *Service) {
	r.mu.Lock()
	r.svc = s
	r.mu.Unlock()
}

// Workers registers the worker; pass it in jobs.Deps.Workers.
func (r *ReceiptRunner) Workers() func(*river.Workers) error {
	return func(w *river.Workers) error { return river.AddWorkerSafely(w, &receiptWorker{runner: r}) }
}

type receiptWorker struct {
	river.WorkerDefaults[ReceiptArgs]
	runner *ReceiptRunner
}

func (*receiptWorker) Timeout(*river.Job[ReceiptArgs]) time.Duration { return 10 * time.Minute }

func (w *receiptWorker) Work(ctx context.Context, job *river.Job[ReceiptArgs]) error {
	w.runner.mu.RLock()
	svc := w.runner.svc
	w.runner.mu.RUnlock()
	if svc == nil {
		return errors.New("orders: receipt worker not bound to a service")
	}
	err := svc.ReadReceipt(ctx, job.Args.HouseholdID, job.Args.ReceiptID)
	if err != nil && job.Attempt >= job.MaxAttempts && ctx.Err() == nil {
		// Out of retries: say so on the receipt instead of leaving it "reading".
		return errors.Join(err, svc.failReceipt(ctx, job.Args.HouseholdID, job.Args.ReceiptID, problemUnreadable))
	}
	return err
}

func (s *Service) enqueueReceipt(ctx context.Context, tx pgx.Tx, household, id uuid.UUID) error {
	if s.jobs == nil {
		return nil
	}
	if _, err := s.jobs.InsertTx(ctx, tx, ReceiptArgs{HouseholdID: household, ReceiptID: id}, nil); err != nil {
		return fmt.Errorf("enqueue receipt.read: %w", err)
	}
	return nil
}
