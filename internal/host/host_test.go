package host

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-jay98/ledgerlens/internal/control"
)

// fakeRunner records every command and can fail chosen ones.
type fakeRunner struct {
	calls []string
	fail  func(c Cmd) error
	onRun func(c Cmd)
}

func (f *fakeRunner) Run(_ context.Context, c Cmd) (string, error) {
	f.calls = append(f.calls, c.String())
	if f.onRun != nil {
		f.onRun(c)
	}
	if c.Stdout != nil && strings.Contains(c.String(), "pg_dump") {
		_, _ = io.WriteString(c.Stdout, "DUMP")
	}
	if f.fail != nil {
		return "", f.fail(c)
	}
	return "", nil
}

func (f *fakeRunner) index(sub string) int {
	for i, c := range f.calls {
		if strings.Contains(c, sub) {
			return i
		}
	}
	return -1
}

type fakeFetcher struct {
	rel control.Release
	err error
}

func (f fakeFetcher) Latest(context.Context) (control.Release, error) { return f.rel, f.err }

type fakeVerifier struct{ err error }

func (f fakeVerifier) Verify(context.Context, control.Release) error { return f.err }

// fakeHealth reports whatever commit the last `compose up` deployed, unless broken.
type fakeHealth struct {
	broken  func(commit string) bool
	byImage map[string]string // image ref -> commit
	env     string
}

func (h *fakeHealth) Commit(context.Context) (string, error) {
	img := getEnv(h.env, "LEDGERLENS_IMAGE")
	c := h.byImage[img]
	if h.broken != nil && h.broken(c) {
		return "", errors.New("connection refused")
	}
	return c, nil
}

func rel(n, c string) control.Release {
	return control.Release{
		Tag: "r" + n, Commit: strings.Repeat(c, 40), Image: ImageRepo,
		Digest: "sha256:" + strings.Repeat(c, 64),
	}
}

type rig struct {
	u  *Updater
	r  *fakeRunner
	f  *fakeFetcher
	v  *fakeVerifier
	h  *fakeHealth
	l  Layout
	ct control.Dir
}

func newRig(t *testing.T) *rig {
	t.Helper()
	root := t.TempDir()
	l := Layout{Root: filepath.Join(root, "opt"), StateDir: filepath.Join(root, "var"), BinPath: filepath.Join(root, "bin"), SystemdDir: filepath.Join(root, "systemd")}
	for _, d := range []string{l.Root, l.StateDir, l.SnapshotsDir(), filepath.Join(l.ControlDir(), "requests"), filepath.Join(l.ControlDir(), "app")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(l.ComposeFile(), []byte("name: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, f, v := &fakeRunner{}, &fakeFetcher{}, &fakeVerifier{}
	h := &fakeHealth{env: l.EnvFile(), byImage: map[string]string{}}
	u := &Updater{
		Layout: l, Runner: r, Fetcher: f, Verifier: v, Health: h,
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:           func() time.Time { return time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC) },
		HealthTimeout: 50 * time.Millisecond, HealthInterval: 5 * time.Millisecond,
	}
	return &rig{u: u, r: r, f: f, v: v, h: h, l: l, ct: control.Dir{Path: l.ControlDir()}}
}

// deployed marks rel as the running release (state, .env, health map).
func (g *rig) deployed(t *testing.T, rl control.Release) {
	t.Helper()
	g.h.byImage[imageRef(rl)] = rl.Commit
	if err := setEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE", imageRef(rl), 0o644); err != nil {
		t.Fatal(err)
	}
	st, _ := g.l.loadState()
	st.Current = &rl
	if err := g.l.saveState(st); err != nil {
		t.Fatal(err)
	}
}

func (g *rig) state(t *testing.T) State {
	t.Helper()
	s, err := g.l.loadState()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestUpdateHappyPath(t *testing.T) {
	g := newRig(t)
	cur, next := rel("1", "a"), rel("2", "b")
	g.deployed(t, cur)
	g.h.byImage[imageRef(next)] = next.Commit
	g.f.rel = next

	if err := g.u.Do(t.Context(), control.VerbUpdate); err != nil {
		t.Fatal(err)
	}
	// Order: pull, snapshot, then up. Verification happens before (fake verifier).
	pull, dump, up := g.r.index("docker pull"), g.r.index("pg_dump"), g.r.index(" up -d")
	if pull < 0 || dump < pull || up < dump {
		t.Fatalf("order wrong: %v", g.r.calls)
	}
	if got := getEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE"); got != imageRef(next) {
		t.Errorf(".env = %s", got)
	}
	st := g.state(t)
	if st.Current.Tag != "r2" || st.Previous.Tag != "r1" {
		t.Errorf("state = %+v", st)
	}
	s, _ := g.ct.ReadStatus()
	if s.State != control.StateIdle || s.History[0].Result != "ok" || s.Current.Tag != "r2" {
		t.Errorf("status = %+v", s)
	}
	snaps, _ := os.ReadDir(g.l.SnapshotsDir())
	if len(snaps) != 1 {
		t.Errorf("snapshots = %v", snaps)
	}
}

func TestUpdateSignatureFailureDeploysNothing(t *testing.T) {
	g := newRig(t)
	g.deployed(t, rel("1", "a"))
	g.f.rel = rel("2", "b")
	g.v.err = errors.New("no matching signatures")
	if err := g.u.Do(t.Context(), control.VerbUpdate); err == nil {
		t.Fatal("expected error")
	}
	if len(g.r.calls) != 0 {
		t.Errorf("ran commands: %v", g.r.calls)
	}
	if got := getEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE"); got != imageRef(rel("1", "a")) {
		t.Errorf(".env changed: %s", got)
	}
	s, _ := g.ct.ReadStatus()
	if s.State != control.StateFailed || !strings.Contains(s.Message, "signature") {
		t.Errorf("status = %+v", s)
	}
	if g.state(t).IsBad(rel("2", "b").Digest) {
		t.Error("signature failure must not mark bad")
	}
}

