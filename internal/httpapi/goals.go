package httpapi

// Handlers for the goals area. Every operation answers 501 until its task
// replaces the stub; the logic belongs in the feature package.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
)

// GetGoals is not implemented yet.
func (s *Server) GetGoals(_ context.Context, _ GetGoalsRequestObject) (GetGoalsResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// SetGoal is not implemented yet.
func (s *Server) SetGoal(_ context.Context, _ SetGoalRequestObject) (SetGoalResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}

// DeleteGoal is not implemented yet.
func (s *Server) DeleteGoal(_ context.Context, _ DeleteGoalRequestObject) (DeleteGoalResponseObject, error) {
	return nil, apperr.ErrNotImplemented
}
