package httpapi

// Handlers for the persons area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// ListPersons is not implemented yet.
func (s *Server) ListPersons(_ context.Context, _ ListPersonsRequestObject) (ListPersonsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// CreatePerson is not implemented yet.
func (s *Server) CreatePerson(_ context.Context, _ CreatePersonRequestObject) (CreatePersonResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// UpdatePerson is not implemented yet.
func (s *Server) UpdatePerson(_ context.Context, _ UpdatePersonRequestObject) (UpdatePersonResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