func TestUpdateUnhealthyRollsBackAndMarksBad(t *testing.T) {
	g := newRig(t)
	cur, next := rel("1", "a"), rel("2", "b")
	g.deployed(t, cur)
	g.h.byImage[imageRef(next)] = next.Commit
	g.h.broken = func(c string) bool { return c == next.Commit }
	g.f.rel = next

	if err := g.u.Do(t.Context(), control.VerbUpdate); err == nil {
		t.Fatal("expected error")
	}
	if got := getEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE"); got != imageRef(cur) {
		t.Errorf(".env = %s, want previous", got)
	}
	st := g.state(t)
	if st.Current.Tag != "r1" || !st.IsBad(next.Digest) {
		t.Errorf("state = %+v", st)
	}
	// Scheduled runs do not retry a bad release; a manual update does.
	g.r.calls = nil
	if err := g.u.update(t.Context(), false); err != nil || len(g.r.calls) != 0 {
		t.Errorf("scheduled retry of bad release: %v %v", err, g.r.calls)
	}
}

func TestUpdateWrongCommitIsUnhealthy(t *testing.T) {
	g := newRig(t)
	cur, next := rel("1", "a"), rel("2", "b")
	g.deployed(t, cur)
	g.h.byImage[imageRef(next)] = cur.Commit // old code still answering
	g.f.rel = next
	if err := g.u.Do(t.Context(), control.VerbUpdate); err == nil {
		t.Fatal("expected failure")
	}
}

func TestUpdateSkips(t *testing.T) {
	g := newRig(t)
	cur := rel("5", "a")
	g.deployed(t, cur)
	g.f.rel = cur
	if err := g.u.Do(t.Context(), control.VerbUpdate); err != nil || len(g.r.calls) != 0 {
		t.Fatalf("same digest: %v %v", err, g.r.calls)
	}
	g.f.rel = rel("4", "b") // downgrade
	if err := g.u.Do(t.Context(), control.VerbUpdate); err != nil || len(g.r.calls) != 0 {
		t.Fatalf("downgrade: %v %v", err, g.r.calls)
	}
	s, _ := g.ct.ReadStatus()
	if s.History[len(s.History)-1].Result != "skipped" {
		t.Errorf("history = %+v", s.History)
	}
	// Same number, different digest (replay with a forged tag) is refused too.
	g.f.rel = rel("5", "c")
	if err := g.u.Do(t.Context(), control.VerbUpdate); err != nil || len(g.r.calls) != 0 {
		t.Fatalf("equal tag: %v %v", err, g.r.calls)
	}
}

func TestHighWaterMarkSurvivesRollbackAndCoversFirstInstall(t *testing.T) {
	g := newRig(t)
	g.f.rel = rel("3", "a")
	g.h.byImage[imageRef(g.f.rel)] = g.f.rel.Commit
	_ = g.l.saveState(State{MaxTag: 9}) // fresh Current, but r9 was deployed once
	if err := g.u.Do(t.Context(), control.VerbUpdate); err != nil || len(g.r.calls) != 0 {
		t.Fatalf("%v %v", err, g.r.calls)
	}
}

