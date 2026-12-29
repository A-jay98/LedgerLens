package receipt

import (
	"image"
	"strings"
	"testing"
	"time"
)

func parse(text string) Receipt {
	var ls []Line
	for _, l := range strings.Split(text, "\n") {
		ls = append(ls, Line{Text: l})
	}
	return Parse(ls)
}

const costco = `COSTCO WHOLESALE
Exampletown #999
Member 000000000000
60357 MIXED PEPPER 7.99
1234567 KS PAPER TWL 23.99 GP
1757575 TPD/1234567 5.00-GP
2 @ 5.49
30669 ORG SPINACH 10.98
SUBTOTAL 37.96
TAX 2.28
**** TOTAL 40.24
XXXXXXXXXXXX0000 CHIP
MasterCard 40.24
CHANGE 0.00
(G)GST 5% 0.95
(P)PST 7% 1.33
TOTAL NUMBER OF ITEMS SOLD = 4
2026/03/14 14:02`

func TestParseCostco(t *testing.T) {
	r := parse(costco)
	if !r.Balanced() || r.Total != 4024 || r.Tax != 228 || r.Subtotal != 3796 || r.Refund || r.Merchant != "Costco" {
		t.Fatalf("read %+v", r)
	}
	if !r.Date.Equal(time.Date(2026, 3, 14, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("date %v", r.Date)
	}
	if r.TaxByCode["G"] != 95 || r.TaxByCode["P"] != 133 {
		t.Errorf("tax by code %v", r.TaxByCode)
	}
	if len(r.Items) != 3 {
		t.Fatalf("items %+v", r.Items)
	}
	if twl := r.Items[1]; twl.Discount != 500 || twl.Net() != 1899 || twl.TaxCode != "GP" || twl.Code != "1234567" {
		t.Errorf("the instant saving belongs to the towels: %+v", twl)
	}
	if sp := r.Items[2]; sp.Quantity != 2 || sp.Price != 1098 || sp.Unsure || sp.TaxCode != "" {
		t.Errorf("spinach %+v", sp)
	}
}

func TestParseFlagsAQuantityThatDoesNotFit(t *testing.T) {
	r := parse(strings.Replace(costco, "SPINACH 10.98", "SPINACH 16.98", 1))
	if r.Balanced() || !r.Items[2].Unsure {
		t.Errorf("2 x 5.49 is not 16.98: %+v", r.Items[2])
	}
}

func TestParseAnotherShop(t *testing.T) {
	r := parse("CORNER GROCER\n12 Sample St\nMilk 2% 5.89\nBread 3.49\nShampoo 8.00 H\nSubtotal 17.38\nHST 13% 1.04\nTotal $18.42\nVisa 18.42\n03/14/2026 10:11")
	if !r.Balanced() || r.Total != 1842 || r.Tax != 104 || len(r.Items) != 3 {
		t.Errorf("read %+v", r)
	}
}

func TestParseTellsARefundFromTheShopsRules(t *testing.T) {
	for _, footer := range []string{"NO REFUNDS WITHOUT RECEIPT", "Refunds within 30 days with receipt", "No refund on clearance items", "REFUND"} {
		if r := parse(costco + "\n" + footer); r.Refund || !r.Balanced() {
			t.Errorf("%q made it a refund", footer)
		}
	}
	if r := parse("SHOP\nNO REFUNDS ON SALE ITEMS\nMILK 5.00\nTOTAL 5.00"); r.Refund {
		t.Error("a rule above the items made it a refund")
	}
	for _, s := range []string{
		"SHOP\n** REFUND **\nMILK 5.00\nTOTAL 5.00",
		"SHOP\nMILK 5.00-\nSUBTOTAL 5.00-\nTOTAL 5.00-",
	} {
		if r := parse(s); !r.Refund || r.Total != 500 || r.Items[0].Net() != 500 {
			t.Errorf("not a refund: %+v", r)
		}
	}
}

func TestNameKeyIgnoresHowItWasPrinted(t *testing.T) {
	if a, b := NameKey("KS PAPER TWL"), NameKey("ks paper-twl"); a != b || a == "" {
		t.Errorf("%q, %q", a, b)
	}
}

// Two readings of one page, each wrong on another line, give the right one.
func TestReconcileTakesThePricesThatAddUp(t *testing.T) {
	a := parse(strings.Replace(costco, "PEPPER 7.99", "PEPPER 1.99", 1))
	b := parse(strings.Replace(costco, "TWL 23.99", "TWL 28.99", 1))
	if a.Balanced() || b.Balanced() {
		t.Fatal("both should be off")
	}
	if r := reconcile([]Receipt{a, b}); !r.Balanced() || r.Items[0].Net() != 799 || r.Items[1].Net() != 1899 {
		t.Errorf("reconciled %+v", r.Items)
	}
}

func TestOrientTurnsPhotosUpright(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 3, 2))
	g.Pix[0] = 200 // top left as stored
	// Orientation 6, an iPhone held upright: the stored top left is the top right.
	if o := orient(g, 6); o.Rect.Dx() != 2 || o.Rect.Dy() != 3 || o.GrayAt(1, 0).Y != 200 {
		t.Errorf("turned to %v %v", o.Rect, o.Pix)
	}
}
