// Package llm asks a language model to categorise merchants the household has
// never been seen before, and nothing else. See docs/llm.md for what may be
// sent to a provider; request.go is the only place a request body is built.
package llm

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Config is what the llm service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Blobs    blob.Store
	Jobs     *jobs.Client
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Worker, when set, is bound to the service so the llm.suggest job can run.
	Worker *Worker
	// Categorise re-runs the categorise pipeline step for a household after
	// suggestions are stored. Nil skips it.
	Categorise func(ctx context.Context, household uuid.UUID) error
	// HTTPClient is used for provider calls; a 60 s client when nil.
	HTTPClient *http.Client
	// Endpoints overrides a provider's base URL by id (tests point these at
	// fake servers).
	Endpoints map[string]string
	// BatchPause is the wait between two requests of one run, to stay under
	// the providers' free per-minute limits. Zero means none.
	BatchPause time.Duration
}

// Service is the llm feature.
type Service struct {
	pool       *pgxpool.Pool
	settings   *settings.Store
	jobs       *jobs.Client
	now        func() time.Time
	categorise func(ctx context.Context, household uuid.UUID) error
	hc         *http.Client
	endpoints  map[string]string
	pause      time.Duration
	calls      *callLog
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	hc := c.HTTPClient
	if hc == nil {
		hc = defaultHTTPClient()
	}
	s := &Service{
		pool: c.Pool, settings: c.Settings, jobs: c.Jobs, now: now,
		categorise: c.Categorise, hc: hc, endpoints: c.Endpoints, pause: c.BatchPause, calls: &callLog{},
	}
	if c.Worker != nil {
		c.Worker.svc.Store(s)
	}
	return s
}

func (s *Service) baseURL(id, def string) string {
	if u, ok := s.endpoints[id]; ok {
		return u
	}
	return def
}

// Providers returns the configured providers in the order they are tried:
// Gemini, Groq, then the custom one. Empty when disabled or without a key.
func (s *Service) Providers() []Provider {
	if !Enabled.Get(s.settings) {
		return nil
	}
	return s.configured()
}

func (s *Service) configured() []Provider {
	var out []Provider
	if k := strings.TrimSpace(GeminiAPIKey.Get(s.settings)); k != "" {
		out = append(out, Provider{ID: "gemini", BaseURL: s.baseURL("gemini", geminiBaseURL), APIKey: k, Model: s.model("gemini")})
	}
	if k := strings.TrimSpace(GroqAPIKey.Get(s.settings)); k != "" {
		out = append(out, Provider{ID: "groq", BaseURL: s.baseURL("groq", groqBaseURL), APIKey: k, Model: s.model("groq")})
	}
	if u, m := strings.TrimSpace(CustomBaseURL.Get(s.settings)), strings.TrimSpace(CustomModel.Get(s.settings)); u != "" && m != "" {
		out = append(out, Provider{ID: "custom", BaseURL: s.baseURL("custom", u), APIKey: strings.TrimSpace(CustomAPIKey.Get(s.settings)), Model: m})
	}
	return out
}

// model is the model id to use for a provider: the saved setting, unless it
// names a model the provider has retired or that has no usable free tier, in
// which case the current default stands in so an old install keeps working.
func (s *Service) model(id string) string {
	switch id {
	case "gemini":
		m := strings.TrimSpace(GeminiModel.Get(s.settings))
		if _, old := retiredModels[m]; old || m == "" {
			return DefaultGeminiModel
		}
		return m
	case "groq":
		m := strings.TrimSpace(GroqModel.Get(s.settings))
		if _, old := retiredModels[m]; old || m == "" {
			return DefaultGroqModel
		}
		return m
	}
	return ""
}

func (s *Service) dayStart() time.Time {
	n := s.now().In(time.Local)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
}

func (s *Service) monthStart() time.Time {
	n := s.now().In(time.Local)
	return time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, time.UTC)
}

type atomicService struct{ v atomic.Pointer[Service] }

func (a *atomicService) Load() *Service   { return a.v.Load() }
func (a *atomicService) Store(s *Service) { a.v.Store(s) }
