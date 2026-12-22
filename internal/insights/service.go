// Package insights computes the numbers behind Home, Flow and Trends, and the
// list of months. Every total comes from the txn_part view; see docs/insights.md.
package insights

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Config is what the insights service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Blobs    blob.Store
	Jobs     *jobs.Client
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// DueStatements counts the statements a household should have uploaded by
	// now; Home's needsYou.dueStatements is 0 while it is nil (until T20).
	DueStatements func(ctx context.Context, household uuid.UUID) (int, error)
}

// Service is the insights feature. Handlers in internal/httpapi only map types onto it.
type Service struct {
	pool     *pgxpool.Pool
	settings *settings.Store
	blobs    blob.Store
	jobs     *jobs.Client
	now      func() time.Time

	dueStatements func(ctx context.Context, household uuid.UUID) (int, error)
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	return &Service{pool: c.Pool, settings: c.Settings, blobs: c.Blobs, jobs: c.Jobs, now: now, dueStatements: c.DueStatements}
}
