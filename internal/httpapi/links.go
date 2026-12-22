package httpapi

// Handlers for the links area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// CreateLink is not implemented yet.
func (s *Server) CreateLink(_ context.Context, _ CreateLinkRequestObject) (CreateLinkResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// DecideLink is not implemented yet.
func (s *Server) DecideLink(_ context.Context, _ DecideLinkRequestObject) (DecideLinkResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
