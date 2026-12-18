// Package app wires the process: serve and migrate.
package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-jay98/ledgerlens/internal/config"
	"github.com/a-jay98/ledgerlens/internal/httpapi"
	"github.com/a-jay98/ledgerlens/internal/web"
)

// Serve runs the HTTP server until ctx is cancelled.
func Serve(ctx context.Context, cfg config.Config) error {
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           httpapi.NewRouter(web.FS()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", cfg.Listen)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Migrate applies pending database migrations. There is no database yet
// (arrives with the backend foundation), so this is a no-op the compose
// `migrate` service can already call.
func Migrate(context.Context, config.Config) error {
	slog.Info("no migrations yet")
	return nil
}
