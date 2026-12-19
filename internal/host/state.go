package host

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/a-jay98/ledgerlens/internal/control"
)

// State is the updater's durable record. It lives outside the control dir
// (which the app can write to), so a compromised app cannot alter it.
type State struct {
	Current  *control.Release `json:"current,omitempty"`
	Previous *control.Release `json:"previous,omitempty"`
	Bad      []string         `json:"bad,omitempty"`     // digests that failed their health check
	MaxTag   int              `json:"max_tag,omitempty"` // highest release number ever deployed; never goes down
}

// IsBad reports whether digest failed a health check before.
func (s State) IsBad(digest string) bool {
	for _, d := range s.Bad {
		if d == digest {
			return true
		}
	}
	return false
}

func (s *State) markBad(digest string) {
	if !s.IsBad(digest) {
		s.Bad = append(s.Bad, digest)
	}
}

func (l Layout) loadState() (State, error) {
	var s State
	b, err := os.ReadFile(l.StateFile())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

func (l Layout) saveState(s State) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return control.WriteFileAtomic(l.StateFile(), b, 0o600)
}

// setEnv sets key=value in a dotenv file, keeping every other line, creating
// the file (mode 0600... 0644 for .env, no secrets) when missing.
func setEnv(path, key, value string, perm os.FileMode) error {
	b, err := os.ReadFile(path) // #nosec G304 -- host-owned dotenv path
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = nil
	}
	found := false
	for i, ln := range lines {
		if strings.HasPrefix(ln, key+"=") {
			lines[i], found = key+"="+value, true
		}
	}
	if !found {
		lines = append(lines, key+"="+value)
	}
	return control.WriteFileAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), perm)
}

// getEnv returns the value of key in a dotenv file, or "".
func getEnv(path, key string) string {
	b, _ := os.ReadFile(path) // #nosec G304 -- host-owned dotenv path
	for _, ln := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(ln, key+"="); ok {
			return v
		}
	}
	return ""
}

func imageRef(r control.Release) string { return fmt.Sprintf("%s@%s", r.Image, r.Digest) }
