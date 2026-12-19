package host

import (
	"bufio"
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/a-jay98/ledgerlens/internal/control"
)

var (
	hostRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	clientIDRe = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)
)

//go:embed templates/*
var templates embed.FS

// InstallOptions are the answers `host install` needs.
type InstallOptions struct {
	Host             string // public hostname, e.g. ledgerlens.example.com
	OIDCIssuer       string // Pocket ID base URL
	OIDCClientID     string
	OIDCClientSecret string // empty: keep the existing secret file, else error
	SelfPath         string // binary to install at Layout.BinPath
	NoDeploy         bool   // set everything up but do not fetch a release
}

// Installer sets up (or re-applies) the host.
type Installer struct {
	Layout  Layout
	Runner  Runner
	Updater *Updater
	Log     interface{ Info(msg string, args ...any) }
	// Chown is os.Chown in production; tests replace it.
	Chown func(path string, uid, gid int) error
	// Rand is crypto/rand.Reader in production.
	Rand io.Reader
}

type tmplData struct {
	Root, StateDir, BinPath, HomeDir string
	Host, Image                      string
	UID                              int
}

// Install is idempotent: it overwrites managed files (compose, units, nginx
// sample, binary), never regenerates existing secrets, and keeps .env values
// that the flags do not mention.
func (in *Installer) Install(ctx context.Context, o InstallOptions) error {
	l := in.Layout
	if !hostRe.MatchString(o.Host) {
		return errors.New("--host must be a bare hostname")
	}
	if o.OIDCClientID != "" && !clientIDRe.MatchString(o.OIDCClientID) {
		return errors.New("--oidc-client-id has unexpected characters")
	}
	issuer := strings.TrimRight(o.OIDCIssuer, "/")
	if u, err := url.Parse(issuer); issuer != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
		return errors.New("--oidc-issuer must be an https URL")
	}
	chown := in.Chown
	if chown == nil {
		chown = os.Chown
	}
	rnd := in.Rand
	if rnd == nil {
		rnd = rand.Reader
	}

	dirs := []struct {
		path string
		mode os.FileMode
		uid  int
	}{
		{l.Root, 0o755, 0},
		{l.SecretsDir(), 0o755, 0}, // files inside carry the real permissions
		{l.StateDir, 0o755, 0},
		{l.HomeDir(), 0o700, 0},
		{l.SnapshotsDir(), 0o700, 0},
		{l.DataDir(), 0o750, AppUID},
		// control/ and what the updater writes there are root's; the app gets
		// only requests/ and app/ (see control.Dir).
		{l.ControlDir(), 0o755, 0},
		{filepath.Join(l.ControlDir(), "requests"), 0o770, AppUID},
		{filepath.Join(l.ControlDir(), "app"), 0o770, AppUID},
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d.path, d.mode); err != nil {
			return err
		}
		if err := os.Chmod(d.path, d.mode); err != nil {
			return err
		}
		if err := chown(d.path, d.uid, d.uid); err != nil {
			return err
		}
	}

	if fileExists(l.SecretsEnvFile()) && !fileExists(filepath.Join(l.SecretsDir(), "db-password")) {
		return fmt.Errorf("%s exists but secrets/db-password is missing: restore it (a new password would not match the database)", l.SecretsEnvFile())
	}
	// Secrets. App-readable ones are owned by the app uid, 0400.
	if err := in.secret(filepath.Join(l.SecretsDir(), "secret-key"), AppUID, chown, func(b []byte) string { return base64.StdEncoding.EncodeToString(b) }, 32, rnd); err != nil {
		return err
	}
	if err := in.secret(filepath.Join(l.SecretsDir(), "db-password"), 0, chown, hex.EncodeToString, 24, rnd); err != nil {
		return err
	}
	oidcPath := filepath.Join(l.SecretsDir(), "oidc-client-secret")
	switch {
	case o.OIDCClientSecret != "":
		if err := writeSecret(oidcPath, o.OIDCClientSecret, AppUID, chown); err != nil {
			return err
		}
	case fileExists(oidcPath):
	default:
		return errors.New("OIDC client secret required (prompt, --oidc-client-secret-file or stdin)")
	}
	pw, err := os.ReadFile(filepath.Join(l.SecretsDir(), "db-password"))
	if err != nil {
		return err
	}
	if !fileExists(l.SecretsEnvFile()) {
		dbURL := fmt.Sprintf("postgres://ledgerlens:%s@postgres:5432/ledgerlens?sslmode=disable", strings.TrimSpace(string(pw)))
		if err := setEnv(l.SecretsEnvFile(), "LEDGERLENS_DATABASE_URL", dbURL, 0o600); err != nil {
			return err
		}
	}

	// Non-secret settings.
	envs := [][2]string{{"LEDGERLENS_PUBLIC_URL", "https://" + o.Host}}
	if issuer != "" {
		envs = append(envs, [2]string{"LEDGERLENS_OIDC_ISSUER", issuer})
	}
	if o.OIDCClientID != "" {
		envs = append(envs, [2]string{"LEDGERLENS_OIDC_CLIENT_ID", o.OIDCClientID})
	}
	for _, kv := range envs {
		if err := setEnv(l.EnvFile(), kv[0], kv[1], 0o644); err != nil {
			return err
		}
	}
	if getEnv(l.EnvFile(), "LEDGERLENS_IMAGE") == "" {
		// Placeholder so compose parses before the first release is deployed.
		if err := setEnv(l.EnvFile(), "LEDGERLENS_IMAGE", ImageRepo+":unset", 0o644); err != nil {
			return err
		}
	}

	// Managed files.
	data := tmplData{Root: l.Root, StateDir: l.StateDir, BinPath: l.BinPath, HomeDir: l.HomeDir(), Host: o.Host, UID: AppUID}
	files := []struct{ tmpl, dst string }{
		{"compose.yaml.tmpl", l.ComposeFile()},
		{"nginx.conf.tmpl", filepath.Join(l.Root, "nginx-ledgerlens.conf")},
		{"ledgerlens-updater.service.tmpl", filepath.Join(l.SystemdDir, "ledgerlens-updater.service")},
		{"ledgerlens-updater.timer.tmpl", filepath.Join(l.SystemdDir, "ledgerlens-updater.timer")},
		{"ledgerlens-updater.path.tmpl", filepath.Join(l.SystemdDir, "ledgerlens-updater.path")},
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f.dst), 0o755); err != nil { //nolint:gosec // world-readable systemd/nginx dirs
			return err
		}
		if err := renderTemplate(f.tmpl, f.dst, data); err != nil {
			return err
		}
	}
	if o.SelfPath != "" {
		if err := installBinary(o.SelfPath, l.BinPath); err != nil {
			return err
		}
	}

	for _, args := range [][]string{
		{"daemon-reload"},
		{"enable", "--now", "ledgerlens-updater.timer", "ledgerlens-updater.path"},
	} {
		if _, err := in.Runner.Run(ctx, Cmd{Name: "systemctl", Args: args}); err != nil {
			return err
		}
	}
	if o.NoDeploy || in.Updater == nil {
		return nil
	}
	unlock, err := in.Updater.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	// Re-install over a running release: apply the rewritten compose/.env first.
	if st, err := l.loadState(); err == nil && st.Current != nil {
		if err := in.Updater.Reapply(ctx); err != nil {
			return err
		}
	}
	return in.Updater.do(ctx, control.VerbUpdate, true)
}

