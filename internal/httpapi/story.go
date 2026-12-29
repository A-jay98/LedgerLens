package httpapi

// Handlers for the monthly story. The rules live in internal/insights.

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/insights"
)

// newLike allocates a zero value of the pointed-to (anonymous generated) type.
func newLike[T any](*T) *T { return new(T) }

func dareOut(d insights.Dare) Dare {
	return Dare{Kind: DareKind(d.Kind), TargetPct: d.TargetPct, TargetCents: d.TargetCents, CategoryId: d.CategoryID}
}

func personDareOut(d insights.PersonDare) PersonDare {
	return PersonDare{
		Kind: DareKind(d.Kind), TargetPct: d.TargetPct, TargetCents: d.TargetCents, CategoryId: d.CategoryID,
		PersonId: d.PersonID, Month: d.Month, Status: PersonDareStatus(d.Status), ActualPct: d.ActualPct, ActualCents: d.ActualCents,
	}
}

func storyPlayerOut(p insights.StoryPlayer) StoryPlayer {
	return StoryPlayer{PersonId: p.PersonID, DisplayName: p.DisplayName, Guessed: p.Guessed, Finished: p.Finished, GuessCents: p.GuessCents, OffCents: p.OffCents}
}

func storyOut(s insights.Story) Story {
	out := Story{
		Month: s.Month, Status: StoryStatus(s.Status), MissingAccountIds: s.MissingAccountIDs, InFocusPct: s.InFocusPct, Approximate: s.Approximate,
		Me: storyPlayerOut(s.Me), Others: make([]StoryPlayer, len(s.Others)), ActualCents: s.ActualCents, UsualCents: s.UsualCents,
		KeptCents: s.KeptCents, KeptPct: s.KeptPct, Verdict: StoryVerdict(s.Verdict), WinnerPersonId: s.WinnerPersonID,
		Offers: make([]Dare, len(s.Offers)), NewBadges: s.NewBadges,
	}
	for i, p := range s.Others {
		out.Others[i] = storyPlayerOut(p)
	}
	for i, d := range s.Offers {
		out.Offers[i] = dareOut(d)
	}
	if s.MyDare != nil {
		d := dareOut(*s.MyDare)
		out.MyDare = &d
	}
	if s.TopDrop != nil {
		out.TopDrop = newLike(out.TopDrop)
		out.TopDrop.CategoryId, out.TopDrop.Cents = s.TopDrop.CategoryID, s.TopDrop.Cents
	}
	return out
}

// GetStory tells a finished month back to the caller.
func (s *Server) GetStory(ctx context.Context, req GetStoryRequestObject) (GetStoryResponseObject, error) {
	st, err := s.insights.Story(ctx, req.Params.Month)
	if err != nil {
		return nil, err
	}
	return GetStory200JSONResponse(storyOut(st)), nil
}

// GuessStory records the caller's guess.
func (s *Server) GuessStory(ctx context.Context, req GuessStoryRequestObject) (GuessStoryResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.Invalid("request body required")
	}
	st, err := s.insights.GuessStory(ctx, req.Month, req.Body.GuessCents)
	if err != nil {
		return nil, err
	}
	return GuessStory200JSONResponse(storyOut(st)), nil
}

// FinishStory ends the caller's story.
func (s *Server) FinishStory(ctx context.Context, req FinishStoryRequestObject) (FinishStoryResponseObject, error) {
	if req.Body == nil {
		return nil, apperr.Invalid("request body required")
	}
	var dare *string
	if req.Body.Dare != nil {
		d := string(*req.Body.Dare)
		dare = &d
	}
	st, err := s.insights.FinishStory(ctx, req.Month, dare)
	if err != nil {
		return nil, err
	}
	return FinishStory200JSONResponse(storyOut(st)), nil
}
