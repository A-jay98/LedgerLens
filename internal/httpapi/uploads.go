package httpapi

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/identity"
	"github.com/a-jay98/ledgerlens/internal/imports"
)

// UploadStatement stores the file and queues its import.
func (s *Server) UploadStatement(ctx context.Context, req UploadStatementRequestObject) (UploadStatementResponseObject, error) {
	hh, err := identity.HouseholdID(ctx)
	if err != nil {
		return nil, err
	}
	p := identity.PrincipalFrom(ctx)
	in := imports.UploadInput{Via: "web", UserID: p.UserID, AccountID: req.Params.AccountId, Body: req.Body}
	if p.IsDevice() {
		in.Via, in.TokenID = "shortcut", p.TokenID
	}
	if req.Params.Filename != nil {
		in.Filename = *req.Params.Filename
	}
	im, err := s.imports.Upload(ctx, hh, in)
	if err != nil {
		return nil, err
	}
	return UploadStatement202JSONResponse(importDTO(im)), nil
}
