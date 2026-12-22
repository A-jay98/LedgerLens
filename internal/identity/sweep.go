package identity

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/jobs"
)

const sweepBatch = 5000

// Sweepers delete sessions that expired or were revoked more than
// retention.expired_auth_days ago. Abandoned ceremonies are pruned as new
// ones start.
func Sweepers(pool *pgxpool.Pool) []jobs.Sweeper {
	q := dbq.New(pool)
	return []jobs.Sweeper{{
		Name: "session",
		Days: RetentionExpiredAuthDays,
		Sweep: func(ctx context.Context, before time.Time) (int64, error) {
			return jobs.SweepInBatches(ctx, sweepBatch, func(ctx context.Context) (int64, error) {
				return q.DeleteSessionsBefore(ctx, dbq.DeleteSessionsBeforeParams{Before: before, BatchSize: sweepBatch})
			})
		},
	}}
}
