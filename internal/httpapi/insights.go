package httpapi

// Handlers for the insights area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// GetBills is not implemented yet.
func (s *Server) GetBills(_ context.Context, _ GetBillsRequestObject) (GetBillsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// GetFlow is not implemented yet.
func (s *Server) GetFlow(_ context.Context, _ GetFlowRequestObject) (GetFlowResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// GetHome is not implemented yet.
func (s *Server) GetHome(_ context.Context, _ GetHomeRequestObject) (GetHomeResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// GetTrends is not implemented yet.
func (s *Server) GetTrends(_ context.Context, _ GetTrendsRequestObject) (GetTrendsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// ListMonths is not implemented yet.
func (s *Server) ListMonths(_ context.Context, _ ListMonthsRequestObject) (ListMonthsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
