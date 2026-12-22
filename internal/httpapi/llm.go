package httpapi

// Handlers for the llm area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// AdminLlmStatus is not implemented yet.
func (s *Server) AdminLlmStatus(_ context.Context, _ AdminLlmStatusRequestObject) (AdminLlmStatusResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// AdminLlmRun is not implemented yet.
func (s *Server) AdminLlmRun(_ context.Context, _ AdminLlmRunRequestObject) (AdminLlmRunResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// AdminLlmTest is not implemented yet.
func (s *Server) AdminLlmTest(_ context.Context, _ AdminLlmTestRequestObject) (AdminLlmTestResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
