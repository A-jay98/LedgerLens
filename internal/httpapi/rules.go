package httpapi

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

func ruleOut(r ledger.StoredRule) Rule {
	out := Rule{
		Id: r.ID, Source: RuleSource(r.Source), Hits: r.Hits, CreatedAt: r.CreatedAt,
		MatchType: RuleMatch(r.MatchType), Pattern: r.Pattern, AccountId: r.AccountID,
		MinAbsCents: r.MinAbsCents, MaxAbsCents: r.MaxAbsCents, CategoryId: r.SetCategory, PersonId: r.SetPerson, Shared: r.SetShared,
	}
	if r.Direction != "" {
		d := Direction(r.Direction)
		out.Direction = &d
	}
	if r.SetKind != "" {
		k := TxnKind(r.SetKind)
		out.Kind = &k
	}
	return out
}

func ruleIn(w RuleWrite) ledger.RuleInput {
	in := ledger.RuleInput{
		MatchType: string(w.MatchType), Pattern: w.Pattern, AccountID: w.AccountId,
		MinAbsCents: w.MinAbsCents, MaxAbsCents: w.MaxAbsCents, Category: w.CategoryId, Person: w.PersonId, Shared: w.Shared != nil && *w.Shared,
		ApplyToPast: w.ApplyToPast == nil || *w.ApplyToPast, // the contract's default is true
	}
	if w.Direction != nil {
		in.Direction = string(*w.Direction)
	}
	if w.Kind != nil {
		in.Kind = string(*w.Kind)
	}
	return in
}

// ListRules lists rules in the order they run.
func (s *Server) ListRules(ctx context.Context, _ ListRulesRequestObject) (ListRulesResponseObject, error) {
	rs, err := s.ledger.ListRules(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Rule, len(rs))
	for i, r := range rs {
		out[i] = ruleOut(r)
	}
	return ListRules200JSONResponse{Rules: out}, nil
}

// CreateRule adds a rule.
func (s *Server) CreateRule(ctx context.Context, r CreateRuleRequestObject) (CreateRuleResponseObject, error) {
	rule, err := s.ledger.CreateRule(ctx, ruleIn(*r.Body))
	if err != nil {
		return nil, err
	}
	return CreateRule201JSONResponse(ruleOut(rule)), nil
}

// UpdateRule replaces a rule; it becomes a user rule.
func (s *Server) UpdateRule(ctx context.Context, r UpdateRuleRequestObject) (UpdateRuleResponseObject, error) {
	rule, err := s.ledger.UpdateRule(ctx, r.Id, ruleIn(*r.Body))
	if err != nil {
		return nil, err
	}
	return UpdateRule200JSONResponse(ruleOut(rule)), nil
}

// DeleteRule removes a rule.
func (s *Server) DeleteRule(ctx context.Context, r DeleteRuleRequestObject) (DeleteRuleResponseObject, error) {
	if err := s.ledger.DeleteRule(ctx, r.Id); err != nil {
		return nil, err
	}
	return DeleteRule204Response{}, nil
}

// PreviewRule counts and samples the transactions a rule would match.
func (s *Server) PreviewRule(ctx context.Context, r PreviewRuleRequestObject) (PreviewRuleResponseObject, error) {
	p, err := s.ledger.PreviewRule(ctx, ruleIn(*r.Body))
	if err != nil {
		return nil, err
	}
	out := PreviewRule200JSONResponse{Matches: p.Matches, Sample: make([]Txn, len(p.Sample))}
	for i, t := range p.Sample {
		out.Sample[i] = previewTxn(t)
	}
	return out, nil
}

// previewTxn maps a sampled transaction. Splits and links stay empty here:
// the transactions area (T08, T18) owns them, and a preview only needs to
// show what the rule would touch.
func previewTxn(t ledger.RuleSample) Txn {
	out := Txn{
		Id: t.ID, AccountId: t.AccountID, ImportId: &t.ImportID, PostedOn: openapi_types.Date{Time: t.PostedOn},
		AmountCents: t.AmountCents, Description: t.Description, MerchantId: t.MerchantID, Merchant: t.Merchant,
		Kind: TxnKind(t.Kind), CategoryId: t.CategoryID, PersonId: t.PersonID, Shared: t.Shared, Note: t.Note,
		Splits: []Split{}, Links: []TxnLink{},
	}
	if t.TxnOn != nil {
		out.TxnOn = &openapi_types.Date{Time: *t.TxnOn}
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
	return out
}
