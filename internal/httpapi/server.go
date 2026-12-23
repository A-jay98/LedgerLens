package httpapi

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/a-jay98/ledgerlens/internal/admin"
	"github.com/a-jay98/ledgerlens/internal/buildinfo"
	"github.com/a-jay98/ledgerlens/internal/categorise"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/imports"
	"github.com/a-jay98/ledgerlens/internal/insights"
	"github.com/a-jay98/ledgerlens/internal/ledger"
	"github.com/a-jay98/ledgerlens/internal/links"
	"github.com/a-jay98/ledgerlens/internal/llm"
	"github.com/a-jay98/ledgerlens/internal/orders"
	"github.com/a-jay98/ledgerlens/internal/recurring"
)

// Pinger is a dependency the health check probes, e.g. the database pool.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps are the services the API is built on. Each feature adds its own.
type Deps struct {
	// Identity serves sign-in, the account and the household. Required.
	Identity *identity.Service
	// Admin serves the admin panel. Required.
	Admin *admin.Service
	// Feature services. Each area's handlers (one file per area) use theirs.
	Ledger     *ledger.Service
	Imports    *imports.Service
	LLM        *llm.Service
	Insights   *insights.Service
	Recurring  *recurring.Service
	Links      *links.Service
	Orders     *orders.Service
	Categorise *categorise.Service
	// MCP reports whether the MCP endpoint is switched on.
	MCP interface{ Enabled() bool }
	// Checks are probed by /api/health, keyed by the name reported to the client.
	Checks map[string]Pinger
}

// Server implements StrictServerInterface. Handlers live in one file per
// feature area.
type Server struct {
	identity   *identity.Service
	admin      *admin.Service
	ledger     *ledger.Service
	imports    *imports.Service
	llm        *llm.Service
	insights   *insights.Service
	recurring  *recurring.Service
	links      *links.Service
	orders     *orders.Service
	categorise *categorise.Service
	mcp        interface{ Enabled() bool }
	checks     map[string]Pinger
	now        func() time.Time

	mu       sync.Mutex
	cachedAt time.Time
	cached   Health
}

var _ StrictServerInterface = (*Server)(nil)

// NewServer returns the API implementation.
func NewServer(d Deps) *Server {
	return &Server{
		identity: d.Identity, admin: d.Admin, checks: d.Checks, now: time.Now,
		ledger: d.Ledger, imports: d.Imports, llm: d.LLM, insights: d.Insights,
		recurring: d.Recurring, links: d.Links, orders: d.Orders, categorise: d.Categorise, mcp: d.MCP,
	}
}

// healthTimeout bounds each dependency probe.
const healthTimeout = 2 * time.Second

// healthTTL bounds how often the unauthenticated endpoint can make the
// server probe its dependencies (database queries, a disk write).
const healthTTL = 3 * time.Second

// GetHealth reports the build and whether every dependency answers.
func (s *Server) GetHealth(ctx context.Context, _ GetHealthRequestObject) (GetHealthResponseObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cachedAt.IsZero() || s.now().Sub(s.cachedAt) >= healthTTL {
		s.cached, s.cachedAt = s.probe(ctx), s.now()
	}
	if s.cached.Status != HealthStatusOk {
		return GetHealth503JSONResponse(s.cached), nil
	}
	return GetHealth200JSONResponse(s.cached), nil
}

func (s *Server) probe(ctx context.Context) Health {
	bi := buildinfo.Get()
	h := Health{
		Status:  HealthStatusOk,
		Version: bi.Version,
		Commit:  bi.Commit,
		BuiltAt: bi.BuiltAt,
		Checks:  make(map[string]string, len(s.checks)),
	}
	for name, p := range s.checks {
		pctx, cancel := context.WithTimeout(ctx, healthTimeout)
		err := p.Ping(pctx)
		cancel()
		if err != nil {
			// /api/health is public; the cause (paths, roles, SQL) stays in the log.
			slog.WarnContext(ctx, "health check failed", "check", name, "err", err)
			h.Status = HealthStatusDegraded
			h.Checks[name] = "unavailable"
			continue
		}
		h.Checks[name] = "ok"
	}
	return h
}
