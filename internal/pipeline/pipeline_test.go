package pipeline_test

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

type recorder struct {
	mu    sync.Mutex
	calls []string
	fail  map[string]int // step -> failures left
}

func (r *recorder) step(name string) pipeline.Step {
	return pipeline.Step{Name: name, Run: func(_ context.Context, hh uuid.UUID) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.calls = append(r.calls, name+":"+hh.String())
		if r.fail[name] > 0 {
			r.fail[name]--
			return errors.New("boom")
		}
		return nil
	}}
}

func (r *recorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

func start(t *testing.T, runner *pipeline.Runner) (*jobs.Client, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t)
	store, err := settings.NewStore(pool, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := jobs.New(jobs.Deps{Pool: pool, Settings: store, Workers: []func(*river.Workers) error{runner.Workers()}})
	if err != nil {
		t.Fatal(err)
	}
	return c, pool
}

func TestRegisterRejectsDuplicates(t *testing.T) {
	r := pipeline.NewRunner()
	rec := &recorder{}
	if err := r.Register(rec.step("a"), rec.step("b")); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(rec.step("a")); err == nil {
		t.Fatal("duplicate step accepted")
	}
	if err := r.Register(pipeline.Step{Name: "x"}); err == nil {
		t.Fatal("step without Run accepted")
	}
	if got := r.Names(); len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("Names = %v", got)
	}
}

func TestStepsRunInOrderAndFailureRetries(t *testing.T) {
	rec := &recorder{fail: map[string]int{"links": 1}}
	runner := pipeline.NewRunner()
	if err := runner.Register(rec.step("categorise"), rec.step("links"), rec.step("recurring")); err != nil {
		t.Fatal(err)
	}
	c, _ := start(t, runner)
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop(context.Background()) })

	hh := uuid.New()
	if err := pipeline.Enqueue(t.Context(), c, hh); err != nil {
		t.Fatal(err)
	}
	// First pass fails at links (recurring must not run); River's retry then
	// runs all three. River's first retry backoff is about a second.
	want := []string{"categorise", "links", "categorise", "links", "recurring"}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if got := rec.snapshot(); len(got) >= len(want) {
			for i, w := range want {
				if got[i] != w+":"+hh.String() {
					t.Fatalf("call %d = %s, want %s (all: %v)", i, got[i], w, got)
				}
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("pipeline did not finish: %v", rec.snapshot())
}

func TestEnqueueIsUniquePerHouseholdWhilePending(t *testing.T) {
	runner := pipeline.NewRunner()
	c, pool := start(t, runner) // not started: jobs stay available
	a, b := uuid.New(), uuid.New()
	for range 3 {
		if err := pipeline.Enqueue(t.Context(), c, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := pipeline.Enqueue(t.Context(), c, b); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'pipeline.after_import'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("%d jobs queued, want 2 (one per household)", n)
	}
}
