package mcpbridge_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/a-jay98/ledgerlens/internal/mcpbridge"
)

type echoIn struct {
	Text string `json:"text"`
}
type echoOut struct {
	Text string `json:"text"`
}

// upstream is a stateless MCP server that insists on a bearer token, like LedgerLens.
func upstream(t *testing.T, token string) *url.URL {
	t.Helper()
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		s := mcp.NewServer(&mcp.Implementation{Name: "up", Version: "1"}, nil)
		mcp.AddTool(s, &mcp.Tool{Name: "echo", Description: "echo"}, func(_ context.Context, _ *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, echoOut, error) {
			return nil, echoOut(in), nil
		})
		return s
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u
}

func connect(t *testing.T, endpoint *url.URL, token string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	a, b := mcp.NewInMemoryTransports()
	go func() { _ = mcpbridge.Run(ctx, a, endpoint, token, nil) }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func TestBridgeForwardsBothWaysWithTheToken(t *testing.T) {
	u := upstream(t, "llt_secret")
	cs := connect(t, u, "llt_secret")
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		t.Fatalf("%v %+v", err, tools)
	}
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "hi"}})
	if err != nil || res.IsError {
		t.Fatalf("%v %+v", err, res)
	}
	if got := res.StructuredContent.(map[string]any)["text"]; got != "hi" {
		t.Fatalf("%v", got)
	}
}

func TestBridgeWithAWrongTokenFailsRatherThanHanging(t *testing.T) {
	u := upstream(t, "llt_secret")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	go func() { _ = mcpbridge.Run(ctx, a, u, "llt_wrong", nil) }()
	if _, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil); err == nil {
		t.Fatal("connected with a wrong token")
	}
}

func TestCheckURL(t *testing.T) {
	for in, ok := range map[string]bool{
		"https://ledgerlens.example.com/api/mcp": true,
		"http://localhost:8080/api/mcp":          true,
		"http://127.0.0.1:8080/api/mcp":          true,
		"http://ledgerlens.example.com/api/mcp":  false,
		"http://192.168.1.5/api/mcp":             false,
		"ftp://x/api/mcp":                        false,
		"https://user:pw@x/api/mcp":              false,
		"/api/mcp":                               false,
		"":                                       false,
	} {
		if _, err := mcpbridge.CheckURL(in); (err == nil) != ok {
			t.Errorf("%q: err %v, want ok=%v", in, err, ok)
		}
	}
}

func TestReadToken(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "tok")
	if err := os.WriteFile(f, []byte("llt_abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if tok, err := mcpbridge.ReadToken(f, "X"); err != nil || tok != "llt_abc" {
		t.Fatalf("%q %v", tok, err)
	}
	t.Setenv("LL_TEST_TOKEN", " llt_env ")
	if tok, err := mcpbridge.ReadToken("", "LL_TEST_TOKEN"); err != nil || tok != "llt_env" {
		t.Fatalf("%q %v", tok, err)
	}
	if _, err := mcpbridge.ReadToken("", "LL_TEST_UNSET"); err == nil {
		t.Fatal("empty accepted")
	}
	if err := os.WriteFile(f, []byte("two words"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpbridge.ReadToken(f, "X"); err == nil {
		t.Fatal("spaces accepted")
	}
	if err := os.WriteFile(f, []byte(strings.Repeat("a", 5000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mcpbridge.ReadToken(f, "X"); err == nil {
		t.Fatal("huge file accepted")
	}
}
