package httpapi

// Handlers for the admin panel. The logic lives in internal/admin; these
// map types.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/riverqueue/river/rivertype"

	"github.com/a-jay98/ledgerlens/internal/admin"
	"github.com/a-jay98/ledgerlens/internal/db/dbq"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Problem codes of the admin area.
const (
	CodeUnknownSetting = "unknown_setting"
	CodeJobNotFound    = "job_not_found"
)

// adminProblem maps an admin or settings error to a problem.
func adminProblem(err error) (status int, code, detail string, ok bool) {
	var ve *settings.ValidationError
	switch {
	case errors.As(err, &ve):
		return http.StatusBadRequest, CodeInvalidValue, ve.Error(), true
	case errors.Is(err, admin.ErrUnknownSetting):
		return http.StatusNotFound, CodeUnknownSetting, "", true
	case errors.Is(err, admin.ErrJobNotFound):
		return http.StatusNotFound, CodeJobNotFound, "", true
	}
	return 0, "", "", false
}

// AdminOverview implements StrictServerInterface.
func (s *Server) AdminOverview(ctx context.Context, _ AdminOverviewRequestObject) (AdminOverviewResponseObject, error) {
	o, err := s.admin.Overview(ctx)
	if err != nil {
		return nil, err
	}
	h := s.probe(ctx)
	out := AdminOverview{
		Version: h.Version, Commit: h.Commit, BuiltAt: h.BuiltAt, StartedAt: o.StartedAt, Checks: h.Checks,
		Jobs: o.Jobs,
	}
	if o.DataDisk != nil {
		out.DataDisk = &DiskUsage{Path: o.DataDisk.Path, FreeBytes: o.DataDisk.FreeBytes, TotalBytes: o.DataDisk.Total}
	}
	if o.CPUTempC != nil {
		t := float32(*o.CPUTempC)
		out.CpuTempC = &t
	}
	out.Problems24h.Errors, out.Problems24h.Warnings = int(o.Errors24h), int(o.Warnings24h)
	out.Users.Total, out.Users.Pending = int(o.Users.Total), int(o.Users.Pending)
	out.Users.Admins, out.Users.ActiveSessions = int(o.Users.Admins), int(o.Users.ActiveSessions)
	return AdminOverview200JSONResponse(out), nil
}

// AdminListLogs implements StrictServerInterface.
func (s *Server) AdminListLogs(ctx context.Context, req AdminListLogsRequestObject) (AdminListLogsResponseObject, error) {
	p := req.Params
	f := admin.LogFilter{
		Query: deref(p.Q), RequestID: deref(p.RequestId), Since: p.Since,
		BeforeID: p.BeforeId, AfterID: p.AfterId, Limit: derefInt(p.Limit),
	}
	if p.MinLevel != nil {
		f.MinLevel = string(*p.MinLevel)
	}
	rows, err := s.admin.ListLogs(ctx, f)
	if err != nil {
		return nil, err
	}
	out := AdminListLogs200JSONResponse{Entries: make([]LogEntry, len(rows))}
	for i, r := range rows {
		e := LogEntry{
			Id: r.ID, Time: r.Time, Level: LogLevel(admin.LevelName(r.Level)), Msg: r.Msg,
			Attrs: jsonObject(r.Attrs), RequestId: r.RequestID, UserId: r.UserID,
		}
		out.Entries[i] = e
	}
	return out, nil
}

// AdminListAccess implements StrictServerInterface.
func (s *Server) AdminListAccess(ctx context.Context, req AdminListAccessRequestObject) (AdminListAccessResponseObject, error) {
	p := req.Params
	rows, err := s.admin.ListAccess(ctx, admin.AccessFilter{
		MinStatus: p.MinStatus, UserID: p.UserId, Path: deref(p.Path), BeforeID: p.BeforeId, Limit: derefInt(p.Limit),
	})
	if err != nil {
		return nil, err
	}
	out := AdminListAccess200JSONResponse{Entries: make([]AccessEntry, len(rows))}
	for i, r := range rows {
		out.Entries[i] = AccessEntry{
			Id: r.ID, Time: r.Time, RequestId: r.RequestID, UserId: r.UserID, Method: r.Method, Route: r.Route,
			Path: r.Path, Status: int(r.Status), DurationMs: int(r.DurationMs), Ip: admin.IP(r.Ip), UserAgent: r.UserAgent,
		}
	}
	return out, nil
}

// AdminListAudit implements StrictServerInterface.
func (s *Server) AdminListAudit(ctx context.Context, req AdminListAuditRequestObject) (AdminListAuditResponseObject, error) {
	p := req.Params
	rows, err := s.admin.ListAudit(ctx, admin.AuditFilter{
		Action: deref(p.Action), ActorID: p.ActorId, BeforeID: p.BeforeId, Limit: derefInt(p.Limit),
	})
	if err != nil {
		return nil, err
	}
	out := AdminListAudit200JSONResponse{Entries: make([]AuditEntry, len(rows))}
	for i, r := range rows {
		out.Entries[i] = toAuditEntry(r)
	}
	return out, nil
}