func TestScheduledNoopAddsNoHistory(t *testing.T) {
	g := newRig(t)
	cur := rel("5", "a")
	g.deployed(t, cur)
	g.f.rel = cur
	for range 3 {
		if err := g.u.update(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	if s, _ := g.ct.ReadStatus(); len(s.History) != 0 || s.LastCheck.IsZero() {
		t.Errorf("status = %+v", s)
	}
}

func TestDockerFailureIsNotMarkedBad(t *testing.T) {
	g := newRig(t)
	cur, next := rel("1", "a"), rel("2", "b")
	g.deployed(t, cur)
	g.h.byImage[imageRef(cur)] = cur.Commit
	g.f.rel = next
	g.r.fail = func(c Cmd) error {
		if strings.Contains(c.String(), " up -d") && strings.Contains(getEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE"), next.Digest) {
			return errors.New("docker daemon unavailable")
		}
		return nil
	}
	if err := g.u.Do(t.Context(), control.VerbUpdate); err == nil {
		t.Fatal("expected error")
	}
	if g.state(t).IsBad(next.Digest) {
		t.Error("transient failure marked bad")
	}
}

func TestFirstInstallSkipsSnapshot(t *testing.T) {
	g := newRig(t)
	next := rel("1", "a")
	g.h.byImage[imageRef(next)] = next.Commit
	g.f.rel = next
	if err := g.u.Do(t.Context(), control.VerbUpdate); err != nil {
		t.Fatal(err)
	}
	if g.r.index("pg_dump") >= 0 {
		t.Error("snapshot with no database yet")
	}
	if g.state(t).Current.Tag != "r1" {
		t.Error("not recorded")
	}
}

func TestRollback(t *testing.T) {
	g := newRig(t)
	prev, cur := rel("1", "a"), rel("2", "b")
	g.h.byImage[imageRef(prev)] = prev.Commit
	g.deployed(t, cur)
	st := g.state(t)
	st.Previous = &prev
	_ = g.l.saveState(st)

	if err := g.u.Do(t.Context(), control.VerbRollback); err != nil {
		t.Fatal(err)
	}
	st = g.state(t)
	if st.Current.Tag != "r1" || st.Previous.Tag != "r2" || !st.IsBad(cur.Digest) {
		t.Errorf("state = %+v", st)
	}
	if got := getEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE"); got != imageRef(prev) {
		t.Errorf(".env = %s", got)
	}
	// Nothing to go back to now? previous exists (r2), but a fresh rig has none.
	g2 := newRig(t)
	g2.deployed(t, cur)
	if err := g2.u.Do(t.Context(), control.VerbRollback); err == nil {
		t.Error("rollback without previous succeeded")
	}
}

func TestRestart(t *testing.T) {
	g := newRig(t)
	g.deployed(t, rel("1", "a"))
	if err := g.u.Do(t.Context(), control.VerbRestart); err != nil {
		t.Fatal(err)
	}
	if g.r.index(" restart") < 0 {
		t.Errorf("calls = %v", g.r.calls)
	}
}

func TestRunProcessesRequestsThenSchedule(t *testing.T) {
	g := newRig(t)
	cur, next := rel("1", "a"), rel("2", "b")
	g.deployed(t, cur)
	g.h.byImage[imageRef(next)] = next.Commit
	g.f.rel = next
	_ = g.ct.Submit(control.Request{Verb: control.VerbRestart})
	_ = os.WriteFile(filepath.Join(g.ct.RequestsDir(), "9-bogus.json"), nil, 0o644)

	// 04:00 is inside the default window, so the scheduled update runs too.
	if err := g.u.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if g.r.index(" restart") < 0 || g.r.index(" up -d") < 0 {
		t.Errorf("calls = %v", g.r.calls)
	}
	if p, _ := g.ct.Pending(); len(p) != 0 {
		t.Errorf("requests left: %+v", p)
	}
}

func TestRunOutsideWindowDoesNotUpdate(t *testing.T) {
	g := newRig(t)
	g.deployed(t, rel("1", "a"))
	g.f.rel = rel("2", "b")
	g.u.Now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
	if err := g.u.Run(t.Context()); err != nil || len(g.r.calls) != 0 {
		t.Fatalf("%v %v", err, g.r.calls)
	}
	_ = g.ct.WriteSettings(control.Settings{AutoUpdate: false, WindowStart: "00:00", WindowEnd: "00:00"})
	g.u.Now = func() time.Time { return time.Date(2026, 1, 1, 4, 0, 0, 0, time.UTC) }
	if err := g.u.Run(t.Context()); err != nil || len(g.r.calls) != 0 {
		t.Fatalf("auto-update off: %v %v", err, g.r.calls)
	}
}

func TestPruneSnapshots(t *testing.T) {
	dir := t.TempDir()
	for i := range 5 {
		p := filepath.Join(dir, "pre-r"+string(rune('1'+i))+"-x.dump")
		_ = os.WriteFile(p, nil, 0o600)
		ts := time.Now().Add(time.Duration(i) * time.Hour)
		_ = os.Chtimes(p, ts, ts)
	}
	_ = os.WriteFile(filepath.Join(dir, "keep.txt"), nil, 0o600)
	if err := pruneSnapshots(dir, 3); err != nil {
		t.Fatal(err)
	}
	e, _ := os.ReadDir(dir)
	if len(e) != 4 {
		t.Errorf("left %d entries", len(e))
	}
	if _, err := os.Stat(filepath.Join(dir, "pre-r1-x.dump")); err == nil {
		t.Error("oldest kept")
	}
}

func TestParseRelease(t *testing.T) {
	good := `{"tag":"r7","commit":"` + strings.Repeat("a", 40) + `","image":"` + ImageRepo + `","digest":"sha256:` + strings.Repeat("b", 64) + `"}`
	if _, err := ParseRelease([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(string) string{
		"other image": func(s string) string { return strings.Replace(s, ImageRepo, "ghcr.io/evil/x", 1) },
		"bad tag":     func(s string) string { return strings.Replace(s, "r7", "latest", 1) },
		"bad digest":  func(s string) string { return strings.Replace(s, "sha256:", "sha1:", 1) },
		"bad commit":  func(s string) string { return strings.Replace(s, strings.Repeat("a", 40), "abc", 1) },
	} {
		if _, err := ParseRelease([]byte(mut(good))); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestCosignVerifierArgs(t *testing.T) {
	r := &fakeRunner{}
	if err := (CosignVerifier{Runner: r}).Verify(t.Context(), rel("1", "a")); err != nil {
		t.Fatal(err)
	}
	c := r.calls[0]
	for _, want := range []string{"cosign verify " + ImageRepo + "@sha256:", "--certificate-identity " + CertIdentity, "--certificate-oidc-issuer " + CertOIDCIssuer} {
		if !strings.Contains(c, want) {
			t.Errorf("%q missing %q", c, want)
		}
	}
	r.fail = func(Cmd) error { return errors.New("bad sig") }
	if (CosignVerifier{Runner: r}).Verify(t.Context(), rel("1", "a")) == nil {
		t.Error("failure swallowed")
	}
}

func TestInstall(t *testing.T) {
	g := newRig(t)
	_ = os.Remove(g.l.ComposeFile())
	next := rel("1", "a")
	g.h.byImage[imageRef(next)] = next.Commit
	g.f.rel = next
	var chowned []string
	in := &Installer{Layout: g.l, Runner: g.r, Updater: g.u, Chown: func(p string, uid, _ int) error {
		chowned = append(chowned, p+":"+string(rune('0'+uid%10)))
		return nil
	}}
	self := filepath.Join(t.TempDir(), "ledgerlens")
	_ = os.WriteFile(self, []byte("bin"), 0o755)
	o := InstallOptions{Host: "ledgerlens.example.test", OIDCIssuer: "https://id.example.test/", OIDCClientID: "cid", OIDCClientSecret: "s3cret\n", SelfPath: self}

	if err := in.Install(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	key, _ := os.ReadFile(filepath.Join(g.l.SecretsDir(), "secret-key"))
	for _, f := range []string{"secret-key", "db-password", "oidc-client-secret"} {
		fi, err := os.Stat(filepath.Join(g.l.SecretsDir(), f))
		if err != nil || fi.Mode().Perm() != 0o400 {
			t.Errorf("%s: %v %v", f, fi, err)
		}
	}
	if fi, _ := os.Stat(g.l.SecretsEnvFile()); fi.Mode().Perm() != 0o600 {
		t.Error("secrets.env mode")
	}
	if v := getEnv(g.l.EnvFile(), "LEDGERLENS_OIDC_ISSUER"); v != "https://id.example.test" {
		t.Errorf("issuer = %q", v)
	}
	if getEnv(g.l.EnvFile(), "LEDGERLENS_IMAGE") != imageRef(next) {
		t.Error("first release not deployed")
	}
	compose, _ := os.ReadFile(g.l.ComposeFile())
	for _, want := range []string{"service_completed_successfully", "127.0.0.1:8087:8087", "read_only: true", "internal: true", g.l.StateDir + "/control:/control"} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("compose missing %q", want)
		}
	}
	for _, u := range []string{"service", "timer", "path"} {
		if _, err := os.Stat(filepath.Join(g.l.SystemdDir, "ledgerlens-updater."+u)); err != nil {
			t.Error(err)
		}
	}
	path, _ := os.ReadFile(filepath.Join(g.l.SystemdDir, "ledgerlens-updater.path"))
	if !strings.Contains(string(path), g.l.StateDir+"/control/requests") {
		t.Error("path unit does not watch requests")
	}
	if g.r.index("systemctl enable --now ledgerlens-updater.timer ledgerlens-updater.path") < 0 {
		t.Errorf("calls = %v", g.r.calls)
	}
	if len(chowned) == 0 {
		t.Error("nothing chowned")
	}

	// Re-run: secrets are kept, no secret needed again.
	o.OIDCClientSecret = ""
	o.NoDeploy = true
	if err := in.Install(t.Context(), o); err != nil {
		t.Fatal(err)
	}
	key2, _ := os.ReadFile(filepath.Join(g.l.SecretsDir(), "secret-key"))
	if string(key) != string(key2) {
		t.Error("secret regenerated")
	}
}

func TestInstallRequiresSecretAndValidHost(t *testing.T) {
	g := newRig(t)
	in := &Installer{Layout: g.l, Runner: g.r, Chown: func(string, int, int) error { return nil }}
	if err := in.Install(t.Context(), InstallOptions{Host: "a/b"}); err == nil {
		t.Error("bad host accepted")
	}
	if err := in.Install(t.Context(), InstallOptions{Host: "h.test"}); err == nil {
		t.Error("missing OIDC secret accepted")
	}
	if err := in.Install(t.Context(), InstallOptions{Host: "h.test", OIDCIssuer: "http://plain"}); err == nil {
		t.Error("http issuer accepted")
	}
	if err := in.Install(t.Context(), InstallOptions{Host: "h.test\nX=1"}); err == nil {
		t.Error("newline host accepted")
	}
	if err := in.Install(t.Context(), InstallOptions{Host: "h.test", OIDCClientID: "a\nB=1", OIDCClientSecret: "x"}); err == nil {
		t.Error("newline client id accepted")
	}
}

func TestHTTPFetcherAndHealth(t *testing.T) {
	good := `{"tag":"r7","commit":"` + strings.Repeat("a", 40) + `","image":"` + ImageRepo + `","digest":"sha256:` + strings.Repeat("b", 64) + `"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release.json":
			_, _ = io.WriteString(w, good)
		case "/health":
			_, _ = io.WriteString(w, `{"status":"ok","version":"r7","commit":"abc"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rl, err := (HTTPFetcher{URL: srv.URL + "/release.json"}).Latest(t.Context())
	if err != nil || rl.Tag != "r7" {
		t.Fatalf("%+v %v", rl, err)
	}
	if _, err := (HTTPFetcher{URL: srv.URL + "/nope"}).Latest(t.Context()); err == nil {
		t.Error("404 accepted")
	}
	if c, err := (HTTPHealth{URL: srv.URL + "/health"}).Commit(t.Context()); err != nil || c != "abc" {
		t.Errorf("%q %v", c, err)
	}
	if _, err := (HTTPHealth{URL: srv.URL + "/nope"}).Commit(t.Context()); err == nil {
		t.Error("404 healthy")
	}
}

func TestSignedReleaseJSON(t *testing.T) {
	good := `{"tag":"r7","commit":"` + strings.Repeat("a", 40) + `","image":"` + ImageRepo + `","digest":"sha256:` + strings.Repeat("b", 64) + `"}`
	hasBundle := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/release.json":
			_, _ = io.WriteString(w, good)
		case r.URL.Path == "/release.json.bundle" && hasBundle:
			_, _ = io.WriteString(w, "{}")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	run := &fakeRunner{}
	f := HTTPFetcher{URL: srv.URL + "/release.json", Runner: run}
	if _, err := f.Latest(t.Context()); err != nil {
		t.Fatal(err)
	}
	c := run.calls[0]
	for _, want := range []string{"cosign verify-blob --bundle", "--certificate-identity " + CertIdentity, "--certificate-oidc-issuer " + CertOIDCIssuer} {
		if !strings.Contains(c, want) {
			t.Errorf("%q missing %q", c, want)
		}
	}
	run.fail = func(Cmd) error { return errors.New("bad sig") }
	if _, err := f.Latest(t.Context()); err == nil {
		t.Error("bad signature accepted")
	}
	run.fail, hasBundle = nil, false
	if _, err := f.Latest(t.Context()); err == nil {
		t.Error("unsigned release accepted")
	}
}
