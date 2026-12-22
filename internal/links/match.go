package links

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// Link kinds and statuses, as stored in txn_link.
const (
	KindRefund      = "refund"
	KindTransfer    = "transfer"
	KindCardPayment = "card_payment"

	StatusAuto      = "auto"
	StatusSuggested = "suggested"
	StatusConfirmed = "confirmed"
	StatusRejected  = "rejected"
)

const (
	// transferDays is how far apart the two halves of a transfer may post.
	transferDays = 5
	// refundDays is how long after a purchase a refund is still looked for.
	refundDays = 120
	// maxSuggestions bounds the proposals made for one transaction.
	maxSuggestions = 3
)

// Txn is a transaction as the matcher sees it. Amounts are in the household's
// sign: out is negative. Day is the posting date.
type Txn struct {
	ID          uuid.UUID
	Account     uuid.UUID
	AccountKind string
	Merchant    uuid.UUID
	Day         time.Time
	Amount      int64
	Kind        string
	KindSource  string
	Split       bool
}

// Existing is a stored link.
type Existing struct {
	ID       uuid.UUID
	From, To uuid.UUID
	Kind     string
	Status   string
}

// Pair is a link the matcher wants to exist. From is the refund, or the side
// that received the money.
type Pair struct {
	From, To uuid.UUID
	Kind     string
	Status   string // auto or suggested
}

func moves(kind string) bool { return kind == KindTransfer || kind == KindCardPayment }

func live(status string) bool { return status == StatusAuto || status == StatusConfirmed }

func days(from, to time.Time) int {
	return int(to.Sub(from).Hours() / 24)
}

type unordered struct{ a, b uuid.UUID }

func key(x, y uuid.UUID) unordered {
	if slices.Compare(x[:], y[:]) > 0 {
		x, y = y, x
	}
	return unordered{x, y}
}

// Match finds the links the transactions call for, apart from those that
// already exist as live or rejected. It is deterministic and works on the
// whole household at once, so running it again changes nothing.
//
// Transfers and card payments pair an outgoing and an incoming transaction of
// the same amount on two different accounts within five days. Only a pair in
// which each side has no other candidate is made automatically, and then only
// when it is hard to mistake: one side is already known to move money, or both
// are on a chequing or savings account. Everything else is suggested.
//
// A refund is a credit from the same merchant within 120 days after a purchase
// that is at least as large. It is automatic only when the refund is known to
// be a refund, the amounts are equal, and no other purchase or refund of that
// merchant could be its twin.
func Match(txns []Txn, existing []Existing) []Pair {
	byID := make(map[uuid.UUID]Txn, len(txns))
	for _, t := range txns {
		byID[t.ID] = t
	}
	rejected := map[unordered]bool{}
	taken := map[uuid.UUID]bool{}        // in a live link as the refund, or on either side of a move
	refundTarget := map[uuid.UUID]bool{} // purchases a live refund points at
	refunded := map[uuid.UUID]int64{}    // purchase -> credited so far
	for _, e := range existing {
		switch {
		case e.Status == StatusRejected:
			rejected[key(e.From, e.To)] = true
		case live(e.Status) && e.Kind == KindRefund:
			taken[e.From], refundTarget[e.To] = true, true
			if f, ok := byID[e.From]; ok {
				refunded[e.To] += f.Amount
			}
		case live(e.Status):
			taken[e.From], taken[e.To] = true, true
		}
	}
	sorted := slices.Clone(txns)
	slices.SortFunc(sorted, func(a, b Txn) int {
		if c := a.Day.Compare(b.Day); c != 0 {
			return c
		}
		return slices.Compare(a.ID[:], b.ID[:])
	})

	out := matchMoves(sorted, taken, refundTarget, rejected)
	// Money moving between own accounts takes precedence: a transaction in a
	// proposed transfer is not also offered as a refund.
	for _, p := range out {
		taken[p.From], taken[p.To] = true, true
	}
	return append(out, matchRefunds(sorted, taken, rejected, refunded)...)
}

func movable(t Txn) bool {
	switch {
	case t.Kind == "fee" || t.Kind == "interest":
		return false
	case moves(t.Kind):
		return true
	case t.Kind == "refund" && (t.KindSource == "statement" || t.AccountKind != "credit"):
		// A credit the statement calls a refund (or one off a card) is
		// looked for among purchases first, not among equal debits.
		return false
	}
	// What the user or a rule said it is wins over a coincidence of amounts.
	return t.KindSource != "user" && t.KindSource != "rule"
}

