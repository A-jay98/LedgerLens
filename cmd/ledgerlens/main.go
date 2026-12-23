// Command ledgerlens is the LedgerLens server.
//
//	ledgerlens serve     run the HTTP API and web app
//	ledgerlens migrate   apply pending database migrations
//	ledgerlens settings  list or reset runtime settings without signing in
//	ledgerlens mcp       bridge stdio to a server's MCP endpoint (Claude Desktop, Claude Code)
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
  mcp       connect an MCP client that speaks stdio (Claude Desktop, Claude Code)
            to a LedgerLens server: ledgerlens mcp --url https://<host>/api/mcp
            --token-file <file>  (or the token in $LEDGERLENS_TOKEN)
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
		if sub := args[1:]; len(sub) == 1 && sub[0] == "list" {
			return app.ListSettings(ctx, cfg, stdout)
		} else if len(sub) == 2 && sub[0] == "reset" {
			return app.ResetSetting(ctx, cfg, sub[1], stdout)
		}
		fmt.Fprint(os.Stderr, usage)
		return errors.New("usage: ledgerlens settings list | reset <key>")
	case "mcp":
		return runMCP(ctx, args[1:])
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
