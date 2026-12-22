package httpapi

// Handlers for the recurring area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// UpdateRecurring is not implemented yet.
func (s *Server) UpdateRecurring(_ context.Context, _ UpdateRecurringRequestObject) (UpdateRecurringResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
