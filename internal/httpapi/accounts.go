package httpapi

// Handlers for the accounts area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// ListAccounts is not implemented yet.
func (s *Server) ListAccounts(_ context.Context, _ ListAccountsRequestObject) (ListAccountsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// CreateAccount is not implemented yet.
func (s *Server) CreateAccount(_ context.Context, _ CreateAccountRequestObject) (CreateAccountResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ArchiveAccount is not implemented yet.
func (s *Server) ArchiveAccount(_ context.Context, _ ArchiveAccountRequestObject) (ArchiveAccountResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// UpdateAccount is not implemented yet.
func (s *Server) UpdateAccount(_ context.Context, _ UpdateAccountRequestObject) (UpdateAccountResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
