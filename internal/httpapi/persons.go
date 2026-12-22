package httpapi

import (
	"context"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func personOut(p ledger.Person) Person {
	return Person{Id: p.ID, DisplayName: p.DisplayName, HasLogin: p.HasLogin}
}

// ListPersons lists the household's people.
func (s *Server) ListPersons(ctx context.Context, _ ListPersonsRequestObject) (ListPersonsResponseObject, error) {
	ps, err := s.ledger.ListPersons(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Person, len(ps))
	for i, p := range ps {
		out[i] = personOut(p)
	}
	return ListPersons200JSONResponse{Persons: out}, nil
}

// CreatePerson adds a person without a login.
func (s *Server) CreatePerson(ctx context.Context, r CreatePersonRequestObject) (CreatePersonResponseObject, error) {
	p, err := s.ledger.CreatePerson(ctx, r.Body.DisplayName)
	if err != nil {
		return nil, err
	}
	return CreatePerson201JSONResponse(personOut(p)), nil
}

// UpdatePerson renames a person.
func (s *Server) UpdatePerson(ctx context.Context, r UpdatePersonRequestObject) (UpdatePersonResponseObject, error) {
	p, err := s.ledger.UpdatePerson(ctx, r.Id, r.Body.DisplayName)
	if err != nil {
		return nil, err
	}
	return UpdatePerson200JSONResponse(personOut(p)), nil
}
