package host

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/a-jay98/ledgerlens/internal/control"
)

// Updater applies signed releases. One run at a time (flock on LockFile).
type Updater struct {
	Layout   Layout
	Runner   Runner
	Fetcher  Fetcher
	Verifier Verifier
	Health   Health
	Log      *slog.Logger
	Now      func() time.Time

	HealthTimeout  time.Duration // default 2m
	HealthInterval time.Duration // default 2s
}

func (u *Updater) now() time.Time {
	if u.Now != nil {
		return u.Now()
	}
	return time.Now()
}

func (u *Updater) control() control.Dir { return control.Dir{Path: u.Layout.ControlDir()} }

// Lock takes the updater lock, or fails if another run holds it.
func (u *Updater) Lock() (unlock func(), err error) {
	f, err := os.OpenFile(u.Layout.LockFile(), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { // #nosec G115 -- fd fits int
		_ = f.Close()
		return nil, errors.New("another update is running")
	}
	return func() { _ = f.Close() }, nil
}

// Run is the entry point of the systemd service: it executes pending requests
// (oldest first), then the scheduled check when auto-update is on and now is
// inside the window.
func (u *Updater) Run(ctx context.Context) error {
	unlock, err := u.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	dir := u.control()
	pending, err := dir.Pending()
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range pending {
		// Remove first: a request must never be replayed, even if we crash mid-way.
		if rmErr := dir.Remove(p.Name); rmErr != nil {
			errs = append(errs, rmErr)
			continue
		}
		if p.Err != nil {
			u.Log.Warn("discarded bad request entry", "name", fmt.Sprintf("%.64q", p.Name), "err", p.Err)
			continue
		}
		u.Log.Info("request", "verb", p.Verb, "by", p.Req.RequestedBy)
		if err := u.do(ctx, p.Verb, true); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) == 0 {
		set := dir.ReadSettings()
		if set.AutoUpdate && set.InWindow(u.now()) {
			if err := u.do(ctx, control.VerbUpdate, false); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// do runs one verb under the lock. manual is true for an explicit request.
func (u *Updater) do(ctx context.Context, v control.Verb, manual bool) error {
	switch v {
	case control.VerbUpdate:
		return u.update(ctx, manual)
	case control.VerbRollback:
		return u.rollback(ctx)
	case control.VerbRestart:
		return u.restart(ctx)
	}
	return fmt.Errorf("unknown verb %q", v)
}

// Do runs one verb under the updater lock (CLI entry for update|rollback|restart).
func (u *Updater) Do(ctx context.Context, v control.Verb) error {
	unlock, err := u.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	return u.do(ctx, v, true)
}

// report keeps status.json in step with the state file.
type report struct {
	u  *Updater
	st control.Status
}

func (u *Updater) begin(action string) (*report, State, error) {
	state, err := u.Layout.loadState()
	if err != nil {
		return nil, state, err
	}
	st, err := u.control().ReadStatus()
	if err != nil {
		st = control.Status{}
	}
	r := &report{u: u, st: st}
	r.st.State, r.st.Busy, r.st.Message = control.StateBusy, action, ""
	r.sync(state)
	r.save()
	return r, state, nil
}

func (r *report) sync(s State) {
	r.st.Current, r.st.Previous, r.st.BadDigest = s.Current, s.Previous, s.Bad
}

func (r *report) save() {
	if err := r.u.control().WriteStatus(r.st); err != nil {
		r.u.Log.Error("write status.json", "err", err)
	}
}

// finishQuiet records a no-op scheduled check without adding history, so the
// 15-minute checks cannot push real events out of the history.
func (r *report) finishQuiet(state State, msg string) {
	r.sync(state)
	r.st.Busy, r.st.Message, r.st.State = "", msg, control.StateIdle
	r.save()
}

// finish records the outcome. result is ok|failed|skipped.
func (r *report) finish(state State, action, tag, result, msg string) {
	r.sync(state)
	r.st.Busy, r.st.Message = "", msg
	r.st.State = control.StateIdle
	if result == "failed" {
		r.st.State = control.StateFailed
	}
	r.st.AddEvent(control.Event{At: r.u.now().UTC(), Action: action, Tag: tag, Result: result, Message: msg})
	r.save()
	r.u.Log.Info(action, "tag", tag, "result", result, "msg", msg)
}

var errUnhealthy = errors.New("not healthy")

func tagOf(r *control.Release) int {
	if r == nil {
		return 0
	}
	n, _ := tagNumber(r.Tag)
	return n
}

// Reapply recreates the stack from the current compose.yaml and .env (after
// `install` changed them) without changing the release.
func (u *Updater) Reapply(ctx context.Context) error {
	return u.compose(ctx, nil, "up", "-d", "--remove-orphans")
}

func (u *Updater) installed() error {
	if _, err := os.Stat(u.Layout.ComposeFile()); err != nil {
		return errNotInstalled
	}
	return nil
}

func (u *Updater) update(ctx context.Context, manual bool) error {
	if err := u.installed(); err != nil {
		return err
	}
	r, state, err := u.begin("update")
	if err != nil {
		return err
	}
	fail := func(tag string, err error) error {
		r.finish(state, "update", tag, "failed", err.Error())
		return err
	}
	rel, err := u.Fetcher.Latest(ctx)
	if err != nil {
		return fail("", fmt.Errorf("check for updates: %w", err))
	}
	r.st.LastCheck, r.st.Available = u.now().UTC(), &rel
	skip := func(msg string) error {
		if manual {
			r.finish(state, "update", rel.Tag, "skipped", msg)
		} else {
			r.finishQuiet(state, msg)
		}
		return nil
	}
	if state.Current != nil && state.Current.Digest == rel.Digest {
		return skip("already up to date")
	}
	if state.IsBad(rel.Digest) && !manual {
		return skip("release previously failed its health check")
	}
	// Refuse downgrades and replays: the release number must beat everything
	// deployed so far (the high-water mark also covers the first install after a wipe of Current).
	next, _ := tagNumber(rel.Tag)
	if floor := max(state.MaxTag, tagOf(state.Current)); next <= floor {
		return skip(fmt.Sprintf("latest %s is not newer than r%d", rel.Tag, floor))
	}
	if err := u.Verifier.Verify(ctx, rel); err != nil {
		return fail(rel.Tag, err)
	}
	// Fetch the image before touching anything: a registry problem must not cost a stop.
	if _, err := u.Runner.Run(ctx, Cmd{Name: "docker", Args: []string{"pull", "--quiet", imageRef(rel)}}); err != nil {
		return fail(rel.Tag, fmt.Errorf("pull image: %w", err))
	}
	if state.Current != nil {
		if err := u.snapshot(ctx, rel.Tag); err != nil {
			return fail(rel.Tag, fmt.Errorf("pre-update snapshot: %w", err))
		}
	}
	if err := u.deploy(ctx, rel); err != nil {
		u.revert(ctx, state)
		// Only a release that came up wrong is condemned; a docker or network
		// hiccup is retried at the next check.
		if errors.Is(err, errUnhealthy) {
			state.markBad(rel.Digest)
			_ = u.Layout.saveState(state)
		}
		return fail(rel.Tag, fmt.Errorf("%s failed, restored previous: %w", rel.Tag, err))
	}
	state.Previous, state.Current = state.Current, &rel
	state.MaxTag = max(state.MaxTag, next)
	if err := u.Layout.saveState(state); err != nil {
		return fail(rel.Tag, err)
	}
	r.st.Available = nil
	r.finish(state, "update", rel.Tag, "ok", "updated to "+rel.Tag)
	return nil
}

func (u *Updater) rollback(ctx context.Context) error {
	if err := u.installed(); err != nil {
		return err
	}
	r, state, err := u.begin("rollback")
	if err != nil {
		return err
	}
	if state.Previous == nil {
		r.finish(state, "rollback", "", "failed", "no previous release")
		return errors.New("no previous release to roll back to")
	}
	from, to := state.Current, *state.Previous
	if err := u.deploy(ctx, to); err != nil {
		u.revert(ctx, state)
		r.finish(state, "rollback", to.Tag, "failed", err.Error())
		return err
	}
	if from != nil {
		state.markBad(from.Digest) // do not auto-update straight back into it
	}
	state.Current, state.Previous = &to, from
	if err := u.Layout.saveState(state); err != nil {
		r.finish(state, "rollback", to.Tag, "failed", err.Error())
		return err
	}
	r.finish(state, "rollback", to.Tag, "ok", "rolled back to "+to.Tag)
	return nil
}

func (u *Updater) restart(ctx context.Context) error {
	if err := u.installed(); err != nil {
		return err
	}
	r, state, err := u.begin("restart")
	if err != nil {
		return err
	}
	if err := u.compose(ctx, nil, "restart"); err != nil {
		r.finish(state, "restart", "", "failed", err.Error())
		return err
	}
	r.finish(state, "restart", "", "ok", "restarted")
	return nil
}

// deploy points .env at rel, brings the stack up (migrate runs first via
// depends_on) and waits for /api/health to report rel's commit.
func (u *Updater) deploy(ctx context.Context, rel control.Release) error {
	if err := setEnv(u.Layout.EnvFile(), "LEDGERLENS_IMAGE", imageRef(rel), 0o644); err != nil {
		return err
	}
	if err := u.compose(ctx, nil, "up", "-d", "--remove-orphans"); err != nil {
		return err
	}
	return u.waitHealthy(ctx, rel.Commit)
}

// revert restores the image recorded in state.Current and restarts it.
// Best effort: its errors are logged, the caller reports the original failure.
func (u *Updater) revert(ctx context.Context, state State) {
	if state.Current == nil {
		u.Log.Error("nothing to revert to")
		return
	}
	// Use a fresh context: ctx may be what expired.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancel()
	if err := setEnv(u.Layout.EnvFile(), "LEDGERLENS_IMAGE", imageRef(*state.Current), 0o644); err != nil {
		u.Log.Error("revert .env", "err", err)
		return
	}
	if err := u.compose(rctx, nil, "up", "-d", "--remove-orphans"); err != nil {
		u.Log.Error("revert compose up", "err", err)
		return
	}
	if err := u.waitHealthy(rctx, state.Current.Commit); err != nil {
		u.Log.Error("reverted release is not healthy", "err", err)
	}
}

func (u *Updater) waitHealthy(ctx context.Context, wantCommit string) error {
	timeout, every := u.HealthTimeout, u.HealthInterval
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	if every == 0 {
		every = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last error
	for {
		commit, err := u.Health.Commit(ctx)
		switch {
		case err == nil && commit == wantCommit:
			return nil
		case err == nil:
			last = fmt.Errorf("running commit %.12s, want %.12s", commit, wantCommit)
		default:
			last = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w within %s: %w", errUnhealthy, timeout, last)
		case <-time.After(every):
		}
	}
}

func (u *Updater) compose(ctx context.Context, out *os.File, args ...string) error {
	c := Cmd{Name: "docker", Args: append([]string{
		"compose", "-p", ComposeProject, "--project-directory", u.Layout.Root, "-f", u.Layout.ComposeFile(),
	}, args...)}
	if out != nil {
		c.Stdout = out
	}
	_, err := u.Runner.Run(ctx, c)
	return err
}

// snapshot writes a pg_dump of the database to SnapshotsDir and prunes old ones.
func (u *Updater) snapshot(ctx context.Context, tag string) (err error) {
	if err := os.MkdirAll(u.Layout.SnapshotsDir(), 0o700); err != nil {
		return err
	}
	name := fmt.Sprintf("pre-%s-%s.dump", tag, u.now().UTC().Format("20060102T150405Z"))
	final := filepath.Join(u.Layout.SnapshotsDir(), name)
	part := final + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- snapshot path under the state dir
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		if err != nil {
			_ = os.Remove(part)
		}
	}()
	if err = u.compose(ctx, f, "exec", "-T", "postgres", "pg_dump", "-U", "ledgerlens", "-Fc", "ledgerlens"); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = os.Rename(part, final); err != nil {
		return err
	}
	return pruneSnapshots(u.Layout.SnapshotsDir(), SnapshotsToKeep)
}

func pruneSnapshots(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var dumps []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pre-") && strings.HasSuffix(e.Name(), ".dump") {
			dumps = append(dumps, e.Name())
		}
	}
	// The name embeds a sortable UTC timestamp after the tag, so sort by mtime instead.
	mtime := func(n string) time.Time {
		fi, err := os.Stat(filepath.Join(dir, n))
		if err != nil {
			return time.Time{}
		}
		return fi.ModTime()
	}
	sort.Slice(dumps, func(i, j int) bool { return mtime(dumps[i]).After(mtime(dumps[j])) })
	for _, n := range dumps[min(keep, len(dumps)):] {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			return err
		}
	}
	return nil
}
