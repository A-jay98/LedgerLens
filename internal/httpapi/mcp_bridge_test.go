package httpapi

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestMCPThroughTheRealBridge builds the ledgerlens binary and drives
// `ledgerlens mcp` over stdio with an MCP client against a running server.
func TestMCPThroughTheRealBridge(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	e := newMCPEnv(t)
	e.flag(t, true)
	mine := e.txn(t, e.hh, e.card, "2026-03-03", -1234, "CORNER CAFE")
	e.categorise(t)
	secret, _ := e.token(t, "mcp:read")

	srv := httptest.NewServer(e.a.h)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	bin := filepath.Join(dir, "ledgerlens")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "github.com/a-jay98/ledgerlens/cmd/ledgerlens").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	tokenFile := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenFile, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "mcp", "--url", srv.URL+"/api/mcp", "--token-file", tokenFile)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect through the bridge: %v", err)
	}
	defer func() { _ = cs.Close() }()
	tools, err := cs.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 7 {
		t.Fatalf("%v %d", err, len(tools.Tools))
	}
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search_transactions", Arguments: map[string]any{"q": "cafe"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	if b, _ := res.StructuredContent.(map[string]any); b == nil || fmt.Sprint(b["total_count"]) != "1" {
		t.Fatalf("%+v (want the transaction %s)", res.StructuredContent, mine)
	}

	// A token file others can read is refused.
	if err := os.Chmod(tokenFile, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd2 := exec.CommandContext(ctx, bin, "mcp", "--url", srv.URL+"/api/mcp", "--token-file", tokenFile)
	if out, err := cmd2.CombinedOutput(); err == nil || !strings.Contains(string(out), "readable by other users") {
		t.Fatalf("%v %s", err, out)
	}
}
