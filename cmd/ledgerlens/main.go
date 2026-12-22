// Command ledgerlens is the LedgerLens server.
//
//	ledgerlens serve     run the HTTP API and web app
//	ledgerlens migrate   apply pending database migrations
//	ledgerlens settings  list or reset runtime settings without signing in
//	ledgerlens version   print the build
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	_ "time/tzdata" // zone names must resolve in the minimal image

	"github.com/a-jay98/ledgerlens/internal/app"
	"github.com/a-jay98/ledgerlens/internal/buildinfo"
	"github.com/a-jay98/ledgerlens/internal/config"
)

const usage = `usage: ledgerlens <command>

commands:
  serve     run the HTTP API and web app
  migrate   apply pending database migrations
  settings  break-glass: "settings list" shows changed settings,
            "settings reset <key>" restores a default
            (docker compose exec ledgerlens ledgerlens settings …)
  version   print the build
`

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout)
	stop()
	if err != nil {
		slog.Error("exiting", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("missing command")
	}
	switch args[0] {
	case "serve":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return app.Serve(ctx, cfg)
	case "migrate":
		cfg, err := config.LoadMigrate()
		if err != nil {
			return err
		}
		return app.Migrate(ctx, cfg)
	case "settings":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		switch {
		case len(args) == 2 && args[1] == "list":
			return app.ListSettings(ctx, cfg, stdout)
		case len(args) == 3 && args[1] == "reset":
			return app.ResetSetting(ctx, cfg, args[2], stdout)
		}
		fmt.Fprint(os.Stderr, usage)
		return errors.New("usage: ledgerlens settings list | reset <key>")
	case "version":
		bi := buildinfo.Get()
		_, err := fmt.Fprintf(stdout, "ledgerlens %s (%s, built %s)\n", bi.Version, bi.Commit, bi.BuiltAt)
		return err
	case "help", "-h", "--help":
		_, err := fmt.Fprint(stdout, usage)
		return err
	default:
		fmt.Fprint(os.Stderr, usage)
		return fmt.Errorf("unknown command %q", args[0])
	}
}
