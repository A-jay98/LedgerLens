package httpapi

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"
)

// AdminTelemetry maps the admin service's telemetry onto the API type.
func (s *Server) AdminTelemetry(ctx context.Context, req AdminTelemetryRequestObject) (AdminTelemetryResponseObject, error) {
	t, err := s.admin.Telemetry(ctx, derefInt(req.Params.Days))
	if err != nil {
		return nil, err
	}
	out := AdminTelemetry200JSONResponse{}
	out.Days = make([]struct {
		Day          openapi_types.Date `json:"day"`
		LlmCalls     int                `json:"llmCalls"`
		P50Ms        int                `json:"p50Ms"`
		P95Ms        int                `json:"p95Ms"`
		Requests     int                `json:"requests"`
		ServerErrors int                `json:"serverErrors"`
	}, len(t.Days))
	for i, d := range t.Days {
		out.Days[i].Day = openapi_types.Date{Time: d.Day}
		out.Days[i].LlmCalls, out.Days[i].P50Ms, out.Days[i].P95Ms = d.LLMCalls, d.P50Ms, d.P95Ms
		out.Days[i].Requests, out.Days[i].ServerErrors = d.Requests, d.ServerErrors
	}
	out.Parsers = make([]struct {
		Committed int    `json:"committed"`
		Failed    int    `json:"failed"`
		Held      int    `json:"held"`
		Imports   int    `json:"imports"`
		Ocr       int    `json:"ocr"`
		ParserId  string `json:"parserId"` //nolint:revive // matches the generated type
	}, len(t.Parsers))
	for i, p := range t.Parsers {
		id := p.ParserID
		if id == "" {
			id = "unknown"
		}
		out.Parsers[i].ParserId, out.Parsers[i].Imports, out.Parsers[i].Committed = id, p.Imports, p.Committed
		out.Parsers[i].Held, out.Parsers[i].Failed, out.Parsers[i].Ocr = p.Held, p.Failed, p.OCR
	}
	c := t.Coverage
	out.Coverage.Transactions, out.Coverage.ByRule, out.Coverage.ByStatement = c.Transactions, c.ByRule, c.ByStatement
	out.Coverage.ByLlm, out.Coverage.ByUser, out.Coverage.Uncategorised = c.ByLLM, c.ByUser, c.Uncategorised
	return out, nil
}
