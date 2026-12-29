package httpapi

import (
	"context"
	"time"

	"github.com/a-jay98/ledgerlens/internal/llm"
)

func llmUsage(u llm.Usage) LlmUsage {
	return LlmUsage{Calls: u.Calls, Failed: u.Failed, Merchants: u.Merchants, InputTokens: u.InputTokens, OutputTokens: u.OutputTokens}
}

// AdminLlmStatus reports providers, use and recent failures.
func (s *Server) AdminLlmStatus(ctx context.Context, _ AdminLlmStatusRequestObject) (AdminLlmStatusResponseObject, error) {
	st, err := s.llm.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := AdminLlm{
		Enabled: st.Enabled, PendingMerchants: st.PendingMerchants,
		Today: llmUsage(st.Today), Month: llmUsage(st.Month),
	}
	for _, p := range st.Providers {
		out.Providers = append(out.Providers, struct {
			Configured bool   `json:"configured"`
			Id         string `json:"id"` //nolint:revive // matches the generated type
			Model      string `json:"model"`
		}{p.Configured, p.ID, p.Model})
	}
	for _, e := range st.RecentErrors {
		out.RecentErrors = append(out.RecentErrors, struct {
			Error    string    `json:"error"`
			Provider string    `json:"provider"`
			Time     time.Time `json:"time"`
		}{e.Error, e.Provider, e.Time})
	}
	out.LastOkAt, out.LastErrorAt = st.LastOKAt, st.LastErrorAt
	out.Providers, out.RecentErrors = nonNil(out.Providers), nonNil(out.RecentErrors)
	return AdminLlmStatus200JSONResponse(out), nil
}

// AdminLlmRun queues categorisation of merchants never asked about.
func (s *Server) AdminLlmRun(ctx context.Context, _ AdminLlmRunRequestObject) (AdminLlmRunResponseObject, error) {
	if err := s.llm.RunNow(ctx); err != nil {
		return nil, err
	}
	return AdminLlmRun202Response{}, nil
}

// AdminLlmTest sends one made-up merchant to each configured provider.
func (s *Server) AdminLlmTest(ctx context.Context, _ AdminLlmTestRequestObject) (AdminLlmTestResponseObject, error) {
	rs, err := s.llm.Test(ctx)
	if err != nil {
		return nil, err
	}
	out := AdminLlmTest200JSONResponse{}
	for _, r := range rs {
		ms := r.DurationMs
		item := struct {
			DurationMs *int    `json:"durationMs,omitempty"`
			Error      *string `json:"error,omitempty"`
			Ok         bool    `json:"ok"`
			Provider   string  `json:"provider"`
		}{DurationMs: &ms, Ok: r.OK, Provider: r.Provider}
		if r.Error != "" {
			e := r.Error
			item.Error = &e
		}
		out.Results = append(out.Results, item)
	}
	out.Results = nonNil(out.Results)
	return out, nil
}

// nonNil makes an empty list encode as [] rather than null: the web app reads
// these arrays without a guard, as the contract says they are always present.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func llmCall(c llm.CallRecord) LlmCall {
	out := LlmCall{
		Id: c.ID, Time: c.Time, Provider: c.Provider, Model: c.Model, Purpose: c.Purpose,
		Status: c.Status, DurationMs: c.DurationMs, InputTokens: c.InputTokens, OutputTokens: c.OutputTokens,
	}
	if c.Error != "" {
		e := c.Error
		out.Error = &e
	}
	return out
}

// AdminLlmCalls lists the recorded requests.
func (s *Server) AdminLlmCalls(ctx context.Context, _ AdminLlmCallsRequestObject) (AdminLlmCallsResponseObject, error) {
	cs, capturing, err := s.llm.RecentCalls(ctx)
	if err != nil {
		return nil, err
	}
	out := LlmCallList{Capturing: capturing, Calls: []LlmCall{}}
	for _, c := range cs {
		out.Calls = append(out.Calls, llmCall(c))
	}
	return AdminLlmCalls200JSONResponse(out), nil
}

// AdminLlmCall returns one recorded request with its text.
func (s *Server) AdminLlmCall(ctx context.Context, r AdminLlmCallRequestObject) (AdminLlmCallResponseObject, error) {
	c, err := s.llm.Call(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	d := LlmCallDetail{
		Id: c.ID, Time: c.Time, Provider: c.Provider, Model: c.Model, Purpose: c.Purpose,
		Status: c.Status, DurationMs: c.DurationMs, InputTokens: c.InputTokens, OutputTokens: c.OutputTokens,
		Url: c.URL, Request: c.Request, Response: c.Response, RequestCut: c.RequestCut, ResponseCut: c.ResponseCut,
	}
	if c.Error != "" {
		e := c.Error
		d.Error = &e
	}
	if c.Failure != "" {
		f := c.Failure
		d.Failure = &f
	}
	return AdminLlmCall200JSONResponse(d), nil
}
