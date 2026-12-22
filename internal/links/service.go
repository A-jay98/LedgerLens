// Package links ties together the transactions that are one event: a refund
// and its purchase, the two halves of a transfer, a card payment and the
// payment it settles. The after-import step finds them; the user confirms,
// rejects or adds them by hand.
package links

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Config is what the links service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Blobs    blob.Store
	Jobs     *jobs.Client
	// Categorise re-runs the categorise step for a household. Rejecting a
	// link uses it to give the freed transactions their kind and category
	// back. Optional.
	Categorise func(ctx context.Context, household uuid.UUID) error
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Service is the links feature. Its methods arrive with its task; handlers in
// internal/httpapi only map types onto it.
type Service struct {
	pool     *pgxpool.Pool
	settings *settings.Store
	blobs    blob.Store
	jobs     *jobs.Client
	recat    func(ctx context.Context, household uuid.UUID) error
	now      func() time.Time
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	return &Service{pool: c.Pool, settings: c.Settings, blobs: c.Blobs, jobs: c.Jobs, recat: c.Categorise, now: now}
}
