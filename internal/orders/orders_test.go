package orders

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func d(m time.Month, day int) time.Time { return time.Date(2026, m, day, 0, 0, 0, 0, time.UTC) }

func TestSpreadSumsExactlyAndPutsTheRemainderOnTheLargest(t *testing.T) {
	cases := []struct {
		items  []int64
		charge int64
	}{
		{[]int64{1000, 2000}, 3000},    // no difference
		{[]int64{1000, 2000}, 3390},    // shipping and tax
		{[]int64{333, 333, 334}, 1000}, // rounding
		{[]int64{999, 1, 1}, 1100},     // tiny items
		{[]int64{5000, 5000}, 9001},    // a discount, an odd cent
		{[]int64{1_000_000_000_00, 3}, 1_000_000_000_07},
	}
	for _, c := range cases {
		got, err := Spread(c.items, c.charge)
		if err != nil {
			t.Fatalf("%v %d: %v", c.items, c.charge, err)
		}
		var sum int64
		for _, v := range got {
			if v <= 0 {
				t.Fatalf("%v %d: part %d", c.items, c.charge, v)
			}
			sum += v
		}
		if sum != c.charge {
			t.Errorf("%v %d: parts %v add up to %d", c.items, c.charge, got, sum)
		}
	}
	// 10.00 over 3.33 + 3.33 + 3.34: the shared 0 stays, and with 10.01 the cent goes to the largest.
	got, _ := Spread([]int64{333, 333, 334}, 1001)
	if got[2] != 335 || got[0] != 333 {
		t.Errorf("the extra cent must go to the largest item: %v", got)
	}
	for _, bad := range [][]int64{nil, {0}, {-5, 10}} {
		if _, err := Spread(bad, 100); err == nil {
			t.Errorf("%v: want an error", bad)
		}
	}
	// A charge below the items (a discount) shrinks every part in proportion.
	if got, err := Spread([]int64{100, 300}, 200); err != nil || got[0] != 50 || got[1] != 150 {
		t.Errorf("%v %v", got, err)
	}
	if _, err := Spread([]int64{100}, 0); err == nil {
		t.Error("a zero charge must fail")
	}
}

func charge(day time.Time, amount int64) ChargeInfo {
	return ChargeInfo{ID: uuid.New(), Day: day, Amount: amount, Shop: "amazon"}
}

func order(day time.Time, total int64) OrderInfo {
	return OrderInfo{ID: uuid.New(), Shop: "amazon", OrderedOn: day, Total: total}
}

func has(ps []Pair, txn, ord uuid.UUID, shipment string) bool {
	for _, p := range ps {
		if p.Txn == txn && p.Order == ord && p.Shipment == shipment {
			return true
		}
	}
	return false
}

func TestSuggestMatchesAmountAndWindow(t *testing.T) {
	o := order(d(3, 1), 4599)
	for _, c := range []struct {
		day  int
		want bool
	}{{1, true}, {11, true}, {12, false}} {
		ch := charge(d(3, c.day), -4599)
		if got := has(Suggest([]ChargeInfo{ch}, []OrderInfo{o}, nil), ch.ID, o.ID, ""); got != c.want {
			t.Errorf("charge on day %d: matched %v, want %v", c.day, got, c.want)
		}
	}
	before := charge(d(2, 28), -4599)
	if len(Suggest([]ChargeInfo{before}, []OrderInfo{o}, nil)) != 0 {
		t.Error("a charge before the order must not match")
	}
	if len(Suggest([]ChargeInfo{charge(d(3, 2), -4598)}, []OrderInfo{o}, nil)) != 0 {
		t.Error("another amount must not match")
	}
	if len(Suggest([]ChargeInfo{charge(d(3, 2), 4599)}, []OrderInfo{o}, nil)) != 0 {
		t.Error("a credit must not match")
	}
	other := charge(d(3, 2), -4599)
	other.Shop = "netflix"
	if len(Suggest([]ChargeInfo{other}, []OrderInfo{o}, nil)) != 0 {
		t.Error("another shop's charge must not match")
	}
}

func TestSuggestProposesEveryCandidate(t *testing.T) {
	a, b := order(d(3, 1), 2000), order(d(3, 3), 2000)
	ch := charge(d(3, 4), -2000)
	got := Suggest([]ChargeInfo{ch}, []OrderInfo{a, b}, nil)
	if len(got) != 2 || !has(got, ch.ID, a.ID, "") || !has(got, ch.ID, b.ID, "") {
		t.Fatalf("%+v", got)
	}
}

func TestSuggestShipmentTotal(t *testing.T) {
	o := order(d(3, 1), 5000)
	s1, s2 := d(3, 2), d(3, 6)
	o.Shipments = []ShipmentInfo{{Key: "a", ShippedOn: &s1, Total: 2000}, {Key: "b", ShippedOn: &s2, Total: 3000}}
	ch := charge(d(3, 7), -3000)
	got := Suggest([]ChargeInfo{ch}, []OrderInfo{o}, nil)
	if len(got) != 1 || !has(got, ch.ID, o.ID, "b") {
		t.Fatalf("%+v", got)
	}
	// One shipment only: its total is the order's, so the whole order is proposed.
	o.Shipments = o.Shipments[:1]
	o.Total = 2000
	ch = charge(d(3, 3), -2000)
	got = Suggest([]ChargeInfo{ch}, []OrderInfo{o}, nil)
	if len(got) != 1 || !has(got, ch.ID, o.ID, "") {
		t.Fatalf("%+v", got)
	}
}

