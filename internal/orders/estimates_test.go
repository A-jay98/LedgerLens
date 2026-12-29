package orders

import (
	"testing"

	"github.com/google/uuid"
)

func TestEstimateAddsUpToTheCentWithTheChargesSign(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	h := ShopHistory{Receipts: 5, ByCategory: map[uuid.UUID]int64{a: 123456, b: 98765, c: 4321}}
	for _, charge := range []int64{-1, -2, -999, -10001, -1_234_567, 4321, 7} {
		parts := Estimate(h, 3, charge)
		if parts == nil {
			t.Fatalf("%d: no estimate", charge)
		}
		var sum int64
		for _, p := range parts {
			if p.Cents == 0 || (p.Cents < 0) != (charge < 0) {
				t.Fatalf("%d: part %+v has the wrong sign or is empty", charge, p)
			}
			sum += p.Cents
		}
		if sum != charge {
			t.Fatalf("%d: parts add up to %d", charge, sum)
		}
	}
}

func TestEstimateRefusesToGuessFromLittle(t *testing.T) {
	a := uuid.New()
	h := ShopHistory{Receipts: 2, ByCategory: map[uuid.UUID]int64{a: 1000}}
	if Estimate(h, 3, -5000) != nil {
		t.Error("two receipts are too few")
	}
	if Estimate(ShopHistory{Receipts: 9}, 3, -5000) != nil {
		t.Error("receipts without a category say nothing")
	}
	if Estimate(h, 1, 0) != nil {
		t.Error("nothing to split")
	}
}

func TestEstimateLeavesOutTinyCategoriesAndSpreadsThemOver(t *testing.T) {
	big, tiny := uuid.New(), uuid.New()
	h := ShopHistory{Receipts: 4, ByCategory: map[uuid.UUID]int64{big: 99_000, tiny: 100}}
	parts := Estimate(h, 3, -20000)
	if len(parts) != 1 || parts[0].CategoryID != big || parts[0].Cents != -20000 {
		t.Fatalf("parts = %+v", parts)
	}
	// Same history, same answer, whatever the map order.
	x, y := Estimate(h, 3, -777), Estimate(h, 3, -777)
	if len(x) != len(y) || x[0] != y[0] {
		t.Fatal("not deterministic")
	}
}