func toAuditEntry(r dbq.ListAuditEventsRow) AuditEntry {
	return AuditEntry{
		Id: r.ID, Time: r.Time, ActorId: r.ActorID, ActorName: r.ActorName, Action: r.Action,
		TargetType: r.TargetType, TargetId: r.TargetID, Before: rawJSON(r.Before), After: rawJSON(r.After),
		RequestId: r.RequestID, Ip: admin.IP(r.Ip),
	}
}

// AdminListJobs implements StrictServerInterface.
func (s *Server) AdminListJobs(ctx context.Context, req AdminListJobsRequestObject) (AdminListJobsResponseObject, error) {
	f := admin.JobFilter{Kind: deref(req.Params.Kind), Limit: derefInt(req.Params.Limit)}
	if req.Params.State != nil {
		f.State = string(*req.Params.State)
	}
	rows, err := s.admin.ListJobs(ctx, f)
	if err != nil {
		return nil, err
	}
	out := AdminListJobs200JSONResponse{Jobs: make([]Job, len(rows))}
	for i, r := range rows {
		out.Jobs[i] = toJob(r)
	}
	return out, nil
}

// AdminRetryJob implements StrictServerInterface.
func (s *Server) AdminRetryJob(ctx context.Context, req AdminRetryJobRequestObject) (AdminRetryJobResponseObject, error) {
	row, err := s.admin.RetryJob(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return AdminRetryJob200JSONResponse(toJob(row)), nil
}

// AdminCancelJob implements StrictServerInterface.
func (s *Server) AdminCancelJob(ctx context.Context, req AdminCancelJobRequestObject) (AdminCancelJobResponseObject, error) {
	row, err := s.admin.CancelJob(ctx, req.Id)
	if err != nil {
		return nil, err
	}
	return AdminCancelJob200JSONResponse(toJob(row)), nil
}

func toJob(r *rivertype.JobRow) Job {
	j := Job{
		Id: r.ID, Kind: r.Kind, Queue: r.Queue, State: JobState(r.State), Attempt: r.Attempt,
		MaxAttempts: r.MaxAttempts, CreatedAt: r.CreatedAt, ScheduledAt: r.ScheduledAt,
		AttemptedAt: r.AttemptedAt, FinalizedAt: r.FinalizedAt, Args: jsonObject(r.EncodedArgs),
	}
	if n := len(r.Errors); n > 0 {
		msg := r.Errors[n-1].Error
		j.LastError = &msg
	}
	return j
}

// AdminListSettings implements StrictServerInterface.
func (s *Server) AdminListSettings(ctx context.Context, _ AdminListSettingsRequestObject) (AdminListSettingsResponseObject, error) {
	views, err := s.admin.ListSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := AdminListSettings200JSONResponse{Settings: make([]Setting, len(views))}
	for i, v := range views {
		out.Settings[i] = toSetting(v)
	}
	return out, nil
}

// AdminSetSetting implements StrictServerInterface.
func (s *Server) AdminSetSetting(ctx context.Context, req AdminSetSettingRequestObject) (AdminSetSettingResponseObject, error) {
	raw, err := json.Marshal(req.Body.Value)
	if err != nil {
		return nil, err
	}
	v, err := s.admin.SetSetting(ctx, req.Key, raw)
	if err != nil {
		return nil, err
	}
	return AdminSetSetting200JSONResponse(toSetting(v)), nil
}

// AdminResetSetting implements StrictServerInterface.
func (s *Server) AdminResetSetting(ctx context.Context, req AdminResetSettingRequestObject) (AdminResetSettingResponseObject, error) {
	v, err := s.admin.ResetSetting(ctx, req.Key)
	if err != nil {
		return nil, err
	}
	return AdminResetSetting200JSONResponse(toSetting(v)), nil
}

func toSetting(v settings.View) Setting {
	out := Setting{
		Key: v.Key, Kind: SettingKind(v.Kind), Description: v.Description, Secret: v.Secret,
		Default: v.Default, Value: v.Value, IsSet: v.IsSet, UpdatedBy: v.UpdatedBy,
	}
	if v.Secret {
		out.Default = nil // a secret's default is a placeholder, not for display
	}
	if len(v.Options) > 0 {
		opts := v.Options
		out.Options = &opts
	}
	if v.IsSet {
		t := v.UpdatedAt
		out.UpdatedAt = &t
	}
	return out
}

// AdminRevokeSessions implements StrictServerInterface.
func (s *Server) AdminRevokeSessions(ctx context.Context, req AdminRevokeSessionsRequestObject) (AdminRevokeSessionsResponseObject, error) {
	if err := s.identity.AdminRevokeSessions(ctx, req.Id); err != nil {
		return nil, err
	}
	return AdminRevokeSessions204Response{}, nil
}

// jsonObject decodes stored JSON into an object; anything else is empty.
func jsonObject(b []byte) map[string]any {
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	return m
}

// rawJSON passes stored JSON through to the response untouched.
func rawJSON(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return json.RawMessage(b)
}

func derefInt(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
