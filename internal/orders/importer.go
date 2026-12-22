package orders

import (
	"io"
	"time"
)

// Importer reads one shop's order file. Adding a shop is adding an Importer.
type Importer interface {
	// ID names it in the API.
	ID() string
	// Parse reads the whole file. It refuses a file it does not recognise
	// with a *MissingColumnsError and never guesses at a column.
	Parse(r io.Reader) (Parsed, error)
}

// Parsed is what a file holds.
type Parsed struct {
	Orders []ParsedOrder
	// SkippedRows counts lines left out (cancelled, another currency, no
	// readable amount or date). Their content is never reported.
	SkippedRows int
}

// ParsedOrder is one order of a file.
type ParsedOrder struct {
	Source      string
	Merchant    string
	Ref         string
	OrderedOn   time.Time
	PaymentHint string
	Items       []ParsedItem
}

// ParsedItem is one line of an order.
type ParsedItem struct {
	Name       string
	Quantity   int
	TotalCents int64
	Shipment   string
	ShippedOn  *time.Time
}

// Total is what the items add up to.
func (o ParsedOrder) Total() int64 {
	var t int64
	for _, i := range o.Items {
		t += i.TotalCents
	}
	return t
}

// MissingColumnsError is a file whose layout the importer does not know.
type MissingColumnsError struct{ Missing []string }

func (e *MissingColumnsError) Error() string {
	s := "this file is missing the columns:"
	for i, m := range e.Missing {
		if i > 0 {
			s += ","
		}
		s += " " + m
	}
	return s
}
