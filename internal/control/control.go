// Package control is the file protocol between the app and the host updater.
//
// The app container never gets the Docker socket. It mounts the control
// directory (/control in the container, <state>/control on the host) and
// asks for an action by dropping a request file; the host updater (root,
// outside the container) executes only the whitelisted verbs and reports back
// through status.json and updater.log. The host side treats every file in
// this directory as untrusted input.
package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Verb is an action the app may ask the host updater to perform.
type Verb string

// The whitelist. Nothing else in a request file is ever interpreted.
const (
	VerbUpdate   Verb = "update"
	VerbRollback Verb = "rollback"
	VerbRestart  Verb = "restart"
)

// Valid reports whether v is a whitelisted verb.
func (v Verb) Valid() bool {
	return v == VerbUpdate || v == VerbRollback || v == VerbRestart
}

// Request is the content of a request file.
type Request struct {
	Verb        Verb      `json:"verb"`
	RequestedAt time.Time `json:"requested_at"`
	RequestedBy string    `json:"requested_by,omitempty"` // display only
}

// Release identifies a published release (the host updater's release.json).
type Release struct {
	Tag    string `json:"tag"`    // r<N>
	Commit string `json:"commit"` // full git sha
	Image  string `json:"image"`  // repository, without tag or digest
	Digest string `json:"digest"` // sha256:...
}

// Event is one entry of the update history.
type Event struct {
	At      time.Time `json:"at"`
	Action  string    `json:"action"` // update | rollback | restart
	Tag     string    `json:"tag,omitempty"`
	Result  string    `json:"result"` // ok | failed | skipped
	Message string    `json:"message,omitempty"`
}

// State values of Status.State.
const (
	StateIdle     = "idle"
	StateBusy     = "busy"
	StateFailed   = "failed"
	maxHistory    = 20
	maxRequestLen = 4096
)

// Status is status.json, written by the host updater for Admin -> Updates.
type Status struct {
	State     string    `json:"state"`
	Busy      string    `json:"busy,omitempty"` // action in progress
	Current   *Release  `json:"current,omitempty"`
	Previous  *Release  `json:"previous,omitempty"`
	Available *Release  `json:"available,omitempty"`
	BadDigest []string  `json:"bad_digests,omitempty"`
	LastCheck time.Time `json:"last_check,omitzero"`
	Message   string    `json:"message,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	History   []Event   `json:"history,omitempty"`
}

// AddEvent appends e, keeping the newest entries.
func (s *Status) AddEvent(e Event) {
	s.History = append(s.History, e)
	if n := len(s.History) - maxHistory; n > 0 {
		s.History = s.History[n:]
	}
}

// Settings is settings.json, written by the app from its runtime settings.
type Settings struct {
	AutoUpdate  bool   `json:"auto_update"`
	WindowStart string `json:"window_start"` // HH:MM, host local time
	WindowEnd   string `json:"window_end"`
}

// DefaultSettings is used when settings.json is missing or unreadable.
func DefaultSettings() Settings {
	return Settings{AutoUpdate: true, WindowStart: "03:00", WindowEnd: "05:00"}
}

// InWindow reports whether now (in its own location) is inside the window.
// A window that wraps midnight (22:00-02:00) is supported; equal bounds mean always.
func (s Settings) InWindow(now time.Time) bool {
	start, ok1 := minutes(s.WindowStart)
	end, ok2 := minutes(s.WindowEnd)
	if !ok1 || !ok2 {
		d := DefaultSettings()
		start, _ = minutes(d.WindowStart)
		end, _ = minutes(d.WindowEnd)
	}
	m := now.Hour()*60 + now.Minute()
	switch {
	case start == end:
		return true
	case start < end:
		return m >= start && m < end
	default:
		return m >= start || m < end
	}
}

func minutes(hhmm string) (int, bool) {
	t, err := time.Parse("15:04", hhmm)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

// Dir is a control directory.
type Dir struct{ Path string }

// RequestsDir is where requests are dropped.
func (d Dir) RequestsDir() string { return filepath.Join(d.Path, "requests") }

// StatusPath is status.json.
func (d Dir) StatusPath() string { return filepath.Join(d.Path, "status.json") }

// SettingsPath is settings.json.
func (d Dir) SettingsPath() string { return filepath.Join(d.Path, "settings.json") }

// LogPath is updater.log.
func (d Dir) LogPath() string { return filepath.Join(d.Path, "updater.log") }

var requestName = regexp.MustCompile(`^[0-9]{1,20}-(update|rollback|restart)\.json$`)

// Submit drops a request for the host updater. The file is written next to the
// requests directory and renamed in, so the updater never sees a partial file.
func (d Dir) Submit(r Request) error {
	if !r.Verb.Valid() {
		return fmt.Errorf("control: unknown verb %q", r.Verb)
	}
	if r.RequestedAt.IsZero() {
		r.RequestedAt = time.Now().UTC()
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%d-%s.json", r.RequestedAt.UnixNano(), r.Verb)
	tmp, err := os.CreateTemp(d.Path, ".req-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(d.RequestsDir(), name))
}

// Pending is a request file found by the host updater.
type Pending struct {
	Name string
	Verb Verb
	Req  Request
	Err  error // not a valid request; remove it and carry on
}

// Pending lists requests, oldest first. Only regular files whose name matches
// the expected pattern are read, and only up to a small size; the verb comes
// from the file name and is checked against the whitelist.
func (d Dir) Pending() ([]Pending, error) {
	entries, err := os.ReadDir(d.RequestsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Pending
	for _, e := range entries {
		p := Pending{Name: e.Name()}
		path := filepath.Join(d.RequestsDir(), e.Name())
		fi, err := os.Lstat(path)
		switch {
		case err != nil:
			p.Err = err
		case !fi.Mode().IsRegular():
			p.Err = errors.New("not a regular file")
		case fi.Size() > maxRequestLen:
			p.Err = errors.New("too large")
		case !requestName.MatchString(e.Name()):
			p.Err = errors.New("unexpected file name")
		default:
			p.Verb = Verb(strings.TrimSuffix(e.Name()[strings.IndexByte(e.Name(), '-')+1:], ".json"))
			// The body is informational; a malformed one does not block the verb.
			if b, err := os.ReadFile(path); err == nil {
				_ = json.Unmarshal(b, &p.Req)
			}
			p.Req.Verb = p.Verb
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Remove deletes a handled request.
func (d Dir) Remove(name string) error {
	if name != filepath.Base(name) {
		return errors.New("control: bad request name")
	}
	err := os.Remove(filepath.Join(d.RequestsDir(), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// ReadStatus reads status.json; a missing file is a zero idle Status.
func (d Dir) ReadStatus() (Status, error) {
	var s Status
	b, err := os.ReadFile(d.StatusPath())
	if errors.Is(err, os.ErrNotExist) {
		return Status{State: StateIdle}, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// WriteStatus replaces status.json atomically (world-readable: the app runs as another uid).
func (d Dir) WriteStatus(s Status) error {
	s.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(d.StatusPath(), b, 0o644)
}

// WriteSettings replaces settings.json atomically.
func (d Dir) WriteSettings(s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(d.SettingsPath(), b, 0o644)
}

// ReadSettings reads settings.json, falling back to the defaults.
func (d Dir) ReadSettings() Settings {
	b, err := os.ReadFile(d.SettingsPath())
	if err != nil {
		return DefaultSettings()
	}
	s := DefaultSettings()
	if json.Unmarshal(b, &s) != nil {
		return DefaultSettings()
	}
	return s
}

// WriteFileAtomic writes data to a temp file in the same directory and renames it over path.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