func (in *Installer) secret(path string, uid int, chown func(string, int, int) error, enc func([]byte) string, n int, rnd io.Reader) error {
	if fileExists(path) {
		return nil
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(rnd, b); err != nil {
		return err
	}
	return writeSecret(path, enc(b), uid, chown)
}

func writeSecret(path, value string, uid int, chown func(string, int, int) error) error {
	if err := control.WriteFileAtomic(path, []byte(strings.TrimSpace(value)+"\n"), 0o400); err != nil {
		return err
	}
	return chown(path, uid, uid)
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func renderTemplate(name, dst string, data tmplData) error {
	t, err := template.ParseFS(templates, "templates/"+name)
	if err != nil {
		return err
	}
	var sb strings.Builder
	if err := t.Execute(&sb, data); err != nil {
		return err
	}
	return control.WriteFileAtomic(dst, []byte(sb.String()), 0o644)
}

func installBinary(src, dst string) error {
	if a, _ := filepath.EvalSymlinks(src); a == dst {
		return nil
	}
	b, err := os.ReadFile(src) // #nosec G304 -- operator-supplied binary path
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // /usr/local/bin
		return err
	}
	return control.WriteFileAtomic(dst, b, 0o755)
}

// ReadSecretLine reads one line from r (used for the OIDC client secret).
func ReadSecretLine(r io.Reader) (string, error) {
	s, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(s), nil
}
