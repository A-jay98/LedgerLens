package orders

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// How far after the order (or its shipment) a charge may come: card
// processors charge at dispatch, which is rarely more than a week on.
const maxChargeDelayDays = 10

// ChargeInfo is a card charge as the matcher sees it.
type ChargeInfo struct {
	ID     uuid.UUID
	Day    time.Time
	Amount int64  // household sign: money out is negative
	Shop   string // merchant key, lower case, no spaces
}

// ShipmentInfo is one shipment of an order.
type ShipmentInfo struct {
	Key       string
	ShippedOn *time.Time
	Total     int64
}

// OrderInfo is an order as the matcher sees it.
type OrderInfo struct {
	ID        uuid.UUID
	Shop      string
	OrderedOn time.Time
	Total     int64
	Refund    bool // money back: it explains a credit
	Shipments []ShipmentInfo
}

// Existing is a match already stored.
type Existing struct {
	Txn, Order uuid.UUID
	Shipment   string
	Status     string
}

// Pair is a proposal: a charge and the order (or one of its shipments) that may explain it.
type Pair struct {
	Txn, Order uuid.UUID
	Shipment   string
}

type pairKey struct {
	txn, order uuid.UUID
	shipment   string
}

func days(from, to time.Time) int {
	return int(to.Sub(from).Hours() / 24)
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func inWindow(charge time.Time, ref time.Time) bool {
	d := days(ref, charge)
	return d >= 0 && d <= maxChargeDelayDays
}

// Suggest proposes the orders that may explain each charge: the amount equals
// the order's total or one shipment's total, and the charge comes 0 to 10
// days after the order or that shipment. Several orders may qualify; all are
// proposed. A pair already stored, rejected ones included, is not proposed
// again; an order part already confirmed to a charge is not offered to another.
func Suggest(charges []ChargeInfo, orders []OrderInfo, existing []Existing) []Pair {
	known := make(map[pairKey]bool, len(existing))
	confirmedTxn := map[uuid.UUID]bool{}
	type taken struct {
		whole  bool
		shipms map[string]bool
	}
	used := map[uuid.UUID]*taken{}
	for _, e := range existing {
		known[pairKey{e.Txn, e.Order, e.Shipment}] = true
		if e.Status != StatusConfirmed {
			continue
		}
		confirmedTxn[e.Txn] = true
		t := used[e.Order]
		if t == nil {
			t = &taken{shipms: map[string]bool{}}
			used[e.Order] = t
		}
		if e.Shipment == "" {
			t.whole = true
		} else {
			t.shipms[e.Shipment] = true
		}
	}
	free := func(order uuid.UUID, shipment string) bool {
		t := used[order]
		if t == nil {
			return true
		}
		if t.whole {
			return false
		}
		if shipment == "" {
			return len(t.shipms) == 0
		}
		return !t.shipms[shipment]
	}

	var out []Pair
	for _, c := range charges {
		if c.Amount == 0 || confirmedTxn[c.ID] {
			continue
		}
		for _, o := range orders {
			if o.Refund != (c.Amount > 0) || o.Shop == "" || !strings.Contains(c.Shop, o.Shop) {
				continue
			}
			add := func(shipment string) {
				k := pairKey{c.ID, o.ID, shipment}
				if known[k] || !free(o.ID, shipment) {
					return
				}
				out = append(out, Pair{Txn: c.ID, Order: o.ID, Shipment: shipment})
			}
			if o.Total == abs(c.Amount) && inWindow(c.Day, o.OrderedOn) {
				add("")
			}
			// One shipment of several is charged on its own.
			if len(o.Shipments) > 1 {
				for _, s := range o.Shipments {
					if s.ShippedOn != nil && s.Total == abs(c.Amount) && inWindow(c.Day, *s.ShippedOn) {
						add(s.Key)
					}
				}
			}
		}
	}
	return out
}
