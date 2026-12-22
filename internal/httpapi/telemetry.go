package httpapi

// Handlers for the telemetry area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// AdminTelemetry is not implemented yet.
func (s *Server) AdminTelemetry(_ context.Context, _ AdminTelemetryRequestObject) (AdminTelemetryResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
