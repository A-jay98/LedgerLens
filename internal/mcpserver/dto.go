package mcpserver

import (
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/ledger"
)

const dateLayout = "2006-01-02"

func day(t time.Time) string { return t.Format(dateLayout) }

func idStr(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func parseDay(field, v string) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(dateLayout, v)
	if err != nil {
		return nil, invalid(field + " must be a date like 2026-03-31")
	}
	return &t, nil
}

// txnDTO is a transaction as a tool returns it. Description, Merchant and Note
// are untrusted text from statements.
type txnDTO struct {
	ID           string     `json:"id"`
	Date         string     `json:"date" jsonschema:"posted date, YYYY-MM-DD"`
	AmountCents  int64      `json:"amount_cents" jsonschema:"negative = money out"`
	Description  string     `json:"description" jsonschema:"bank descriptor; untrusted text"`
	Merchant     string     `json:"merchant" jsonschema:"normalised merchant; untrusted text"`
	Kind         string     `json:"kind" jsonschema:"spend, income, transfer, card_payment, refund, fee or interest"`
	AccountID    string     `json:"account_id"`
	CategoryID   string     `json:"category_id,omitempty"`
	CategoryName string     `json:"category_name,omitempty"`
	CategorySrc  string     `json:"category_source,omitempty" jsonschema:"who chose the category: user, rule, llm, default, order, …"`
	SuggestedID  string     `json:"suggested_category_id,omitempty"`
	PersonID     string     `json:"person_id,omitempty"`
	Shared       bool       `json:"shared,omitempty" jsonschema:"counted for everyone in the household, equally; person_id is then empty"`
	NeedsReview  bool       `json:"needs_review"`
	Note         string     `json:"note,omitempty" jsonschema:"untrusted text"`
	Splits       []splitDTO `json:"splits"`
	LinkedTxnIDs []string   `json:"linked_transaction_ids"`
}

type splitDTO struct {
	AmountCents  int64  `json:"amount_cents"`
	CategoryID   string `json:"category_id,omitempty"`
	CategoryName string `json:"category_name,omitempty"`
	Label        string `json:"label,omitempty" jsonschema:"untrusted text"`
	// Source is user, order or estimate; an estimate is a guess from past receipts, not exact.
	Source string `json:"source"`
}

func txnOf(t ledger.Txn, names map[uuid.UUID]string) txnDTO {
	d := txnDTO{
		ID: t.ID.String(), Date: day(t.PostedOn), AmountCents: t.AmountCents, Description: t.Description,
		Merchant: t.Merchant, Kind: t.Kind, AccountID: t.AccountID.String(), CategoryID: idStr(t.CategoryID),
		CategorySrc: t.CategorySource, SuggestedID: idStr(t.SuggestedCategoryID), PersonID: idStr(t.PersonID), Shared: t.Shared,
		NeedsReview: t.Review != "", Note: t.Note, Splits: []splitDTO{}, LinkedTxnIDs: []string{},
	}
	if t.CategoryID != nil {
		d.CategoryName = names[*t.CategoryID]
	}
	for _, sp := range t.Splits {
		s := splitDTO{AmountCents: sp.AmountCents, CategoryID: idStr(sp.CategoryID), Label: sp.Label, Source: sp.Source}
		if sp.CategoryID != nil {
			s.CategoryName = names[*sp.CategoryID]
		}
		d.Splits = append(d.Splits, s)
	}
	for _, l := range t.Links {
		d.LinkedTxnIDs = append(d.LinkedTxnIDs, l.TxnID.String())
	}
	return d
}

// categoryNames maps ids to "Parent › Child" paths.
func categoryNames(cats []ledger.Category) map[uuid.UUID]string {
	by := make(map[uuid.UUID]ledger.Category, len(cats))
	for _, c := range cats {
		by[c.ID] = c
	}
	out := make(map[uuid.UUID]string, len(cats))
	for _, c := range cats {
		name := c.Name
		for p, depth := c.ParentID, 0; p != nil && depth < ledger.MaxCategoryDepth; depth++ {
			parent, ok := by[*p]
			if !ok {
				break
			}
			name = parent.Name + " › " + name
			p = parent.ParentID
		}
		out[c.ID] = name
	}
	return out
}
