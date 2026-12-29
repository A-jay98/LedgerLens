package httpapi

// Handlers for the transactions area. The logic lives in internal/ledger;
// these only map types.

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/apperr"
	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func dateOut(t time.Time) openapi_types.Date { return openapi_types.Date{Time: t} }

func txnOut(t ledger.Txn) Txn {
	out := Txn{
		Id: t.ID, AccountId: t.AccountID, PostedOn: dateOut(t.PostedOn), AmountCents: t.AmountCents,
		Description: t.Description, MerchantId: t.MerchantID, Merchant: t.Merchant, Kind: TxnKind(t.Kind),
		CategoryId: t.CategoryID, PersonId: t.PersonID, Shared: t.Shared, PersonShareCents: t.PersonShare, Note: t.Note,
		SuggestedCategoryId: t.SuggestedCategoryID, SuggestedConfidence: t.SuggestedConfidence,
		Splits: make([]Split, len(t.Splits)), Links: make([]TxnLink, len(t.Links)),
	}
	if t.ImportID != uuid.Nil {
		id := t.ImportID
		out.ImportId = &id
	}
	if t.TxnOn != nil {
		d := dateOut(*t.TxnOn)
		out.TxnOn = &d
	}
	if t.CategorySource != "" {
		c := CategorySource(t.CategorySource)
		out.CategorySource = &c
	}
	if t.PersonSource != "" {
		p := PersonSource(t.PersonSource)
		out.PersonSource = &p
	}
	if t.Review != "" {
		r := ReviewReason(t.Review)
		out.Review = &r
	}
	for i, p := range t.Splits {
		out.Splits[i] = Split{
			Id: p.ID, AmountCents: p.AmountCents, CategoryId: p.CategoryID, PersonId: p.PersonID, Shared: p.Shared,
			Label: p.Label, Source: SplitSource(p.Source),
		}
	}
	for i, l := range t.Links {
		out.Links[i] = TxnLink{
			Id: l.ID, Kind: LinkKind(l.Kind), Status: LinkStatus(l.Status), TxnId: l.TxnID, AmountCents: l.AmountCents,
			PostedOn: dateOut(l.PostedOn), AccountId: l.AccountID, Description: l.Description,
		}
	}
	return out
}

func txnFilter(month *string, from, to *openapi_types.Date, q *string, account, category, person, merchant *openapi_types.UUID,
	kind *TxnKind, review, auto, uncategorised *bool,
) ledger.TxnFilter {
	f := ledger.TxnFilter{
		AccountID: account, CategoryID: category, PersonID: person, MerchantID: merchant,
		Review: review, Auto: auto, Uncategorised: uncategorised,
	}
	if month != nil {
		f.Month = *month
	}
	if from != nil {
		f.From = &from.Time
	}
	if to != nil {
		f.To = &to.Time
	}
	if q != nil {
		f.Q = *q
	}
	if kind != nil {
		f.Kind = string(*kind)
	}
	return f
}

// ListTransactions lists transactions, newest first.
func (s *Server) ListTransactions(ctx context.Context, r ListTransactionsRequestObject) (ListTransactionsResponseObject, error) {
	p := r.Params
	f := txnFilter(p.Month, p.From, p.To, p.Q, p.AccountId, p.CategoryId, p.PersonId, p.MerchantId, p.Kind, p.Review, p.Auto, p.Uncategorised)
	var cursor string
	if p.Cursor != nil {
		cursor = *p.Cursor
	}
	var limit int
	if p.Limit != nil {
		limit = *p.Limit
	}
	page, err := s.ledger.ListTxns(ctx, f, cursor, limit)
	if err != nil {
		return nil, err
	}
	out := ListTransactions200JSONResponse{Transactions: make([]Txn, len(page.Txns)), Count: page.Count, SumCents: page.SumCents}
	for i, t := range page.Txns {
		out.Transactions[i] = txnOut(t)
	}
	if page.NextCursor != "" {
		out.NextCursor = &page.NextCursor
	}
	return out, nil
}

// ExportTransactions streams the same list as CSV.
func (s *Server) ExportTransactions(ctx context.Context, r ExportTransactionsRequestObject) (ExportTransactionsResponseObject, error) {
	p := r.Params
	f := txnFilter(p.Month, p.From, p.To, p.Q, p.AccountId, p.CategoryId, p.PersonId, p.MerchantId, p.Kind, p.Review, p.Auto, p.Uncategorised)
	write, err := s.ledger.ExportTxnsCSV(ctx, f)
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(write(pw)) }()
	return ExportTransactions200TextcsvResponse{Body: pr}, nil
}

// GetTransaction returns one transaction.
func (s *Server) GetTransaction(ctx context.Context, r GetTransactionRequestObject) (GetTransactionResponseObject, error) {
	t, err := s.ledger.GetTxn(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return GetTransaction200JSONResponse(txnOut(t)), nil
}

// UpdateTransaction records the user's correction.
func (s *Server) UpdateTransaction(ctx context.Context, r UpdateTransactionRequestObject) (UpdateTransactionResponseObject, error) {
	b := r.Body
	if b.Shared != nil && !*b.Shared {
		return nil, apperr.Invalid("shared can only be true; send personId to give it to one person")
	}
	patch := ledger.TxnPatch{CategoryID: b.CategoryId, PersonID: b.PersonId, Shared: b.Shared != nil && *b.Shared, Note: b.Note}
	if b.Kind != nil {
		k := string(*b.Kind)
		patch.Kind = &k
	}
	if b.Rule != nil {
		patch.RuleCategory = b.Rule.Category != nil && *b.Rule.Category
		patch.RulePerson = b.Rule.Person != nil && *b.Rule.Person
		patch.RuleKind = b.Rule.Kind != nil && *b.Rule.Kind
	}
	t, err := s.ledger.UpdateTxn(ctx, r.Id, patch)
	if err != nil {
		return nil, err
	}
	return UpdateTransaction200JSONResponse(txnOut(t)), nil
}

// SplitTransaction replaces the parts of a transaction.
func (s *Server) SplitTransaction(ctx context.Context, r SplitTransactionRequestObject) (SplitTransactionResponseObject, error) {
	parts := make([]ledger.SplitInput, len(r.Body.Splits))
	for i, p := range r.Body.Splits {
		parts[i] = ledger.SplitInput{AmountCents: p.AmountCents, CategoryID: p.CategoryId, PersonID: p.PersonId, Shared: p.Shared != nil && *p.Shared}
		if p.Label != nil {
			parts[i].Label = *p.Label
		}
	}
	t, err := s.ledger.SetSplits(ctx, r.Id, parts)
	if err != nil {
		return nil, err
	}
	return SplitTransaction200JSONResponse(txnOut(t)), nil
}

// AcceptSuggestions takes the suggested category for each listed transaction.
func (s *Server) AcceptSuggestions(ctx context.Context, r AcceptSuggestionsRequestObject) (AcceptSuggestionsResponseObject, error) {
	n, err := s.ledger.AcceptSuggestions(ctx, r.Body.Ids)
	if err != nil {
		return nil, err
	}
	return AcceptSuggestions200JSONResponse{Accepted: n}, nil
}

// DeclineTxnEstimate takes the estimate off a charge for good.
func (s *Server) DeclineTxnEstimate(ctx context.Context, r DeclineTxnEstimateRequestObject) (DeclineTxnEstimateResponseObject, error) {
	if err := s.orders.DeclineEstimate(ctx, r.Id); err != nil {
		return nil, err
	}
	return DeclineTxnEstimate204Response{}, nil
}
