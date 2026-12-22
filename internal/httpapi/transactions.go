package httpapi

// Handlers for the transactions area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// AcceptSuggestions is not implemented yet.
func (s *Server) AcceptSuggestions(_ context.Context, _ AcceptSuggestionsRequestObject) (AcceptSuggestionsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ListTransactions is not implemented yet.
func (s *Server) ListTransactions(_ context.Context, _ ListTransactionsRequestObject) (ListTransactionsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ExportTransactions is not implemented yet.
func (s *Server) ExportTransactions(_ context.Context, _ ExportTransactionsRequestObject) (ExportTransactionsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// GetTransaction is not implemented yet.
func (s *Server) GetTransaction(_ context.Context, _ GetTransactionRequestObject) (GetTransactionResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// UpdateTransaction is not implemented yet.
func (s *Server) UpdateTransaction(_ context.Context, _ UpdateTransactionRequestObject) (UpdateTransactionResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// SplitTransaction is not implemented yet.
func (s *Server) SplitTransaction(_ context.Context, _ SplitTransactionRequestObject) (SplitTransactionResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
