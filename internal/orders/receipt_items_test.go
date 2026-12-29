package orders

import (
	"testing"

	"github.com/google/uuid"
)

func TestShareTaxFollowsTheLetters(t *testing.T) {
	items := func() []ReceiptItem {
		return []ReceiptItem{
			{Name: "BANANAS", PriceCents: 199},
			{Name: "PAPER TWL", PriceCents: 2399, DiscountCents: 500, TaxCode: "GP"},
			{Name: "KIDS SOCKS", PriceCents: 1399, TaxCode: "G"},
		}
	}
	for name, c := range map[string]struct {
		tax    int64
		byCode map[string]int64
		want   []int64
	}{
		"each tax on its own items":        {298, map[string]int64{"G": 165, "P": 133}, []int64{0, 228, 70}},
		"no breakdown: over lettered ones": {298, nil, []int64{0, 172, 126}},
		"breakdown that does not add up":   {298, map[string]int64{"G": 100}, []int64{0, 172, 126}},
	} {
		got := items()
		shareTax(got, c.tax, c.byCode)
		for i, w := range c.want {
			if got[i].TaxCents != w {
				t.Errorf("%s: item %d has %d of the tax, want %d", name, i, got[i].TaxCents, w)
			}
		}
	}
}

func TestCategoriseLearnedThenGuessed(t *testing.T) {
	groceries, household, kids, mine := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	builtin := map[string]uuid.UUID{"food.groceries": groceries, "shopping.household": household, "family.kids": kids}
	items := []ReceiptItem{
		{Code: "1234567", Name: "KS PAPER TWL", TaxCode: "GP"},
		{Name: "XQZ BLORP"},                // untaxed at a food shop
		{Name: "XQZ BLORP", TaxCode: "GP"}, // could be anything
		{Code: "555", Name: "DIAPERS", TaxCode: "G"},
		{Name: "ECO FEE", TaxCode: "G"},
	}
	categorise("costco", items, map[string]uuid.UUID{"#1234567": mine}, builtin)
	want := []struct {
		id     *uuid.UUID
		source string
	}{{&mine, CategoryLearned}, {&groceries, CategoryGuess}, {nil, ""}, {&kids, CategoryGuess}, {&kids, CategoryGuess}}
	for i, w := range want {
		it := items[i]
		if it.CategorySource != w.source || (it.CategoryID == nil) != (w.id == nil) || w.id != nil && *it.CategoryID != *w.id {
			t.Errorf("%s: %v (%s), want %v (%s)", it.Name, it.CategoryID, it.CategorySource, w.id, w.source)
		}
	}
}

func TestByCategoryNeverWritesANegativeLine(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	got := byCategory([]ReceiptItem{
		{Name: "A", PriceCents: 500, CategoryID: &a}, {Name: "B", PriceCents: 400, CategoryID: &b}, {Name: "BACK", PriceCents: -600, CategoryID: &c},
	})
	if len(got) != 1 || got[0].TotalCents != 300 {
		t.Errorf("lines %+v", got)
	}
}

func TestByCategoryKeepsTheTotal(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	got := byCategory([]ReceiptItem{
		{Name: "BREAD", PriceCents: 500, CategoryID: &a},
		{Name: "TOWELS", PriceCents: 2000, TaxCents: 240, CategoryID: &b},
		{Name: "MILK", PriceCents: 600, CategoryID: &a},
		{Name: "RETURNED JEANS", PriceCents: -300, CategoryID: &c},
	})
	if len(got) != 2 || *got[0].CategoryID != b || got[0].TotalCents != 1940 || *got[1].CategoryID != a || got[1].TotalCents != 1100 {
		t.Errorf("lines %+v", got)
	}
}
