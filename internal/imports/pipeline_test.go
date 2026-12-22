package imports_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/pipeline"
)

// A statement committed while the after-import pass is running must still be
// processed by a later pass. River drops an enqueue that is unique while
// running, so the pipeline runs every commit's job and lets a pass cover the
// ones queued behind it. This runs the real worker path: upload, import.parse
// job, commit, pipeline job.
func TestCommitDuringRunningPipelinePassIsProcessedAfterwards(t *testing.T) {
	e := newEnv(t)

	var mu sync.Mutex
	var seen []int // transactions visible to each pass
	entered := make(chan struct{}, 8)
	release := make(chan struct{})
	step := pipeline.Step{Name: "probe", Run: func(ctx context.Context, hh uuid.UUID) error {
		var n int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM txn WHERE household_id = $1`, hh).Scan(&n); err != nil {
			return err
		}
		mu.Lock()
		seen = append(seen, n)
		first := len(seen) == 1
		mu.Unlock()
		entered <- struct{}{}
		if first {
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}}
	if err := e.steps.Register(step); err != nil {
		t.Fatal(err)
	}
	e.parse.Bind(e.svc)
	if err := e.jobs.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.jobs.Stop(context.Background()) })

	e.upload(october(""))
	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("the first pass never started")
	}

	// The pass is running (blocked). A second statement commits now.
	nov := fx{
		institution: "Testbank", last4: "1234", kind: "credit", start: "2026-11-01", end: "2026-11-30",
		closing: c(-10000 - 700), lines: []string{"2026-11-03 -700 BAKERY"},
	}
	e.upload(nov)
	deadline := time.Now().Add(30 * time.Second)
	for e.txns() < 4 {
		if time.Now().After(deadline) {
			t.Fatalf("the second import never committed (%d txns)", e.txns())
		}
		time.Sleep(25 * time.Millisecond)
	}
	close(release)

	select {
	case <-entered:
	case <-time.After(30 * time.Second):
		t.Fatal("no second pass ran for the commit made during the first")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0] != 3 || seen[1] != 4 {
		t.Fatalf("passes saw %v transactions, want [3 4]: the second pass must see the second statement", seen)
	}
}
