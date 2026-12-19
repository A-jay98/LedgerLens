// Package host implements `ledgerlens host`: installing LedgerLens on the
// Docker host and the signed-release updater that keeps it current.
//
// Everything that touches the outside world (docker, cosign, systemctl, the
// GitHub release feed, the health endpoint) goes through an interface so the
// update flow is tested end to end with fakes.
package host

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Fixed identity of the release pipeline. A release is only accepted if its
// image carries a keyless cosign signature from this exact workflow on main.
const (
	Repo            = "A-jay98/LedgerLens"
	ImageRepo       = "ghcr.io/a-jay98/ledgerlens"
	CertIdentity    = "https://github.com/" + Repo + "/.github/workflows/release.yml@refs/heads/main"
	CertOIDCIssuer  = "https://token.actions.githubusercontent.com"
	ReleaseJSONURL  = "https://github.com/" + Repo + "/releases/latest/download/release.json"
	AppUID          = 10001 // uid of the image's user
	HealthURL       = "http://127.0.0.1:8087/api/health"
	ComposeProject  = "ledgerlens"
	SnapshotsToKeep = 3
)

// Layout is where everything lives on the host.
type Layout struct {
	Root       string // compose project: /opt/ledgerlens
	StateDir   string // /var/lib/ledgerlens
	BinPath    string // /usr/local/bin/ledgerlens
	SystemdDir string // /etc/systemd/system
}

// DefaultLayout is the production layout.
func DefaultLayout() Layout {
	return Layout{
		Root:       "/opt/ledgerlens",
		StateDir:   "/var/lib/ledgerlens",
		BinPath:    "/usr/local/bin/ledgerlens",
		SystemdDir: "/etc/systemd/system",
	}
}

// ComposeFile is the compose project file.
func (l Layout) ComposeFile() string { return filepath.Join(l.Root, "compose.yaml") }

// EnvFile holds non-secret settings, including the pinned image digest.
func (l Layout) EnvFile() string { return filepath.Join(l.Root, ".env") }

// SecretsEnvFile holds the database URL (contains the password); mode 0600.
func (l Layout) SecretsEnvFile() string { return filepath.Join(l.Root, "secrets.env") }

// SecretsDir holds Compose secret files.
func (l Layout) SecretsDir() string { return filepath.Join(l.Root, "secrets") }

// ControlDir is mounted into the app container as /control.
func (l Layout) ControlDir() string { return filepath.Join(l.StateDir, "control") }

// DataDir is mounted into the app container as /data.
func (l Layout) DataDir() string { return filepath.Join(l.StateDir, "data") }

// SnapshotsDir holds pre-update pg_dump files.
func (l Layout) SnapshotsDir() string { return filepath.Join(l.StateDir, "snapshots") }

// StateFile is the updater's own record (current/previous/bad).
func (l Layout) StateFile() string { return filepath.Join(l.StateDir, "state.json") }

// LockFile serialises updater runs.
func (l Layout) LockFile() string { return filepath.Join(l.StateDir, "updater.lock") }

// HomeDir is HOME for the updater service (cosign's TUF cache, docker config).
func (l Layout) HomeDir() string { return filepath.Join(l.StateDir, "home") }

// Cmd is one external command.
type Cmd struct {
	Name   string
	Args   []string
	Dir    string
	Env    []string  // extra, appended to the process environment
	Stdin  io.Reader // optional
	Stdout io.Writer // when set, stdout streams here and Run returns ""
}

// String renders the command for logs (never includes Env or Stdin).
func (c Cmd) String() string { return strings.Join(append([]string{c.Name}, c.Args...), " ") }

// Runner runs external commands.
type Runner interface {
	// Run returns captured stdout (unless Cmd.Stdout is set). On failure the
	// error carries the tail of stderr.
	Run(ctx context.Context, c Cmd) (string, error)
}

// ExecRunner runs real processes.
type ExecRunner struct{}

// Run implements Runner.
func (ExecRunner) Run(ctx context.Context, c Cmd) (string, error) {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...) // #nosec G204 -- fixed argv, never a shell
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdin = c.Stdin
	var out, errb bytes.Buffer
	if c.Stdout != nil {
		cmd.Stdout = c.Stdout
	} else {
		cmd.Stdout = &out
	}
	cmd.Stderr = &tailWriter{max: 4096, buf: &errb}
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s: %w: %s", c, err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// tailWriter keeps the last max bytes written.
type tailWriter struct {
	max int
	buf *bytes.Buffer
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

var errNotInstalled = errors.New("not installed: run `ledgerlens host install` first")
