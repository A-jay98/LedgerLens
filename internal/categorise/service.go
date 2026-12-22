// Package categorise is a stub wired into the app; its task fills it in.
// See docs/architecture.md.
package categorise

import (
	"context"
	"time"

	"github.com/google/uuid"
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

// Service is the categorise feature. Its methods arrive with its task; handlers in
// internal/httpapi only map types onto it.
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

// Run is the categorise step of the after-import pipeline. It is a no-op until its
// task fills it in; when it does, it must work on the whole household, be
// idempotent and never touch a field whose source is "user".
func (s *Service) Run(_ context.Context, _ uuid.UUID) error { return nil }
