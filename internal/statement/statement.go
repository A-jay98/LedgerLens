// Package statement holds the types shared by everything that reads a bank or
// card statement: the extracted Document, the parsed Statement, and the Parser
// and Extractor interfaces. It has no database or HTTP knowledge.
//
// Conventions every parser follows:
//   - Dates are time.Time at UTC midnight (see Day); never shifted by a zone.
//   - Money is int64 cents in the household's sign: out and owed are negative,
//     for every account kind. Parsers convert from the card convention, so
//     opening + sum(lines) = closing holds without special cases downstream.
package statement

import (
	"context"
	"time"
)

// Document is an uploaded file after text extraction.
type Document struct {
	Name      string
	MediaType string
	Data      []byte
	// Pages is the text of each PDF page (pdftotext -layout), or of the OCR
	// pass when OCR is true. Empty for non-PDF files.
	Pages []string
	// OCR reports that Pages came from optical character recognition.
	OCR bool
}

// Day returns the calendar date y-m-d as UTC midnight.
func Day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// Line is one transaction as printed on a statement.
type Line struct {
	PostedOn, TxnOn time.Time // TxnOn is zero when the statement prints one date only
	AmountCents     int64     // household sign: out and owed are negative
	Description     string
	// Cardholder is the printed name when the statement groups lines by person.
	Cardholder string
	// CategoryHint and KindHint carry whatever the institution printed
	// (an OFX TRNTYPE, a CSV category column); never trusted blindly.
	CategoryHint, KindHint string
}

// Statement is the result of parsing one statement file.
type Statement struct {
	Institution string
	AccountKind string // credit, chequing or savings
	Last4       string
	Currency    string
	PeriodStart time.Time
	PeriodEnd   time.Time
	// Opening and Closing are nil when the format does not carry them; the
	// import then cannot pass the balance gate on its own.
	Opening, Closing *int64
	Lines            []Line
}

// Parser reads one statement layout.
type Parser interface {
	// ID is stable and stored with the import (e.g. "ofx", "amex_ca_pdf").
	ID() string
	// Version changes when the parser's output for the same input may change.
	Version() int
	// Detect returns 0..1 for how sure the parser is that d is its layout.
	Detect(d Document) float64
	// Parse reads d. It must not be called when Detect is below the threshold.
	Parse(d Document) (Statement, error)
}

// Extractor turns an uploaded file into a Document (text per page, OCR when
// there is no text layer).
type Extractor interface {
	Extract(ctx context.Context, name string, data []byte) (Document, error)
}

// MinConfidence is the Detect score below which a layout counts as unknown.
const MinConfidence = 0.5

// Registry picks the parser for a document.
type Registry struct{ parsers []Parser }

// NewRegistry returns a registry of ps, in priority order (ties go to the first).
func NewRegistry(ps ...Parser) *Registry { return &Registry{parsers: ps} }

// Parsers lists the registered parsers.
func (r *Registry) Parsers() []Parser { return append([]Parser(nil), r.parsers...) }

// ByID returns the parser with that id.
func (r *Registry) ByID(id string) (Parser, bool) {
	for _, p := range r.parsers {
		if p.ID() == id {
			return p, true
		}
	}
	return nil, false
}

// Best returns the most confident parser and its score. Below MinConfidence
// the layout is unknown: the returned parser is nil.
func (r *Registry) Best(d Document) (Parser, float64) {
	var best Parser
	var score float64
	for _, p := range r.parsers {
		if s := p.Detect(d); s > score {
			best, score = p, s
		}
	}
	if score < MinConfidence {
		return nil, score
	}
	return best, score
}
