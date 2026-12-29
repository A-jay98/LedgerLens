// Package app wires the server together: configuration, database, settings,
// logging, jobs and HTTP, started and stopped in the right order.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"time"

	"github.com/riverqueue/river"
	"golang.org/x/sync/errgroup"

	"github.com/a-jay98/ledgerlens/internal/admin"
	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/buildinfo"
	"github.com/a-jay98/ledgerlens/internal/categorise"
	"github.com/a-jay98/ledgerlens/internal/config"
	"github.com/a-jay98/ledgerlens/internal/db"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/httpapi"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/identity/oidc"
	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/insights"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/links"
	"github.com/a-jay98/ledgerlens/internal/llm"
	"github.com/a-jay98/ledgerlens/internal/logging"
	"github.com/a-jay98/ledgerlens/internal/mcpserver"
	"github.com/a-jay98/ledgerlens/internal/orders"
	"github.com/a-jay98/ledgerlens/internal/pipeline"
	"github.com/a-jay98/ledgerlens/internal/recurring"
	"github.com/a-jay98/ledgerlens/internal/settings"
	"github.com/a-jay98/ledgerlens/internal/statement"
	"github.com/a-jay98/ledgerlens/internal/statement/parsers"
	"github.com/a-jay98/ledgerlens/internal/web"
)

// shutdownTimeout bounds each shutdown stage (HTTP drain, job drain).
const shutdownTimeout = 10 * time.Second

// Migrate applies every pending migration (the compose `migrate` one-shot).
func Migrate(ctx context.Context, cfg config.Config) error {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	return db.Migrate(ctx, pool)
}

