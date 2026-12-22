package httpapi

// Handlers for the uploads area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// UploadStatement is not implemented yet.
func (s *Server) UploadStatement(_ context.Context, _ UploadStatementRequestObject) (UploadStatementResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