func TestSuggestNeverProposesARejectedPairOrAClaimedOrder(t *testing.T) {
	o := order(d(3, 1), 2000)
	ch := charge(d(3, 2), -2000)
	rejected := []Existing{{Txn: ch.ID, Order: o.ID, Status: StatusRejected}}
	if got := Suggest([]ChargeInfo{ch}, []OrderInfo{o}, rejected); len(got) != 0 {
		t.Fatalf("a rejected pair came back: %+v", got)
	}
	twin := charge(d(3, 3), -2000)
	confirmed := []Existing{{Txn: ch.ID, Order: o.ID, Status: StatusConfirmed}}
	if got := Suggest([]ChargeInfo{ch, twin}, []OrderInfo{o}, confirmed); len(got) != 0 {
		t.Fatalf("a claimed order was offered again, or a matched charge proposed more: %+v", got)
	}
}

const amazonCSV = `"Website","Order ID","Order Date","Currency","Quantity","Product Name","Total Owed","Ship Date","Payment Instrument Type","Order Status","Carrier Name & Tracking Number"
"Amazon.ca","701-0000001-0000001","2026-03-01T10:00:00Z","CAD","2","USB cable, 2 pack","$22.60","2026-03-02T00:00:00Z","Visa - 1234","Closed","CARRIER 111"
"Amazon.ca","701-0000001-0000001","2026-03-01T10:00:00Z","CAD","1","Desk lamp","$45.20","2026-03-05T00:00:00Z","Visa - 1234","Closed","CARRIER 222"
"Amazon.ca","701-0000002-0000002","2026-03-03T10:00:00Z","CAD","1","Cancelled thing","$9.99","Not Available","Visa - 1234","Cancelled","Not Available"
"Amazon.ca","701-0000003-0000003","2026-03-04T10:00:00Z","USD","1","Dollar thing","$9.99","","Visa - 1234","Closed",""
"Amazon.ca","701-0000004-0000004","2026-03-04T10:00:00Z","CAD","1","No price","Not Available","","Visa - 1234","Closed",""
`

func TestAmazonExportParsesByHeader(t *testing.T) {
	p, err := AmazonExport{}.Parse(strings.NewReader(amazonCSV))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Orders) != 1 || p.SkippedRows != 3 {
		t.Fatalf("%d orders, %d skipped", len(p.Orders), p.SkippedRows)
	}
	o := p.Orders[0]
	if o.Merchant != "Amazon.ca" || o.Ref != "701-0000001-0000001" || o.OrderedOn != d(3, 1) || o.Total() != 6780 || len(o.Items) != 2 {
		t.Fatalf("%+v", o)
	}
	if o.Items[0].Quantity != 2 || o.Items[0].TotalCents != 2260 || o.Items[0].Name != "USB cable, 2 pack" ||
		o.Items[0].Shipment == o.Items[1].Shipment || o.Items[1].ShippedOn == nil || *o.Items[1].ShippedOn != d(3, 5) {
		t.Fatalf("%+v", o.Items)
	}
	// Column order does not matter.
	re := "Total Owed,Product Name,Order Date,Order ID\n$1.50,Pen,2026-03-01,A-1\n"
	p, err = AmazonExport{}.Parse(strings.NewReader("\xef\xbb\xbf" + re))
	if err != nil || len(p.Orders) != 1 || p.Orders[0].Total() != 150 || p.Orders[0].Merchant != "Amazon" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestAmazonExportRefusesAnUnknownLayoutNamingTheColumns(t *testing.T) {
	_, err := AmazonExport{}.Parse(strings.NewReader("Order ID,Date,Item\n1,2026-01-01,x\n"))
	var me *MissingColumnsError
	if !errors.As(err, &me) {
		t.Fatalf("%v", err)
	}
	if strings.Join(me.Missing, "|") != "Order Date|Product Name|Total Owed" {
		t.Fatalf("%v", me.Missing)
	}
	if !strings.Contains(me.Error(), "Order Date") {
		t.Fatal(me.Error())
	}
}

func TestParseMoney(t *testing.T) {
	for in, want := range map[string]int64{"12.34": 1234, "$1,234.5": 123450, "7": 700, "0.07": 7, "-3.00": -300, "12.340": 1234} {
		if got, ok := parseMoney(in); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "1.239", "Not Available"} {
		if _, ok := parseMoney(in); ok {
			t.Errorf("%q must not parse", in)
		}
	}
}

func TestOrderShopCutsOnlyDomains(t *testing.T) {
	for in, want := range map[string]string{
		"Amazon.ca": "amazon", "Amazon": "amazon", "amazon.com": "amazon",
		"St. Lawrence Market": "stlawrencemarket", "Amazon.ca Marketplace": "amazon", "St. X": "stx",
	} {
		if got := orderShop(in); got != want {
			t.Errorf("orderShop(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAmazonExportCleansControlCharacters(t *testing.T) {
	csv := "Order ID,Order Date,Product Name,Total Owed\n1,2026-01-01,\"Pen\x07 \n set\",1.00\n"
	p, err := AmazonExport{}.Parse(strings.NewReader(csv))
	if err != nil || len(p.Orders) != 1 || p.Orders[0].Items[0].Name != "Pen set" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestInScopeListsOnlyTheShipmentsItems(t *testing.T) {
	o := Order{Items: []Item{{Name: "a", Shipment: "s1"}, {Name: "b", Shipment: "s2"}}}
	if got := inScope(o, "s1").Items; len(got) != 1 || got[0].Name != "a" {
		t.Fatalf("%+v", got)
	}
	if got := inScope(o, "").Items; len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	if len(o.Items) != 2 {
		t.Fatal("input changed")
	}
}