// Serve runs the server until ctx ends, then shuts down in order: stop
// accepting requests, drain jobs, flush logs, close the database.
func Serve(ctx context.Context, cfg config.Config) error {
	level := new(slog.LevelVar)
	level.Set(cfg.LogLevel)
	slog.SetDefault(logging.New(os.Stdout, level, nil))

	bi := buildinfo.Get()
	slog.InfoContext(ctx, "starting", "version", bi.Version, "commit", bi.Commit)

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	schema, err := db.NewSchemaCheck(pool)
	if err != nil {
		return err
	}
	defer func() { _ = schema.Close() }()
	if err := schema.Ping(ctx); err != nil {
		return fmt.Errorf("refusing to serve: %w", err)
	}

	store, err := settings.NewStore(pool, cfg.SecretKey)
	if err != nil {
		return err
	}
	if err := store.Load(ctx); err != nil {
		return err
	}

	// From here on, log lines also go to app_log for the admin panel.
	sink := logging.NewSink(pool, logging.DefaultQueueSize)
	sinkCtx, stopSink := context.WithCancel(context.WithoutCancel(ctx))
	sinkDone := make(chan struct{})
	go func() { sink.Run(sinkCtx); close(sinkDone) }()
	defer func() { stopSink(); <-sinkDone }()
	slog.SetDefault(logging.New(os.Stdout, level, sink))
	logging.FollowSetting(store, level, cfg.LogLevel)

	blobs, err := blob.NewFS(cfg.BlobDir(), cfg.SecretKey)
	if err != nil {
		return err
	}

	// Every request is recorded in access_log, off the request path.
	access := audit.NewAccessWriter(pool, audit.DefaultAccessQueue)
	accessCtx, stopAccess := context.WithCancel(context.WithoutCancel(ctx))
	accessDone := make(chan struct{})
	go func() { access.Run(accessCtx); close(accessDone) }()
	defer func() { stopAccess(); <-accessDone }()

	sweepers := []jobs.Sweeper{jobs.AppLogSweeper(pool)}
	sweepers = append(sweepers, audit.Sweepers(pool)...)
	sweepers = append(sweepers, identity.Sweepers(pool)...)
	sweepers = append(sweepers, llm.Sweepers(pool)...)
	// The after-import job needs the services' steps and the services need
	// the job client, so steps are registered once both exist.
	runner := pipeline.NewRunner()
	llmWorker := llm.NewWorker()
	importRunner := imports.NewRunner()
	receiptRunner := orders.NewReceiptRunner()
	queues := map[string]river.QueueConfig{}
	maps.Copy(queues, pipeline.Queues())
	maps.Copy(queues, imports.OCRQueues())
	maps.Copy(queues, orders.ReceiptQueues())
	jobClient, err := jobs.New(jobs.Deps{
		Pool:     pool,
		Settings: store,
		Sweepers: sweepers,
		Logger:   slog.Default(),
		Workers:  []func(*river.Workers) error{runner.Workers(), importRunner.Workers(), receiptRunner.Workers(), llmWorker.Workers()},
		Queues:   queues,
	})
	if err != nil {
		return err
	}
	baseExtractor := &statement.FileExtractor{}
	// The llm service re-runs the categorise step after storing suggestions.
	categoriser := categorise.New(categorise.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient})
	importsSvc := imports.New(imports.Config{
		Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient,
		Registry:  statement.NewRegistry(parsers.All()...),
		Extractor: baseExtractor, OCR: &statement.OCRExtractor{Base: baseExtractor}, Redact: statement.Redact,
	})
	svc := struct {
		Ledger     *ledger.Service
		Imports    *imports.Service
		LLM        *llm.Service
		Insights   *insights.Service
		Recurring  *recurring.Service
		Links      *links.Service
		Orders     *orders.Service
		Categorise *categorise.Service
	}{
		Ledger:     ledger.New(ledger.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient}),
		Imports:    importsSvc,
		LLM:        llm.New(llm.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient, Worker: llmWorker, Categorise: categoriser.Run, BatchPause: 6 * time.Second}),
		Insights:   insights.New(insights.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient, DueStatements: importsSvc.DueStatements}),
		Recurring:  recurring.New(recurring.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient}),
		Links:      links.New(links.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient, Categorise: categoriser.Run}),
		Orders:     orders.New(orders.Config{Pool: pool, Settings: store, Blobs: blobs, Jobs: jobClient}),
		Categorise: categoriser,
	}
	mcpSvc := mcpserver.New(mcpserver.Config{
		Pool: pool, Settings: store, PublicURL: cfg.PublicURL,
		Ledger: svc.Ledger, Insights: svc.Insights, Recurring: svc.Recurring, Orders: svc.Orders, Links: svc.Links,
	})
	importRunner.Bind(svc.Imports)
	receiptRunner.Bind(svc.Orders)
	// Order matters: categorise, then links, then orders, then estimates, then recurring.
	if err := runner.Register(
		pipeline.Step{Name: "categorise", Run: svc.Categorise.Run},
		pipeline.Step{Name: "links", Run: svc.Links.Run},
		pipeline.Step{Name: "orders", Run: svc.Orders.Run},
		pipeline.Step{Name: "estimates", Run: svc.Orders.RunEstimates},
		pipeline.Step{Name: "recurring", Run: svc.Recurring.Run},
		pipeline.Step{Name: "llm", Run: svc.LLM.Enqueue},
	); err != nil {
		return err
	}

	var provider identity.Provider
	if cfg.OIDCIssuer != "" {
		p, err := oidc.New(oidc.Config{
			Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret,
			RedirectURL:           cfg.PublicURL.JoinPath("/api/auth/callback").String(),
			PostLogoutRedirectURL: cfg.PublicURL.JoinPath("/login").String(),
		})
		if err != nil {
			return err
		}
		provider = p
	} else {
		slog.WarnContext(ctx, "OIDC is not configured: sign-in is unavailable (set LEDGERLENS_OIDC_ISSUER, _CLIENT_ID, _CLIENT_SECRET_FILE)")
	}
	ids, err := identity.New(identity.Config{
		Pool: pool, Settings: store, Provider: provider, SecretKey: cfg.SecretKey, PublicURL: cfg.PublicURL,
		OnHouseholdCreated: ledger.EnsureDefaults,
	})
	if err != nil {
		return err
	}

	// Households that predate a seed (or the ledger itself) get it now.
	if err := svc.Ledger.EnsureAllDefaults(ctx); err != nil {
		return err
	}

	handler, err := httpapi.NewHandler(
		httpapi.NewServer(httpapi.Deps{
			Identity: ids,
			Admin:    admin.New(admin.Config{Pool: pool, Settings: store, Jobs: jobClient, DataDir: cfg.DataDir}),

			Ledger: svc.Ledger, Imports: svc.Imports, LLM: svc.LLM, Insights: svc.Insights,
			Recurring: svc.Recurring, Links: svc.Links, Orders: svc.Orders, Categorise: svc.Categorise, MCP: mcpSvc,

			Checks: map[string]httpapi.Pinger{"database": pool, "schema": schema, "data": blobs},
		}),
		httpapi.Options{
			PublicURL:      cfg.PublicURL,
			TrustedProxies: cfg.TrustedProxies,
			AccessLog:      accessLogger{access},
			Session:        httpapi.SessionLoader(ids),
			Authorizer:     httpapi.IdentityAuthorizer{},
			MCP:            mcpSvc.Handler(),
			SPA:            web.FS(),
		},
	)
	if err != nil {
		return err
	}
	srv := httpapi.NewHTTPServer(cfg.Listen, handler)

	// Shutdown order: stop accepting and drain HTTP first, then drain jobs, so
	// no in-flight request enqueues work into a stopping client.
	httpStopped := make(chan struct{})
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return store.Run(gctx) })
	g.Go(func() error {
		// River's own context must outlive gctx so Stop can drain gracefully.
		if err := jobClient.Start(context.WithoutCancel(gctx)); err != nil {
			return fmt.Errorf("start jobs: %w", err)
		}
		// Changed rules for filing suggestions apply to what already waits in Review.
		recategorise := func() {
			hhs, err := dbq.New(pool).ListAllHouseholdIDs(gctx)
			if err != nil {
				slog.WarnContext(gctx, "recategorise: list households", "err", err)
				return
			}
			for _, h := range hhs {
				if err := pipeline.Enqueue(gctx, jobClient, h); err != nil {
					slog.WarnContext(gctx, "recategorise: enqueue", "household", h, "err", err)
				}
			}
		}
		for _, key := range []string{categorise.AutoAccept.Key(), categorise.AutoAcceptAt.Key(), categorise.AutoAcceptMaxCents.Key(), categorise.ConfidentAt.Key()} {
			store.OnChange(key, func() { go recategorise() })
		}
		go recategorise()
		<-gctx.Done()
		<-httpStopped
		sctx, cancel := context.WithTimeout(context.WithoutCancel(gctx), shutdownTimeout)
		defer cancel()
		if err := jobClient.Stop(sctx); err != nil {
			// Running jobs outlived the grace period: cancel them, so they
			// release their connections before the pool closes.
			slog.WarnContext(sctx, "jobs did not stop in time; cancelling", "err", err)
			cctx, ccancel := context.WithTimeout(context.WithoutCancel(gctx), shutdownTimeout)
			defer ccancel()
			if err := jobClient.StopAndCancel(cctx); err != nil {
				slog.ErrorContext(cctx, "jobs did not cancel", "err", err)
			}
		}
		return nil
	})
	g.Go(func() error {
		slog.InfoContext(gctx, "listening", "addr", cfg.Listen)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
	g.Go(func() error {
		<-gctx.Done()
		defer close(httpStopped)
		sctx, cancel := context.WithTimeout(context.WithoutCancel(gctx), shutdownTimeout)
		defer cancel()
		return srv.Shutdown(sctx)
	})
	err = g.Wait()
	slog.InfoContext(ctx, "stopped", "err", err)
	return err
}

// accessLogger feeds the HTTP pipeline's access records to access_log.
type accessLogger struct{ w *audit.AccessWriter }

func (a accessLogger) LogAccess(_ context.Context, rec httpapi.AccessRecord) {
	a.w.Log(audit.Access{
		Time: rec.Time, Duration: rec.Duration, Method: rec.Method, Route: rec.Route,
		Path: rec.Path, Status: rec.Status, Request: rec.Request,
	})
}
