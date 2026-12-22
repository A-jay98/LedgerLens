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
	c, err := jobs.New(jobs.Deps{Pool: pool, Settings: store, Workers: []func(*river.Workers) error{runner.Workers()}, Queues: pipeline.Queues()})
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

// gate is a step that blocks its first call until released, so a test can
// act while a pass is running.
type gate struct {
	mu      sync.Mutex
	runs    int
	entered chan struct{}
	release chan struct{}
}

func newGate() *gate { return &gate{entered: make(chan struct{}, 16), release: make(chan struct{})} }

func (g *gate) step() pipeline.Step {
	return pipeline.Step{Name: "gate", Run: func(ctx context.Context, _ uuid.UUID) error {
		g.mu.Lock()
		g.runs++
		first := g.runs == 1
		g.mu.Unlock()
		g.entered <- struct{}{}
		if first {
			select {
			case <-g.release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}}
}

func (g *gate) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.runs
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// A commit that happens while a pass is running must still be processed
// afterwards: River would have dropped the enqueue had the job been unique
// while running. Several commits during the pass collapse into one more pass.
func TestCommitDuringRunningPassIsProcessedAfterwards(t *testing.T) {
	g := newGate()
	runner := pipeline.NewRunner()
	if err := runner.Register(g.step()); err != nil {
		t.Fatal(err)
	}
	c, pool := start(t, runner)
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop(context.Background()) })

	hh := uuid.New()
	if err := pipeline.Enqueue(t.Context(), c, hh); err != nil {
		t.Fatal(err)
	}
	<-g.entered // first pass is now running, blocked

	// Three "commits" while it runs, through the transactional path the
	// import commit uses.
	for range 3 {
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if err := pipeline.EnqueueTx(t.Context(), c, tx, hh); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	close(g.release)

	waitFor(t, "second pass", func() bool { return g.count() >= 2 })
	// Give a wrongly uncoalesced third and fourth pass time to show up.
	time.Sleep(1500 * time.Millisecond)
	if got := g.count(); got != 2 {
		t.Fatalf("%d passes, want 2 (running pass + one that covers the three commits)", got)
	}
	var waiting int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'pipeline.after_import' AND state NOT IN ('completed', 'cancelled')`).Scan(&waiting); err != nil {
		t.Fatal(err)
	}
	if waiting != 0 {
		t.Fatalf("%d passes still waiting", waiting)
	}
}

// A job whose transaction rolled back never runs a pass.
func TestEnqueueTxRolledBackRunsNothing(t *testing.T) {
	g := newGate()
	g.runs = 1 // never block
	runner := pipeline.NewRunner()
	if err := runner.Register(g.step()); err != nil {
		t.Fatal(err)
	}
	c, pool := start(t, runner)
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop(context.Background()) })
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := pipeline.EnqueueTx(t.Context(), c, tx, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	if got := g.count(); got != 1 {
		t.Fatalf("a rolled-back enqueue ran a pass (%d runs)", got)
	}
}

// Coalescing is per household: another household's waiting pass stays.
func TestCoalescingKeepsOtherHouseholds(t *testing.T) {
	g := newGate()
	runner := pipeline.NewRunner()
	if err := runner.Register(g.step()); err != nil {
		t.Fatal(err)
	}
	c, _ := start(t, runner)
	if err := c.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop(context.Background()) })
	a, b := uuid.New(), uuid.New()
	if err := pipeline.Enqueue(t.Context(), c, a); err != nil {
		t.Fatal(err)
	}
	<-g.entered
	for _, hh := range []uuid.UUID{a, a, b} {
		if err := pipeline.Enqueue(t.Context(), c, hh); err != nil {
			t.Fatal(err)
		}
	}
	close(g.release)
	// first pass (a), then one for a (covering both a's), then one for b.
	waitFor(t, "three passes", func() bool { return g.count() >= 3 })
	time.Sleep(1500 * time.Millisecond)
	if got := g.count(); got != 3 {
		t.Fatalf("%d passes, want 3", got)
	}
}
