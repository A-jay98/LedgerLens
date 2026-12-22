package imports

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/a-jay98/ledgerlens/internal/settings"
)

// OCRFlag switches reading scanned PDFs on and off. With it off, a PDF without
// a text layer is held as unreadable, as before OCR existed.
var OCRFlag = settings.Define(settings.Def[bool]{
	Key: "flag.ocr", Default: true,
	Description: "Read scanned statements (PDFs without text) with OCR. Uses CPU for a few minutes per file.",
})

// OCRQueue is the River queue for import.ocr. One worker: tesseract is
// CPU-heavy and a small home server has few cores, so scans are read one at a time.
const OCRQueue = "ocr"

// OCRQueues returns the queue configuration for jobs.Deps.Queues; without it
// import.ocr jobs are queued and never run.
func OCRQueues() map[string]river.QueueConfig {
	return map[string]river.QueueConfig{OCRQueue: {MaxWorkers: 1}}
}

// OCRTimeout is the longest an import.ocr job may run. The extractor's own
// limit (statement.DefaultOCRTimeout) is shorter, so a slow scan is recorded
// on the import instead of being retried.
const OCRTimeout = 10 * time.Minute

// OCRArgs is the import.ocr job. It carries ids only.
type OCRArgs struct {
	HouseholdID uuid.UUID `json:"household_id"`
	ImportID    uuid.UUID `json:"import_id"`
}

// Kind names the job in River's tables.
func (OCRArgs) Kind() string { return "import.ocr" }

// InsertOpts puts the job on the OCR queue, once per import while pending.
func (OCRArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{
		Queue: OCRQueue, MaxAttempts: 3,
		// Live states only: a completed job must not swallow the job a retry
		// of the same import needs.
		UniqueOpts: river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{
			rivertype.JobStateAvailable, rivertype.JobStatePending, rivertype.JobStateRunning,
			rivertype.JobStateRetryable, rivertype.JobStateScheduled,
		}},
	}
}

type ocrWorker struct {
	river.WorkerDefaults[OCRArgs]
	runner *Runner
}

func (*ocrWorker) Timeout(*river.Job[OCRArgs]) time.Duration { return OCRTimeout }

func (w *ocrWorker) Work(ctx context.Context, job *river.Job[OCRArgs]) error {
	svc := w.runner.service()
	if svc == nil {
		return errors.New("imports: worker not bound to a service")
	}
	err := svc.ProcessOCR(ctx, job.Args.HouseholdID, job.Args.ImportID)
	if err != nil && job.Attempt >= job.MaxAttempts && ctx.Err() == nil {
		// Out of retries: say so on the import instead of leaving it queued.
		if herr := svc.holdQueued(ctx, job.Args.HouseholdID, job.Args.ImportID, StatusFailed, ProblemUnreadable,
			"Reading the scan failed. Retry the import."); herr != nil {
			return herr
		}
		return nil
	}
	return err
}

func (s *Service) ocrEnabled() bool {
	return s.ocr != nil && (s.settings == nil || OCRFlag.Get(s.settings))
}
