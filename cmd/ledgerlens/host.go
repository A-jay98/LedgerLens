package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/a-jay98/ledgerlens/internal/control"
	"github.com/a-jay98/ledgerlens/internal/host"
)

const hostUsage = `usage: ledgerlens host <command>

commands:
  install    set up /opt/ledgerlens, systemd units and deploy the latest release
  status     show the running release, history and health
  update     fetch, verify and deploy the latest release now
  rollback   return to the previous release
  restart    restart the stack
  logs       show app logs (-f to follow; --updater for the updater log)
  updater    run pending requests and the scheduled check (systemd entry point)
  backup     (not configured: backups are handled outside the app for now)
`

func runHost(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, hostUsage)
		return errors.New("missing host command")
	}
	l := host.DefaultLayout()
	runner := host.ExecRunner{}
	newUpdater := func(log *slog.Logger) *host.Updater {
		return &host.Updater{
			Layout: l, Runner: runner, Fetcher: host.HTTPFetcher{Runner: runner},
			Verifier: host.CosignVerifier{Runner: runner}, Health: host.HTTPHealth{}, Log: log,
		}
	}
	rest := args[1:] // #nosec G602 -- len(args) > 0 checked above
	switch args[0] { // #nosec G602
	case "install":
		return hostInstall(ctx, l, runner, newUpdater, rest, stdin, stdout)
	case "update", "rollback", "restart", "updater":
		if os.Geteuid() != 0 {
			return errors.New("must run as root (sudo)")
		}
		log, closeLog, err := updaterLogger(l, stdout)
		if err != nil {
			return err
		}
		defer closeLog()
		u := newUpdater(log)
		if args[0] == "updater" { // #nosec G602
			return u.Run(ctx)
		}
		return u.Do(ctx, control.Verb(args[0])) // #nosec G602
	case "status":
		return hostStatus(ctx, l, stdout)
	case "logs":
		return hostLogs(ctx, l, runner, rest, stdout)
	case "backup":
		return errors.New("backups are not configured in this build")
	case "help", "-h", "--help":
		_, err := fmt.Fprint(stdout, hostUsage)
		return err
	}
	fmt.Fprint(os.Stderr, hostUsage)
	return fmt.Errorf("unknown host command %q", args[0])
}

func hostInstall(ctx context.Context, l host.Layout, runner host.Runner, newUpdater func(*slog.Logger) *host.Updater, args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("host install", flag.ContinueOnError)
	var o host.InstallOptions
	var secretFile string
	fs.StringVar(&o.Host, "host", "ledgerlens.example.com", "public hostname served by nginx")
	fs.StringVar(&o.OIDCIssuer, "oidc-issuer", "", "Pocket ID issuer URL")
	fs.StringVar(&o.OIDCClientID, "oidc-client-id", "", "OIDC client id")
	fs.StringVar(&secretFile, "oidc-client-secret-file", "", "file with the OIDC client secret ('-' reads stdin); prompts when omitted")
	fs.BoolVar(&o.NoDeploy, "no-deploy", false, "write files and units only; do not deploy a release")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if os.Geteuid() != 0 {
		return errors.New("must run as root (sudo)")
	}
	switch secretFile {
	case "":
		if _, err := os.Stat(filepath.Join(l.SecretsDir(), "oidc-client-secret")); err != nil {
			_, _ = fmt.Fprint(os.Stderr, "OIDC client secret: ")
			if restore := hideInput(ctx); restore != nil {
				defer restore()
			}
			s, err := host.ReadSecretLine(stdin)
			_, _ = fmt.Fprintln(os.Stderr)
			if err != nil {
				return err
			}
			o.OIDCClientSecret = s
		}
	case "-":
		s, err := host.ReadSecretLine(stdin)
		if err != nil {
			return err
		}
		o.OIDCClientSecret = s
	default:
		b, err := os.ReadFile(secretFile) // #nosec G304 -- operator-supplied path, run as root by the operator
		if err != nil {
			return err
		}
		o.OIDCClientSecret = string(b)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	o.SelfPath = self
	log, closeLog, err := updaterLogger(l, stdout)
	if err != nil {
		// The control dir does not exist yet on a first install.
		log, closeLog = slog.New(slog.NewTextHandler(stdout, nil)), func() {}
	}
	defer closeLog()
	in := &host.Installer{Layout: l, Runner: runner, Updater: newUpdater(log)}
	return in.Install(ctx, o)
}

func hostStatus(ctx context.Context, l host.Layout, w io.Writer) error {
	st, err := control.Dir{Path: l.ControlDir()}.ReadStatus()
	if err != nil {
		return err
	}
	rel := func(r *control.Release) string {
		if r == nil {
			return "-"
		}
		return fmt.Sprintf("%s (%.19s)", r.Tag, r.Digest)
	}
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	p("state:     %s\ncurrent:   %s\nprevious:  %s\navailable: %s\nlast check: %s\n",
		st.State, rel(st.Current), rel(st.Previous), rel(st.Available), st.LastCheck.Format("2006-01-02 15:04 MST"))
	if st.Message != "" {
		p("message:   %s\n", st.Message)
	}
	if commit, err := (host.HTTPHealth{}).Commit(ctx); err != nil {
		p("health:    DOWN (%v)\n", err)
	} else {
		p("health:    ok (commit %.12s)\n", commit)
	}
	for _, e := range st.History {
		p("  %s %-8s %-4s %-7s %s\n", e.At.Local().Format("2006-01-02 15:04"), e.Action, e.Tag, e.Result, e.Message)
	}
	return nil
}

func hostLogs(ctx context.Context, l host.Layout, runner host.Runner, args []string, w io.Writer) error {
	fs := flag.NewFlagSet("host logs", flag.ContinueOnError)
	follow := fs.Bool("f", false, "follow")
	updater := fs.Bool("updater", false, "show the updater log instead of the app log")
	tail := fs.String("n", "200", "lines")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *updater {
		c := host.Cmd{Name: "tail", Args: []string{"-n", *tail}, Stdout: w}
		if *follow {
			c.Args = append(c.Args, "-f")
		}
		c.Args = append(c.Args, control.Dir{Path: l.ControlDir()}.LogPath())
		_, err := runner.Run(ctx, c)
		return err
	}
	a := []string{"compose", "-p", host.ComposeProject, "--project-directory", l.Root, "-f", l.ComposeFile(), "logs", "--tail", *tail}
	if *follow {
		a = append(a, "-f")
	}
	_, err := runner.Run(ctx, host.Cmd{Name: "docker", Args: a, Stdout: w})
	return err
}
