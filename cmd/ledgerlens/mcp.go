package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/a-jay98/ledgerlens/internal/mcpbridge"
)

// runMCP is `ledgerlens mcp`. Standard output carries the protocol, so
// everything else, logs included, goes to standard error.
func runMCP(ctx context.Context, args []string) error {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	rawURL := fs.String("url", os.Getenv("LEDGERLENS_URL"), "the server's MCP endpoint, https://<host>/api/mcp (or $LEDGERLENS_URL)")
	tokenFile := fs.String("token-file", "", "file holding the token (or set $LEDGERLENS_TOKEN)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *rawURL == "" {
		return errors.New("--url is required")
	}
	endpoint, err := mcpbridge.CheckURL(*rawURL)
	if err != nil {
		return err
	}
	token, err := mcpbridge.ReadToken(*tokenFile, "LEDGERLENS_TOKEN")
	if err != nil {
		return err
	}
	return mcpbridge.Run(ctx, &mcp.StdioTransport{}, endpoint, token, nil)
}
