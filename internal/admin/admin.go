// Package admin is the operator's window into the running app: status, logs,
// jobs and runtime settings. Everything here needs an admin whose group was
// re-confirmed recently (identity.RequireAdmin); the HTTP routes check the
// same through x-roles, this is the second line.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/a-jay98/ledgerlens/internal/audit"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Errors the HTTP layer maps to problems.
var (
	ErrJobNotFound = errors.New("job not found")
	// ErrUnknownSetting means no setting with that key is declared.
	ErrUnknownSetting = settings.ErrUnknownKey
)

// Default and maximum page sizes.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// Config is what New needs.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	Jobs     *jobs.Client
	// DataDir is the directory whose free space the overview reports.
	DataDir string
	// ThermalDir is where the host lists thermal zones. Default /sys/class/thermal.
	ThermalDir string
	Now        func() time.Time // default time.Now
}

// Service answers the admin panel.
type Service struct {
	pool       *pgxpool.Pool
	q          *dbq.Queries
	settings   *settings.Store
	jobs       *jobs.Client
	dataDir    string
	thermalDir string
	now        func() time.Time
	started    time.Time
}

// New returns the admin service; its start time is now.
func New(c Config) *Service {
	s := &Service{
		pool: c.Pool, q: dbq.New(c.Pool), settings: c.Settings, jobs: c.Jobs,
		dataDir: c.DataDir, thermalDir: c.ThermalDir, now: c.Now,
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.thermalDir == "" {
		s.thermalDir = "/sys/class/thermal"
	}
	s.started = s.now()
	return s
}

func clampLimit(n int) int32 {
	switch {
	case n <= 0:
		return DefaultLimit
	case n > MaxLimit:
		return MaxLimit
	}
	return int32(n) //nolint:gosec // bounded above
}

// --- overview ---------------------------------------------------------------------

// Disk is the free and total space of a filesystem.
type Disk struct {
	Path             string
	FreeBytes, Total int64
}

// Overview is the instance's status, minus build info and health checks,
// which the HTTP layer adds.
type Overview struct {
	StartedAt   time.Time
	DataDisk    *Disk
	CPUTempC    *float64
	Jobs        map[string]int
	Errors24h   int64
	Warnings24h int64
	Users       struct{ Total, Pending, Admins, ActiveSessions int64 }
}

// Overview gathers the instance's vital signs.
func (s *Service) Overview(ctx context.Context) (Overview, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return Overview{}, err
	}
	now := s.now()
	o := Overview{StartedAt: s.started, DataDisk: s.disk(), CPUTempC: s.cpuTemp(), Jobs: map[string]int{}}

	rows, err := s.pool.Query(ctx, `SELECT state::text, count(*) FROM river_job GROUP BY state`)
	if err != nil {
		return Overview{}, fmt.Errorf("count jobs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return Overview{}, err
		}
		o.Jobs[state] = n
	}
	if err := rows.Err(); err != nil {
		return Overview{}, err
	}

	p, err := s.q.CountAppLogProblemsSince(ctx, now.Add(-24*time.Hour))
	if err != nil {
		return Overview{}, err
	}
	o.Errors24h, o.Warnings24h = p.Errors, p.Warnings
	u, err := s.q.CountUsers(ctx)
	if err != nil {
		return Overview{}, err
	}
	o.Users.Total, o.Users.Admins, o.Users.Pending = u.Total, u.Admins, u.Pending
	if o.Users.ActiveSessions, err = s.q.CountActiveSessions(ctx, now); err != nil {
		return Overview{}, err
	}
	return o, nil
}

