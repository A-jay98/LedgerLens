// Package imports turns an uploaded statement file into ledger transactions,
// and refuses to when the numbers do not add up.
//
// The flow, as an import's status:
//
//	upload  -> queued ----------------------------------------------+
//	             | job import.parse                                 |
//	             v                                                  |
//	   extract -> best parser -> parse -> stage lines -> match account
//	             -> balances -> gate -> overlap -> commit            |
//	             |                                                  |
//	             +-> needs_input (problem says what) <- resolve ----+
//	             +-> unbalanced  (nothing in the ledger) <- resolve / force
//	             +-> failed      (a code; never a retry loop) <- retry
//	             +-> committed   <- discard (removes its transactions)
//
// The ledger is only touched by commit, in one transaction under a
// per-account advisory lock: the gate (opening + sum of lines = closing, to
// the cent), the overlap check and the fingerprint dedupe all run inside it,
// so two imports of one account cannot interleave. See docs/imports.md.
package imports

import (
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/statement"
)

// MaxUploadBytes is the largest statement file accepted.
const MaxUploadBytes = 20 << 20

// maxLines bounds one statement; a parser returning more is wrong.
const maxLines = 20000

// Config is what the imports service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Blobs    blob.Store
	Jobs     *jobs.Client
	// Registry picks the parser. Empty when nil: every layout is unknown.
	Registry *statement.Registry
	// Extractor reads uploaded files. When nil nothing can be read and
	// uploads end as failed/unreadable.
	Extractor statement.Extractor
	// OCR reads PDFs that have pages without text (statement.OCRExtractor
	// around the same base extractor). When nil, scans are held as unreadable.
	OCR statement.Extractor
	// Redact masks a document for sharing a layout (statement.Redact). When
	// nil the redacted download is not available.
	Redact func(statement.Document) string
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Service is the imports feature; handlers in internal/httpapi only map
// types onto it.
type Service struct {
	pool      *pgxpool.Pool
	settings  *settings.Store
	blobs     blob.Store
	jobs      *jobs.Client
	registry  *statement.Registry
	extractor statement.Extractor
	ocr       statement.Extractor
	redact    func(statement.Document) string
	now       func() time.Time
	q         *dbq.Queries
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	reg := c.Registry
	if reg == nil {
		reg = statement.NewRegistry()
	}
	return &Service{
		pool: c.Pool, settings: c.Settings, blobs: c.Blobs, jobs: c.Jobs,
		registry: reg, extractor: c.Extractor, ocr: c.OCR, redact: c.Redact, now: now,
		q: dbq.New(c.Pool),
	}
}

// Runner is the import.parse worker. The service needs the job client and the
// client needs the worker, so the worker is registered first and bound to the
// service once both exist.
type Runner struct {
	mu  sync.RWMutex
	svc *Service
}

// NewRunner returns an unbound runner.
func NewRunner() *Runner { return &Runner{} }

// Bind connects the runner to the service.
func (r *Runner) Bind(s *Service) {
	r.mu.Lock()
	r.svc = s
	r.mu.Unlock()
}

func (r *Runner) service() *Service {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.svc
}
