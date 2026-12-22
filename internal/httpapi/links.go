package httpapi

// Handlers for the links area. The logic lives in internal/links.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// CreateLink links two transactions by hand and answers with the refund (or receiving) side.
func (s *Server) CreateLink(ctx context.Context, r CreateLinkRequestObject) (CreateLinkResponseObject, error) {
	if r.Body == nil {
		return nil, apperr.Invalid("a body is required")
	}
	if _, err := s.links.Create(ctx, string(r.Body.Kind), r.Body.FromId, r.Body.ToId); err != nil {
		return nil, err
	}
	t, err := s.ledger.GetTxn(ctx, r.Body.FromId)
	if err != nil {
		return nil, err
	}
	return CreateLink201JSONResponse(txnOut(t)), nil
}

// DecideLink confirms or rejects a link.
func (s *Server) DecideLink(ctx context.Context, r DecideLinkRequestObject) (DecideLinkResponseObject, error) {
	if r.Body == nil {
		return nil, apperr.Invalid("a body is required")
	}
	if err := s.links.Decide(ctx, r.Id, string(r.Body.Status)); err != nil {
		return nil, err
	}
	return DecideLink204Response{}, nil
}