func (s *Service) disk() *Disk {
	if s.dataDir == "" {
		return nil
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(s.dataDir, &st); err != nil {
		return nil
	}
	bs := int64(st.Bsize)                                                                         //nolint:gosec,unconvert // field width differs per OS
	return &Disk{Path: s.dataDir, FreeBytes: int64(st.Bavail) * bs, Total: int64(st.Blocks) * bs} //nolint:gosec,unconvert
}

// cpuTemp is the hottest thermal zone in °C; nil when the host has none
// (a laptop VM, macOS).
func (s *Service) cpuTemp() *float64 {
	zones, _ := filepath.Glob(filepath.Join(s.thermalDir, "thermal_zone*", "temp"))
	var hottest *float64
	for _, z := range zones {
		b, err := os.ReadFile(z) //nolint:gosec // z comes from globbing the configured thermal directory
		if err != nil {
			continue
		}
		milli, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil {
			continue
		}
		if c := milli / 1000; hottest == nil || c > *hottest {
			hottest = &c
		}
	}
	return hottest
}

// --- logs -------------------------------------------------------------------------

// LogFilter selects application log lines.
type LogFilter struct {
	MinLevel  string // debug|info|warn|error, default debug
	Query     string
	RequestID string
	Since     *time.Time
	BeforeID  *int64
	AfterID   *int64
	Limit     int
}

// slog levels as stored in app_log.level.
var levelValue = map[string]int16{"debug": -4, "info": 0, "warn": 4, "error": 8}

// LevelName is the name of a stored slog level.
func LevelName(v int16) string {
	switch {
	case v >= 8:
		return "error"
	case v >= 4:
		return "warn"
	case v >= 0:
		return "info"
	}
	return "debug"
}

// ListLogs returns log lines, newest first.
func (s *Service) ListLogs(ctx context.Context, f LogFilter) ([]dbq.AppLog, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	minLevel, ok := levelValue[f.MinLevel]
	if !ok {
		minLevel = levelValue["debug"]
	}
	p := dbq.ListAppLogParams{MinLevel: minLevel, BeforeID: f.BeforeID, AfterID: f.AfterID, Since: f.Since, RowLimit: clampLimit(f.Limit)}
	if f.RequestID != "" {
		p.RequestID = &f.RequestID
	}
	if f.Query != "" {
		pat := likePattern(f.Query)
		p.Pattern = &pat
	}
	return s.q.ListAppLog(ctx, p)
}

// likePattern turns user text into a literal-substring ILIKE pattern.
func likePattern(text string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(text) + "%"
}

// --- access log and audit trail ----------------------------------------------------

// AccessFilter selects request log rows.
type AccessFilter struct {
	MinStatus *int
	UserID    *uuid.UUID
	Path      string
	BeforeID  *int64
	Limit     int
}

// ListAccess returns request log rows, newest first.
func (s *Service) ListAccess(ctx context.Context, f AccessFilter) ([]dbq.ListAccessLogRow, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	p := dbq.ListAccessLogParams{BeforeID: f.BeforeID, UserID: f.UserID, RowLimit: clampLimit(f.Limit)}
	if f.MinStatus != nil {
		v := int32(*f.MinStatus) //nolint:gosec // validated 100..599 by the spec
		p.MinStatus = &v
	}
	if f.Path != "" {
		pat := likePattern(f.Path)
		p.PathPattern = &pat
	}
	return s.q.ListAccessLog(ctx, p)
}

// AuditFilter selects audit events.
type AuditFilter struct {
	Action   string
	ActorID  *uuid.UUID
	BeforeID *int64
	Limit    int
}

// ListAudit returns audit events, newest first.
func (s *Service) ListAudit(ctx context.Context, f AuditFilter) ([]dbq.ListAuditEventsRow, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	p := dbq.ListAuditEventsParams{BeforeID: f.BeforeID, ActorID: f.ActorID, RowLimit: clampLimit(f.Limit)}
	if f.Action != "" {
		p.Action = &f.Action
	}
	return s.q.ListAuditEvents(ctx, p)
}

// --- jobs -------------------------------------------------------------------------

// JobFilter selects background jobs.
type JobFilter struct {
	State string
	Kind  string
	Limit int
}

// ListJobs returns jobs, newest first.
func (s *Service) ListJobs(ctx context.Context, f JobFilter) ([]*rivertype.JobRow, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	limit := int(clampLimit(f.Limit))
	params := river.NewJobListParams().OrderBy(river.JobListOrderByID, river.SortOrderDesc).First(limit)
	if f.State != "" {
		params = params.States(rivertype.JobState(f.State))
	}
	if f.Kind != "" {
		params = params.Kinds(f.Kind)
	}
	res, err := s.jobs.JobList(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	return res.Jobs, nil
}

// RetryJob makes a job run again now.
func (s *Service) RetryJob(ctx context.Context, id int64) (*rivertype.JobRow, error) {
	return s.controlJob(ctx, id, "job.retry", s.jobs.JobRetry)
}

// CancelJob stops a job that hasn't finished.
func (s *Service) CancelJob(ctx context.Context, id int64) (*rivertype.JobRow, error) {
	return s.controlJob(ctx, id, "job.cancel", s.jobs.JobCancel)
}

func (s *Service) controlJob(ctx context.Context, id int64, action string, do func(context.Context, int64) (*rivertype.JobRow, error)) (*rivertype.JobRow, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	row, err := do(ctx, id)
	if errors.Is(err, river.ErrNotFound) {
		return nil, ErrJobNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", action, err)
	}
	err = audit.Record(ctx, s.pool, action, audit.Target{Type: "job", ID: strconv.FormatInt(id, 10)}, nil,
		map[string]any{"kind": row.Kind, "state": string(row.State)})
	return row, err
}

// --- settings ---------------------------------------------------------------------

// ListSettings returns every declared setting with its effective value.
func (s *Service) ListSettings(ctx context.Context) ([]settings.View, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	return s.settings.List(), nil
}

// SetSetting validates and stores raw, audited in the same transaction.
func (s *Service) SetSetting(ctx context.Context, key string, raw json.RawMessage) (settings.View, error) {
	p, err := identity.RequireAdmin(ctx)
	if err != nil {
		return settings.View{}, err
	}
	if err := identity.GuardSetting(ctx, key, raw); err != nil {
		return settings.View{}, err
	}
	return s.changeSetting(ctx, key, "setting.set", func(tx pgx.Tx) (settings.Change, error) {
		return s.settings.SetTx(ctx, tx, key, raw, &p.UserID)
	})
}

// ResetSetting deletes the stored value so the default applies again.
func (s *Service) ResetSetting(ctx context.Context, key string) (settings.View, error) {
	if _, err := identity.RequireAdmin(ctx); err != nil {
		return settings.View{}, err
	}
	if err := identity.GuardSetting(ctx, key, nil); err != nil {
		return settings.View{}, err
	}
	return s.changeSetting(ctx, key, "setting.reset", func(tx pgx.Tx) (settings.Change, error) {
		return s.settings.ResetTx(ctx, tx, key)
	})
}

func (s *Service) changeSetting(ctx context.Context, key, action string, change func(pgx.Tx) (settings.Change, error)) (settings.View, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		ch, err := change(tx)
		if err != nil {
			return err
		}
		before, after := ch.Before, ch.After
		if ch.Secret { // the audit trail records that a secret changed, never what it was
			before, after = map[string]bool{"set": ch.WasSet}, map[string]bool{"set": ch.IsSet}
		}
		return audit.Record(ctx, tx, action, audit.Target{Type: "setting", ID: key}, before, after)
	})
	if err != nil {
		return settings.View{}, err
	}
	if err := s.settings.Refresh(ctx, key); err != nil {
		return settings.View{}, err
	}
	v, _ := s.settings.View(key)
	return v, nil
}

// IP renders an inet column for the API.
func IP(a *netip.Addr) *string {
	if a == nil {
		return nil
	}
	s := a.String()
	return &s
}
