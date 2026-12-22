package httpapi

// Handlers for the rules area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// ListRules is not implemented yet.
func (s *Server) ListRules(_ context.Context, _ ListRulesRequestObject) (ListRulesResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// CreateRule is not implemented yet.
func (s *Server) CreateRule(_ context.Context, _ CreateRuleRequestObject) (CreateRuleResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// PreviewRule is not implemented yet.
func (s *Server) PreviewRule(_ context.Context, _ PreviewRuleRequestObject) (PreviewRuleResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// DeleteRule is not implemented yet.
func (s *Server) DeleteRule(_ context.Context, _ DeleteRuleRequestObject) (DeleteRuleResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// UpdateRule is not implemented yet.
func (s *Server) UpdateRule(_ context.Context, _ UpdateRuleRequestObject) (UpdateRuleResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
