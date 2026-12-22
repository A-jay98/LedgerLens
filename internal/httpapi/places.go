package httpapi

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func placeOut(p ledger.Place) Place {
	out := Place{
		Id: p.ID, Name: p.Name, Named: p.Named, Sample: p.Sample, TxnCount: p.TxnCount,
		SpentCents: p.SpentCents, CategoryId: p.CategoryID, AliasCount: p.AliasCount,
	}
	if p.LastOn != nil {
		out.LastOn = &openapi_types.Date{Time: *p.LastOn}
	}
	return out
}

// ListPlaces lists merchants so unrecognised ones can be named.
func (s *Server) ListPlaces(ctx context.Context, r ListPlacesRequestObject) (ListPlacesResponseObject, error) {
	var filter, q string
	var limit int
	if r.Params.Filter != nil {
		filter = string(*r.Params.Filter)
	}
	if r.Params.Q != nil {
		q = *r.Params.Q
	}
	if r.Params.Limit != nil {
		limit = *r.Params.Limit
	}
	ps, err := s.ledger.ListPlaces(ctx, filter, q, limit)
	if err != nil {
		return nil, err
	}
	out := make([]Place, len(ps))
	for i, p := range ps {
		out[i] = placeOut(p)
	}
	return ListPlaces200JSONResponse{Places: out}, nil
}

// UpdatePlace names a merchant, merging it into one that already has the name.
func (s *Server) UpdatePlace(ctx context.Context, r UpdatePlaceRequestObject) (UpdatePlaceResponseObject, error) {
	p, err := s.ledger.NamePlace(ctx, r.Id, r.Body.Name, r.Body.CategoryId)
	if err != nil {
		return nil, err
	}
	return UpdatePlace200JSONResponse(placeOut(p)), nil
}
