// Package categorise decides each transaction's kind, category, person and
// Review reason: the after-import pipeline's first step.
package categorise

import (
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Config is what the categorise service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Blobs    blob.Store
	Jobs     *jobs.Client
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Service is the categorise feature.
type Service struct {
	pool     *pgxpool.Pool
	settings *settings.Store
	blobs    blob.Store
	jobs     *jobs.Client
	now      func() time.Time
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	return &Service{pool: c.Pool, settings: c.Settings, blobs: c.Blobs, jobs: c.Jobs, now: now}
}
