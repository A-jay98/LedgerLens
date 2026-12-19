package control

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func newDir(t *testing.T) Dir {
	t.Helper()
	d := Dir{Path: t.TempDir()}
	for _, p := range []string{d.RequestsDir(), d.AppDir()} {
		if err := os.Mkdir(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestSubmitAndPending(t *testing.T) {
	d := newDir(t)
	if err := d.Submit(Request{Verb: VerbUpdate, RequestedBy: "aj"}); err != nil {
		t.Fatal(err)
	}
	if err := d.Submit(Request{Verb: "rm -rf"}); err == nil {
		t.Fatal("unknown verb accepted")
	}
	p, err := d.Pending()
	if err != nil || len(p) != 1 || p[0].Err != nil || p[0].Verb != VerbUpdate || p[0].Req.RequestedBy != "aj" {
		t.Fatalf("pending = %+v, %v", p, err)
	}
	if err := d.Remove(p[0].Name); err != nil {
		t.Fatal(err)
	}
	if p, _ := d.Pending(); len(p) != 0 {
		t.Fatalf("not removed: %+v", p)
	}
}

func TestPendingRejectsUntrustedFiles(t *testing.T) {
	d := newDir(t)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(d.RequestsDir(), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("1-update.json", `{"verb":"restart"}`) // name wins over body
	write("2-evil.json", `{}`)
	write("3-update.json", string(make([]byte, 5000)))
	if err := os.Symlink("/etc/passwd", filepath.Join(d.RequestsDir(), "4-update.json")); err != nil {
		t.Fatal(err)
	}
	p, _ := d.Pending()
	if len(p) != 4 {
		t.Fatalf("len = %d", len(p))
	}
	if p[0].Err != nil || p[0].Verb != VerbUpdate {
		t.Errorf("first = %+v", p[0])
	}
	for _, x := range p[1:] {
		if x.Err == nil {
			t.Errorf("%s accepted", x.Name)
		}
	}
	if err := d.Remove(p[3].Name); err != nil { // clears the symlink, not its target
		t.Fatal(err)
	}
	if _, err := os.Stat("/etc/passwd"); err != nil {
		t.Fatal(err)
	}
	if d.Remove("../x") == nil {
		t.Error("path traversal in Remove")
	}
}

func TestStatusAndSettings(t *testing.T) {
	d := newDir(t)
	if s, err := d.ReadStatus(); err != nil || s.State != StateIdle {
		t.Fatalf("missing status = %+v, %v", s, err)
	}
	var s Status
	for i := range 25 {
		s.AddEvent(Event{Action: "update", Tag: "r" + string(rune('a'+i))})
	}
	s.State = StateFailed
	if err := d.WriteStatus(s); err != nil {
		t.Fatal(err)
	}
	got, _ := d.ReadStatus()
	if got.State != StateFailed || len(got.History) != maxHistory || got.UpdatedAt.IsZero() {
		t.Fatalf("status = %+v", got)
	}
	if d.ReadSettings() != DefaultSettings() {
		t.Error("defaults expected")
	}
	want := Settings{AutoUpdate: false, WindowStart: "01:00", WindowEnd: "02:00"}
	_ = d.WriteSettings(want)
	if d.ReadSettings() != want {
		t.Error("settings roundtrip")
	}
}

func TestInWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.UTC) }
	s := Settings{WindowStart: "03:00", WindowEnd: "05:00"}
	for _, c := range []struct {
		h, m int
		want bool
	}{{2, 59, false}, {3, 0, true}, {4, 59, true}, {5, 0, false}} {
		if got := s.InWindow(at(c.h, c.m)); got != c.want {
			t.Errorf("%d:%02d = %v", c.h, c.m, got)
		}
	}
	wrap := Settings{WindowStart: "22:00", WindowEnd: "02:00"}
	if !wrap.InWindow(at(23, 0)) || !wrap.InWindow(at(1, 0)) || wrap.InWindow(at(12, 0)) {
		t.Error("wrapping window")
	}
	if !(Settings{WindowStart: "03:00", WindowEnd: "03:00"}).InWindow(at(12, 0)) {
		t.Error("equal bounds = always")
	}
	if !(Settings{WindowStart: "junk"}).InWindow(at(4, 0)) {
		t.Error("junk falls back to default window")
	}
}

func TestRequestsDirSymlinkRefused(t *testing.T) {
	d := Dir{Path: t.TempDir()}
	target := t.TempDir()
	if err := os.Symlink(target, d.RequestsDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Pending(); err == nil {
		t.Fatal("symlinked requests dir accepted")
	}
}

func TestReadRegular(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadRegular(filepath.Join(dir, "fifo"), 10); err == nil {
		t.Error("fifo read")
	}
	_ = os.Symlink("/etc/hostname", filepath.Join(dir, "link"))
	if _, err := ReadRegular(filepath.Join(dir, "link"), 100); err == nil {
		t.Error("symlink followed")
	}
}

func TestSanitize(t *testing.T) {
	if got := sanitize("a\nb\x1b[31mc"); got != "ab[31mc" {
		t.Errorf("got %q", got)
	}
}