func matchMoves(txns []Txn, taken, refundTarget map[uuid.UUID]bool, rejected map[unordered]bool) []Pair {
	ins := map[int64][]Txn{}
	outs := map[int64][]Txn{}
	for _, t := range txns {
		if taken[t.ID] || refundTarget[t.ID] || t.Split || t.Amount == 0 || !movable(t) {
			continue
		}
		if t.Amount > 0 {
			ins[t.Amount] = append(ins[t.Amount], t)
		} else {
			outs[-t.Amount] = append(outs[-t.Amount], t)
		}
	}
	type cand struct{ in, out Txn }
	var cands []cand
	for amount, os := range outs {
		for _, o := range os {
			for _, i := range ins[amount] {
				if o.Account == i.Account || rejected[key(o.ID, i.ID)] || abs(days(o.Day, i.Day)) > transferDays {
					continue
				}
				if o.AccountKind == "credit" && i.AccountKind == "credit" {
					continue
				}
				cands = append(cands, cand{in: i, out: o})
			}
		}
	}
	inCount, outCount := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, c := range cands {
		inCount[c.in.ID]++
		outCount[c.out.ID]++
	}
	// Closest days first, then by id, so the proposals kept are the likeliest.
	slices.SortFunc(cands, func(a, b cand) int {
		if c := abs(days(a.out.Day, a.in.Day)) - abs(days(b.out.Day, b.in.Day)); c != 0 {
			return c
		}
		if c := a.in.Day.Compare(b.in.Day); c != 0 {
			return c
		}
		if c := slices.Compare(a.in.ID[:], b.in.ID[:]); c != 0 {
			return c
		}
		return slices.Compare(a.out.ID[:], b.out.ID[:])
	})
	var out []Pair
	perIn, perOut := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	for _, c := range cands {
		kind := KindTransfer
		if c.in.AccountKind == "credit" && c.out.AccountKind != "credit" {
			kind = KindCardPayment
		}
		unique := inCount[c.in.ID] == 1 && outCount[c.out.ID] == 1
		auto := unique && (moves(c.in.Kind) || moves(c.out.Kind) || (plain(c.in) && plain(c.out) && !statementSaid(c.in) && !statementSaid(c.out)))
		p := Pair{From: c.in.ID, To: c.out.ID, Kind: kind, Status: StatusSuggested}
		if auto {
			p.Status = StatusAuto
		} else if perIn[c.in.ID] >= maxSuggestions || perOut[c.out.ID] >= maxSuggestions {
			continue
		}
		perIn[c.in.ID]++
		perOut[c.out.ID]++
		out = append(out, p)
	}
	return out
}

// statementSaid: the statement itself labelled the line as something other
// than a move of money (a paycheque, a refund), so an equal amount elsewhere
// is more likely a coincidence than its other half.
func statementSaid(t Txn) bool { return t.KindSource == "statement" && !moves(t.Kind) }

// plain reports a chequing or savings account: where an equal and opposite
// pair is almost always the owner's own money.
func plain(t Txn) bool { return t.AccountKind == "chequing" || t.AccountKind == "savings" }

func matchRefunds(txns []Txn, taken map[uuid.UUID]bool, rejected map[unordered]bool, refunded map[uuid.UUID]int64) []Pair {
	purchases := map[uuid.UUID][]Txn{}
	var credits []Txn
	for _, t := range txns {
		switch {
		case t.Amount < 0 && !taken[t.ID] && (t.Kind == "spend" || t.Kind == "fee"):
			purchases[t.Merchant] = append(purchases[t.Merchant], t)
		case t.Amount > 0 && !taken[t.ID] && refundable(t):
			credits = append(credits, t)
		}
	}
	remaining := func(p Txn) int64 { return -p.Amount - refunded[p.ID] }

	type cand struct {
		r, p  Txn
		exact bool
	}
	var cands []cand
	for _, r := range credits {
		for _, p := range purchases[r.Merchant] {
			gap := days(p.Day, r.Day)
			if gap < 0 || gap > refundDays || rejected[key(r.ID, p.ID)] {
				continue
			}
			exact := r.Amount == -p.Amount && refunded[p.ID] == 0
			if r.Amount > remaining(p) || (r.Kind != "refund" && !exact) {
				continue // a credit that is not known to be a refund is only proposed when it matches exactly
			}
			cands = append(cands, cand{r: r, p: p, exact: exact})
		}
	}
	exactFor := map[uuid.UUID]int{} // exact candidates per refund and per purchase
	for _, c := range cands {
		if c.exact {
			exactFor[c.r.ID]++
			exactFor[c.p.ID]++
		}
	}
	// A purchase is also contested by any other credit that could be partly or
	// wholly its refund; an exact match is only automatic when it is alone.
	rivals := map[uuid.UUID]int{}
	for _, c := range cands {
		rivals[c.p.ID]++
	}
	slices.SortFunc(cands, func(a, b cand) int {
		if a.exact != b.exact {
			if a.exact {
				return -1
			}
			return 1
		}
		if c := days(a.p.Day, a.r.Day) - days(b.p.Day, b.r.Day); c != 0 {
			return c
		}
		if c := slices.Compare(a.r.ID[:], b.r.ID[:]); c != 0 {
			return c
		}
		return slices.Compare(a.p.ID[:], b.p.ID[:])
	})
	var out []Pair
	perRefund := map[uuid.UUID]int{}
	for _, c := range cands {
		auto := c.exact && c.r.Kind == "refund" && exactFor[c.r.ID] == 1 && exactFor[c.p.ID] == 1 && rivals[c.p.ID] == 1
		if !auto && perRefund[c.r.ID] >= maxSuggestions {
			continue
		}
		perRefund[c.r.ID]++
		st := StatusSuggested
		if auto {
			st = StatusAuto
		}
		out = append(out, Pair{From: c.r.ID, To: c.p.ID, Kind: KindRefund, Status: st})
	}
	return out
}

// refundable: a credit that could be a refund. Something the user or a rule
// called by another name is not; a credit on a card or one the statement calls
// a refund is the kind we link without being asked.
func refundable(t Txn) bool {
	switch t.Kind {
	case "refund":
		return true
	case "income":
		return t.KindSource != "user" && t.KindSource != "rule"
	}
	return false
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
