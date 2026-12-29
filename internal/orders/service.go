// Package orders explains card charges with the online orders behind them.
// Orders come from a shop's export, an email read by Claude (through the MCP
// server) or the user's hand. A charge and an order that agree on amount and
// date are proposed as a match; nothing is split until the user confirms.
package orders

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/a-jay98/ledgerlens/internal/blob"
	"github.com/a-jay98/ledgerlens/internal/jobs"
	"github.com/a-jay98/ledgerlens/internal/receipt"
	"github.com/a-jay98/ledgerlens/internal/settings"
)

// Match sources and states, as stored.
const (
	StatusSuggested = "suggested"
	StatusConfirmed = "confirmed"
	StatusRejected  = "rejected"

	SourceAuto = "auto"
	SourceMCP  = "mcp"
	SourceUser = "user"

	OrderSourceAmazon = "amazon_export"
	OrderSourceEmail  = "email"
	OrderSourceManual = "manual"
	// OrderSourceReceipt is an accepted store receipt; see receipts.go.
	OrderSourceReceipt = "receipt"
)

// Config is what the service is built from.
type Config struct {
	Pool     *pgxpool.Pool
	Settings *settings.Store
	// Blobs keeps receipt files and Jobs reads them in the background.
	Blobs blob.Store
	Jobs  *jobs.Client
	// Reader reads receipts; receipt.Reader when nil.
	Reader ReceiptReader
	// Importers are the file formats that can be imported; AmazonExport when nil.
	Importers []Importer
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

// Service is the orders feature. Handlers in internal/httpapi only map types onto it.
type Service struct {
	pool      *pgxpool.Pool
	settings  *settings.Store
	blobs     blob.Store
	jobs      *jobs.Client
	reader    ReceiptReader
	importers map[string]Importer
	now       func() time.Time
}

// New returns the service.
func New(c Config) *Service {
	now := c.Now
	if now == nil {
		now = time.Now
	}
	imps := c.Importers
	if imps == nil {
		imps = []Importer{AmazonExport{}}
	}
	m := make(map[string]Importer, len(imps))
	for _, i := range imps {
		m[i.ID()] = i
	}
	reader := c.Reader
	if reader == nil {
		reader = &receipt.Reader{}
	}
	return &Service{pool: c.Pool, settings: c.Settings, blobs: c.Blobs, jobs: c.Jobs, reader: reader, importers: m, now: now}
}

// Order is an order with its items and the live matches that use it.
type Order struct {
	ID          uuid.UUID
	Source      string
	Merchant    string
	OrderRef    string
	OrderedOn   time.Time
	TotalCents  int64
	PaymentHint string
	Items       []Item
	Matches     []MatchRef
}

// Item is one line of an order. TotalCents is quantity x price, tax included.
type Item struct {
	ID         uuid.UUID
	Position   int
	Name       string
	Quantity   int
	TotalCents int64
	Shipment   string
	ShippedOn  *time.Time
	CategoryID *uuid.UUID
}

// MatchRef is a live match seen from its order.
type MatchRef struct {
	ID       uuid.UUID
	TxnID    uuid.UUID
	Shipment string
	Status   string
}

// Match is a live match seen from its charge, with the order it names.
type Match struct {
	ID       uuid.UUID
	OrderID  uuid.UUID
	Shipment string
	Source   string
	Status   string
	// ScopeCents is what the matched part of the order adds up to: the order's
	// total, or one shipment's.
	ScopeCents int64
	Order      Order
}

// Charge is a card charge with the orders proposed or confirmed for it.
type Charge struct {
	TxnID   uuid.UUID
	Matches []Match
}
