package app_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/app"
	"github.com/a-jay98/ledgerlens/internal/config"
	"github.com/a-jay98/ledgerlens/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func TestServeReportsHealthyAndStopsCleanly(t *testing.T) {
	pc := testdb.Config(t)
	cfg := config.Config{
		DatabaseURL:    fmt.Sprintf("host=%s user=%s dbname=%s", pc.ConnConfig.Host, pc.ConnConfig.User, pc.ConnConfig.Database),
		Listen:         freeAddr(t),
		PublicURL:      &url.URL{Scheme: "http", Host: "localhost:5173"},
		SecretKey:      []byte("0123456789abcdef0123456789abcdef"),
		DataDir:        t.TempDir(),
		TrustedProxies: nil,
	}
	if err := app.Migrate(t.Context(), cfg); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- app.Serve(ctx, cfg) }()

	var status int
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+cfg.Listen+"/api/health", nil)
		if resp, err := http.DefaultClient.Do(req); err == nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
			if status == http.StatusOK {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status != http.StatusOK {
		t.Fatalf("health = %d, want 200", status)
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Serve did not stop")
	}
}

func TestServeRefusesWhenSchemaBehind(t *testing.T) {
	pc := testdb.Config(t)
	pool, err := testdbPool(t, pc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "DELETE FROM goose_db_version WHERE version_id = (SELECT max(version_id) FROM goose_db_version)"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		DatabaseURL: fmt.Sprintf("host=%s user=%s dbname=%s", pc.ConnConfig.Host, pc.ConnConfig.User, pc.ConnConfig.Database),
		Listen:      freeAddr(t),
		PublicURL:   &url.URL{Scheme: "http", Host: "localhost:5173"},
		SecretKey:   []byte("0123456789abcdef0123456789abcdef"),
		DataDir:     t.TempDir(),
	}
	if err := app.Serve(t.Context(), cfg); err == nil {
		t.Fatal("Serve must refuse to start with pending migrations")
	}
}

func testdbPool(t *testing.T, pc *pgxpool.Config) (*pgxpool.Pool, error) {
	t.Helper()
	pool, err := pgxpool.NewWithConfig(t.Context(), pc)
	if err == nil {
		t.Cleanup(pool.Close)
	}
	return pool, err
}
