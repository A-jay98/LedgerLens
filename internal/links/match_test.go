package links

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	chq, sav, card = uuid.New(), uuid.New(), uuid.New()
	shop, cafe     = uuid.New(), uuid.New()
)

func day(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

func tx(acct uuid.UUID, kind string, d int, amount int64, merchant uuid.UUID, txKind, src string) Txn {
	return Txn{ID: uuid.New(), Account: acct, AccountKind: kind, Day: day(d), Amount: amount, Merchant: merchant, Kind: txKind, KindSource: src}
}

func find(t *testing.T, ps []Pair, from, to uuid.UUID) Pair {
	t.Helper()
	for _, p := range ps {
		if p.From == from && p.To == to {
			return p
		}
	}
	t.Fatalf("no pair %v -> %v in %+v", from, to, ps)
	return Pair{}
}

func TestTwoIdenticalTransfersOnOneDayAreOnlySuggested(t *testing.T) {
	o1 := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	o2 := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	i1 := tx(sav, "savings", 3, 50000, cafe, "income", "default")
	i2 := tx(sav, "savings", 3, 50000, cafe, "income", "default")
	got := Match([]Txn{o1, o2, i1, i2}, nil)
	if len(got) != 4 {
		t.Fatalf("want all four crossings suggested, got %+v", got)
	}
	for _, p := range got {
		if p.Status != StatusSuggested || p.Kind != KindTransfer {
			t.Errorf("%+v: want a suggested transfer", p)
		}
	}
}

func TestUniqueTransferBetweenChequingAndSavingsIsAuto(t *testing.T) {
	o := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	i := tx(sav, "savings", 5, 50000, cafe, "income", "default")
	p := find(t, Match([]Txn{o, i}, nil), i.ID, o.ID)
	if p.Status != StatusAuto || p.Kind != KindTransfer {
		t.Fatalf("got %+v", p)
	}
}

func TestSixDaysApartIsNotACandidate(t *testing.T) {
	o := tx(chq, "chequing", 1, -50000, cafe, "spend", "default")
	i := tx(sav, "savings", 7, 50000, shop, "income", "default")
	if got := Match([]Txn{o, i}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestSameAccountIsNotATransfer(t *testing.T) {
	o := tx(chq, "chequing", 1, -50000, cafe, "spend", "default")
	i := tx(chq, "chequing", 1, 50000, shop, "income", "default")
	if got := Match([]Txn{o, i}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestCardPaymentNeedsCreditOnTheReceivingSide(t *testing.T) {
	out := tx(chq, "chequing", 10, -123456, cafe, "card_payment", "rule")
	in := tx(card, "credit", 11, 123456, cafe, "card_payment", "statement")
	p := find(t, Match([]Txn{out, in}, nil), in.ID, out.ID)
	if p.Kind != KindCardPayment || p.Status != StatusAuto {
		t.Fatalf("got %+v", p)
	}
	// Reversed: the credit-card side pays out to chequing - a transfer, never a card payment.
	out2 := tx(card, "credit", 10, -9900, cafe, "spend", "default")
	in2 := tx(chq, "chequing", 10, 9900, cafe, "income", "default")
	q := find(t, Match([]Txn{out2, in2}, nil), in2.ID, out2.ID)
	if q.Kind != KindTransfer || q.Status != StatusSuggested {
		t.Fatalf("a cash advance is only suggested: %+v", q)
	}
}

func TestCardCoincidenceWithoutAHintIsOnlySuggested(t *testing.T) {
	// A chequing debit and a card credit of the same size: no rule, no hint.
	out := tx(chq, "chequing", 10, -2500, cafe, "spend", "default")
	in := tx(card, "credit", 11, 2500, shop, "refund", "default")
	p := find(t, Match([]Txn{out, in}, nil), in.ID, out.ID)
	if p.Status != StatusSuggested {
		t.Fatalf("got %+v", p)
	}
}

func TestUserOrRuleKindBlocksTransferMatching(t *testing.T) {
	out := tx(chq, "chequing", 3, -50000, cafe, "spend", "user")
	in := tx(sav, "savings", 3, 50000, cafe, "income", "rule")
	if got := Match([]Txn{out, in}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestRejectedPairIsNeverProposedAgain(t *testing.T) {
	o := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	i := tx(sav, "savings", 3, 50000, cafe, "income", "default")
	ex := []Existing{{ID: uuid.New(), From: i.ID, To: o.ID, Kind: KindTransfer, Status: StatusRejected}}
	if got := Match([]Txn{o, i}, ex); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestRejectingOneOfTwoLeavesTheOtherUniqueAndAuto(t *testing.T) {
	o1 := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	o2 := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	i1 := tx(sav, "savings", 3, 50000, cafe, "income", "default")
	ex := []Existing{{ID: uuid.New(), From: i1.ID, To: o1.ID, Kind: KindTransfer, Status: StatusRejected}}
	p := find(t, Match([]Txn{o1, o2, i1}, ex), i1.ID, o2.ID)
	if p.Status != StatusAuto {
		t.Fatalf("got %+v", p)
	}
}

func TestLivePairsAreLeftAlone(t *testing.T) {
	o := tx(chq, "chequing", 3, -50000, cafe, "transfer", "link")
	i := tx(sav, "savings", 3, 50000, cafe, "transfer", "link")
	i3 := tx(sav, "savings", 4, 50000, cafe, "income", "default")
	ex := []Existing{{ID: uuid.New(), From: i.ID, To: o.ID, Kind: KindTransfer, Status: StatusConfirmed}}
	if got := Match([]Txn{o, i, i3}, ex); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestExactUniqueRefundIsAuto(t *testing.T) {
	p := tx(card, "credit", 1, -4599, shop, "spend", "default")
	r := tx(card, "credit", 20, 4599, shop, "refund", "default")
	got := find(t, Match([]Txn{p, r}, nil), r.ID, p.ID)
	if got.Status != StatusAuto || got.Kind != KindRefund {
		t.Fatalf("got %+v", got)
	}
}

func TestRefundWithTwinPurchasesIsOnlySuggested(t *testing.T) {
	p1 := tx(card, "credit", 1, -4599, shop, "spend", "default")
	p2 := tx(card, "credit", 3, -4599, shop, "spend", "default")
	r := tx(card, "credit", 20, 4599, shop, "refund", "default")
	got := Match([]Txn{p1, p2, r}, nil)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	for _, g := range got {
		if g.Status != StatusSuggested {
			t.Errorf("%+v", g)
		}
	}
}

func TestRefundWithTwinRefundsIsOnlySuggested(t *testing.T) {
	p := tx(card, "credit", 1, -4599, shop, "spend", "default")
	r1 := tx(card, "credit", 20, 4599, shop, "refund", "default")
	r2 := tx(card, "credit", 22, 4599, shop, "refund", "default")
	for _, g := range Match([]Txn{p, r1, r2}, nil) {
		if g.Status != StatusSuggested {
			t.Errorf("%+v", g)
		}
	}
}

func TestPartialRefundIsSuggestedAndNeverAbovePurchase(t *testing.T) {
	p := tx(card, "credit", 1, -10000, shop, "spend", "default")
	part := tx(card, "credit", 20, 2500, shop, "refund", "default")
	big := tx(card, "credit", 21, 12000, shop, "refund", "default")
	got := Match([]Txn{p, part, big}, nil)
	if find(t, got, part.ID, p.ID).Status != StatusSuggested {
		t.Fatalf("got %+v", got)
	}
	if len(got) != 1 {
		t.Fatalf("a refund above the purchase must not be proposed: %+v", got)
	}
}

func TestRefundWindowAndOrder(t *testing.T) {
	p := tx(card, "credit", 1, -4599, shop, "spend", "default")
	late := tx(card, "credit", 1, 4599, shop, "refund", "default")
	late.Day = p.Day.AddDate(0, 0, 121)
	early := tx(card, "credit", 1, 4599, shop, "refund", "default")
	early.Day = p.Day.AddDate(0, 0, -1)
	edge := tx(card, "credit", 1, 4599, shop, "refund", "default")
	edge.Day = p.Day.AddDate(0, 0, 120)
	got := Match([]Txn{p, late, early}, nil)
	if len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := Match([]Txn{p, edge}, nil); len(got) != 1 || got[0].Status != StatusAuto {
		t.Fatalf("day 120 should link: %+v", got)
	}
}

func TestRefundNeedsTheSameMerchant(t *testing.T) {
	p := tx(card, "credit", 1, -4599, shop, "spend", "default")
	r := tx(card, "credit", 20, 4599, cafe, "refund", "default")
	if got := Match([]Txn{p, r}, nil); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestPurchaseFullyRefundedTakesNoMore(t *testing.T) {
	p := tx(card, "credit", 1, -10000, shop, "spend", "default")
	done := tx(card, "credit", 5, 10000, shop, "refund", "link")
	again := tx(card, "credit", 20, 3000, shop, "refund", "default")
	ex := []Existing{{ID: uuid.New(), From: done.ID, To: p.ID, Kind: KindRefund, Status: StatusAuto}}
	if got := Match([]Txn{p, done, again}, ex); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestIncomeOnChequingFromAMerchantIsNeverAnAutoRefund(t *testing.T) {
	// An e-transfer sent and one received for the same amount share a merchant.
	p := tx(chq, "chequing", 1, -5000, cafe, "spend", "default")
	in := tx(sav, "savings", 20, 5000, cafe, "income", "default")
	in.Account = uuid.New()
	for _, g := range Match([]Txn{p, in}, nil) {
		if g.Kind == KindRefund && g.Status == StatusAuto {
			t.Fatalf("auto refund from income: %+v", g)
		}
	}
	// And a credit a rule or the user called income is not considered at all.
	in.KindSource = "rule"
	for _, g := range Match([]Txn{p, in}, nil) {
		if g.Kind == KindRefund {
			t.Fatalf("refund proposed for a rule-classified credit: %+v", g)
		}
	}
}

func TestMatchIsStableOnRerun(t *testing.T) {
	o := tx(chq, "chequing", 3, -50000, cafe, "spend", "default")
	i := tx(sav, "savings", 4, 50000, cafe, "income", "default")
	p := tx(card, "credit", 1, -4599, shop, "spend", "default")
	r := tx(card, "credit", 20, 4599, shop, "refund", "default")
	first := Match([]Txn{o, i, p, r}, nil)
	var ex []Existing
	for _, f := range first {
		ex = append(ex, Existing{ID: uuid.New(), From: f.From, To: f.To, Kind: f.Kind, Status: f.Status})
	}
	// After applying, the halves carry source link.
	for _, x := range []*Txn{&o, &i} {
		x.Kind, x.KindSource = "transfer", "link"
	}
	r.KindSource = "link"
	if again := Match([]Txn{o, i, p, r}, ex); len(again) != 0 {
		t.Fatalf("second pass proposed %+v", again)
	}
}

func TestStatementRefundIsLinkedToItsPurchaseNotToAnEqualDebit(t *testing.T) {
	p := tx(card, "credit", 1, -4000, shop, "spend", "default")
	r := tx(chq, "chequing", 20, 4000, shop, "refund", "statement")
	o := tx(sav, "savings", 22, -4000, cafe, "spend", "default")
	for _, g := range Match([]Txn{p, r, o}, nil) {
		if g.Kind != KindRefund || g.To != p.ID {
			t.Fatalf("unexpected %+v", g)
		}
	}
}

func TestPaychequeAgainstRentIsOnlySuggested(t *testing.T) {
	in := tx(chq, "chequing", 1, 250000, shop, "income", "statement")
	out := tx(sav, "savings", 2, -250000, cafe, "spend", "default")
	if g := find(t, Match([]Txn{in, out}, nil), in.ID, out.ID); g.Status != StatusSuggested {
		t.Fatalf("%+v", g)
	}
}

func TestPurchaseInALiveTransferTakesNoRefund(t *testing.T) {
	out := tx(chq, "chequing", 1, -4000, shop, "transfer", "link")
	r := tx(card, "credit", 20, 4000, shop, "refund", "default")
	if got := Match([]Txn{out, r}, nil); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}
