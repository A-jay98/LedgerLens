// Package mcpbridge is `ledgerlens mcp`: it lets an MCP client that only
// speaks stdio (Claude Desktop, Claude Code) use a LedgerLens server's MCP
// endpoint over HTTPS. It forwards messages both ways and adds the person's
// token to each request; it understands none of them.
package mcpbridge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxTokenFile caps the token file, so a wrong path can't be read whole.
const maxTokenFile = 4096

// ReadToken reads the token from path (or, when path is empty, from the
// environment variable envName). Tokens are never taken from arguments, where
// any local user could see them in the process list.
func ReadToken(path, envName string) (string, error) {
	var raw string
	if path != "" {
		f, err := os.Open(path) //nolint:gosec // the person names their own token file
		if err != nil {
			return "", fmt.Errorf("read token file: %w", err)
		}
		defer func() { _ = f.Close() }()
		if st, err := f.Stat(); err == nil && runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 {
			return "", fmt.Errorf("token file %s is readable by other users: run chmod 600 on it", path)
		}
		b, err := io.ReadAll(io.LimitReader(f, maxTokenFile+1))
		if err != nil {
			return "", fmt.Errorf("read token file: %w", err)
		}
		if len(b) > maxTokenFile {
			return "", errors.New("token file is too large to be a token")
		}
		raw = string(b)
	} else {
		raw = os.Getenv(envName)
	}
	tok := strings.TrimSpace(raw)
	if tok == "" {
		return "", fmt.Errorf("no token: give --token-file or set %s", envName)
	}
	if strings.ContainsAny(tok, " \t\r\n") {
		return "", errors.New("the token must be one line with no spaces")
	}
	return tok, nil
}

// CheckURL accepts an https URL, or http only to this computer: the token
// travels in every request, so it must not cross a network in clear text.
func CheckURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, errors.New("--url must be like https://ledgerlens.example.com/api/mcp")
	}
	switch u.Scheme {
	case "https":
	case "http":
		ip := net.ParseIP(u.Hostname())
		if u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return nil, errors.New("--url must be https (plain http is allowed only for localhost)")
		}
	default:
		return nil, errors.New("--url must be https")
	}
	return u, nil
}

// bearer adds the token to every request, and only to requests for the
// endpoint's own origin.
type bearer struct {
	token  string
	origin string
	next   http.RoundTripper
}

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme+"://"+r.URL.Host != b.origin {
		return nil, errors.New("refusing to send the token to another origin")
	}
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(r)
}

// Run connects down (the MCP client side, normally stdio) to the server at
// endpoint and forwards until either side closes.
func Run(ctx context.Context, down mcp.Transport, endpoint *url.URL, token string, base http.RoundTripper) error {
	if base == nil {
		base = http.DefaultTransport
	}
	up := &mcp.StreamableClientTransport{
		Endpoint: endpoint.String(),
		HTTPClient: &http.Client{
			Transport: bearer{token: token, origin: endpoint.Scheme + "://" + endpoint.Host, next: base},
		},
		// The server is stateless and has nothing to push.
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	dc, err := down.Connect(ctx)
	if err != nil {
		return fmt.Errorf("start stdio: %w", err)
	}
	uc, err := up.Connect(ctx)
	if err != nil {
		_ = dc.Close()
		return fmt.Errorf("connect to LedgerLens: %w", err)
	}
	var (
		wg   sync.WaitGroup
		once sync.Once
		fail error
	)
	stop := func(err error) {
		once.Do(func() {
			fail = err
			cancel()
			_ = dc.Close()
			_ = uc.Close()
		})
	}
	pipe := func(from, to mcp.Connection) {
		defer wg.Done()
		for {
			msg, err := from.Read(ctx)
			if err != nil {
				stop(err)
				return
			}
			if err := to.Write(ctx, msg); err != nil {
				stop(err)
				return
			}
		}
	}
	wg.Add(2)
	go pipe(dc, uc)
	go pipe(uc, dc)
	wg.Wait()
	if fail == nil || errors.Is(fail, io.EOF) || errors.Is(fail, context.Canceled) || errors.Is(fail, mcp.ErrConnectionClosed) {
		return nil
	}
	return fail
}
