package httpapi

// Handlers for the goals area. The rules live in internal/insights; this file
// only maps types.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/insights"
)

func goalOut(g insights.Goal) Goal {
	return Goal{
		Id: g.ID, Kind: GoalKind(g.Kind), CategoryId: g.CategoryID, TargetPct: g.TargetPct, TargetCents: g.TargetCents,
		ActualPct: g.ActualPct, ActualCents: g.ActualCents,
	}
}

// GetGoals returns goals, suggestions, streaks, badges and month-on-month changes.
func (s *Server) GetGoals(ctx context.Context, req GetGoalsRequestObject) (GetGoalsResponseObject, error) {
	g, err := s.insights.Goals(ctx, req.Params.Month)
	if err != nil {
		return nil, err
	}
	out := Goals{Month: g.Month, Goals: make([]Goal, len(g.Goals)), Suggestions: make([]GoalWrite, len(g.Suggestions))}
	for i, x := range g.Goals {
		out.Goals[i] = goalOut(x)
	}
	for i, x := range g.Suggestions {
		out.Suggestions[i] = GoalWrite{Kind: GoalKind(x.Kind), CategoryId: x.CategoryID, TargetPct: x.TargetPct, TargetCents: x.TargetCents}
	}
	out.KeptHistory = alloc(out.KeptHistory, len(g.KeptHistory))
	for i, k := range g.KeptHistory {
		out.KeptHistory[i].Month, out.KeptHistory[i].Pct, out.KeptHistory[i].Hit = k.Month, k.Pct, k.Hit
	}
	out.Streaks = alloc(out.Streaks, len(g.Streaks))
	for i, k := range g.Streaks {
		out.Streaks[i].Key, out.Streaks[i].Current, out.Streaks[i].Target = GoalsStreaksKey(k.Key), k.Current, k.Target
	}
	out.Badges = alloc(out.Badges, len(g.Badges))
	for i, b := range g.Badges {
		out.Badges[i].Key, out.Badges[i].Earned, out.Badges[i].IsNew, out.Badges[i].ProgressPct = GoalsBadgesKey(b.Key), b.Earned, b.IsNew, b.ProgressPct
	}
	out.Dares = make([]PersonDare, len(g.Dares))
	for i, d := range g.Dares {
		out.Dares[i] = personDareOut(d)
	}
	out.Changes = alloc(out.Changes, len(g.Changes))
	for i, c := range g.Changes {
		out.Changes[i].CategoryId, out.Changes[i].Cents = c.CategoryID, c.Cents
	}
	return GetGoals200JSONResponse(out), nil
}

// SetGoal sets a goal (one per kind and category).
func (s *Server) SetGoal(ctx context.Context, req SetGoalRequestObject) (SetGoalResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.Invalid("request body required")
	}
	b := req.Body
	g, err := s.insights.SetGoal(ctx, insights.GoalWrite{Kind: string(b.Kind), CategoryID: b.CategoryId, TargetPct: b.TargetPct, TargetCents: b.TargetCents})
	if err != nil {
		return nil, err
	}
	return SetGoal200JSONResponse(goalOut(g)), nil
}

// DeleteGoal removes a goal.
func (s *Server) DeleteGoal(ctx context.Context, req DeleteGoalRequestObject) (DeleteGoalResponseObject, error) {
	if err := s.insights.DeleteGoal(ctx, req.Id); err != nil {
		return nil, err
	}
	return DeleteGoal204Response{}, nil
}
