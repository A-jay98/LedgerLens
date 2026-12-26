package httpapi

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func accountOut(a ledger.Account) Account {
	out := Account{
		Id: a.ID, Name: a.Name, Institution: a.Institution, Kind: AccountKind(a.Kind), Last4: a.Last4,
		Archived: a.Archived, DefaultShared: a.DefaultShared, CycleDay: a.CycleDay, BalanceCents: a.BalanceCents,
		Holders: make([]AccountHolder, len(a.Holders)),
	}
	if a.CSV != nil {
		p := CsvProfile(*a.CSV)
		out.CsvProfile = &p
	}
	if a.BalanceOn != nil {
		d := openapi_types.Date{Time: *a.BalanceOn}
		out.BalanceOn = &d
	}
	for i, h := range a.Holders {
		out.Holders[i] = AccountHolder{PersonId: h.PersonID, Role: HolderRole(h.Role)}
		if h.CardLast4 != "" {
			c := h.CardLast4
			out.Holders[i].CardLast4 = &c
		}
		if h.StatementName != "" {
			n := h.StatementName
			out.Holders[i].StatementName = &n
		}
	}
	return out
}

func accountIn(w AccountWrite) ledger.AccountInput {
	in := ledger.AccountInput{
		Name: w.Name, Institution: deref(w.Institution), Kind: string(w.Kind), Last4: deref(w.Last4), CycleDay: w.CycleDay,
		DefaultShared: w.DefaultShared != nil && *w.DefaultShared,
		Holders:       make([]ledger.Holder, len(w.Holders)),
	}
	if w.CsvProfile != nil {
		p := ledger.CSVProfile(*w.CsvProfile)
		in.CSV = &p
	}
	for i, h := range w.Holders {
		in.Holders[i] = ledger.Holder{PersonID: h.PersonId, Role: string(h.Role), CardLast4: deref(h.CardLast4), StatementName: deref(h.StatementName)}
	}
	return in
}

// ListAccounts lists the household's accounts.
func (s *Server) ListAccounts(ctx context.Context, _ ListAccountsRequestObject) (ListAccountsResponseObject, error) {
	as, err := s.ledger.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Account, len(as))
	for i, a := range as {
		out[i] = accountOut(a)
	}
	return ListAccounts200JSONResponse{Accounts: out}, nil
}

// CreateAccount adds an account.
func (s *Server) CreateAccount(ctx context.Context, r CreateAccountRequestObject) (CreateAccountResponseObject, error) {
	a, err := s.ledger.CreateAccount(ctx, accountIn(*r.Body))
	if err != nil {
		return nil, err
	}
	return CreateAccount201JSONResponse(accountOut(a)), nil
}

// UpdateAccount replaces an account's details.
func (s *Server) UpdateAccount(ctx context.Context, r UpdateAccountRequestObject) (UpdateAccountResponseObject, error) {
	a, err := s.ledger.UpdateAccount(ctx, r.Id, accountIn(*r.Body))
	if err != nil {
		return nil, err
	}
	return UpdateAccount200JSONResponse(accountOut(a)), nil
}

// ArchiveAccount archives an account.
func (s *Server) ArchiveAccount(ctx context.Context, r ArchiveAccountRequestObject) (ArchiveAccountResponseObject, error) {
	if err := s.ledger.ArchiveAccount(ctx, r.Id); err != nil {
		return nil, err
	}
	return ArchiveAccount204Response{}, nil
}
