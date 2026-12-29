package orders

import (
	"cmp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/a-jay98/ledgerlens/internal/receipt"
)

// Where an item's category came from.
const (
	CategoryLearned = "learned" // the household said so on an earlier receipt
	CategoryGuess   = "guess"   // from the item's name, or its being untaxed food
	CategoryUser    = "user"
)

// itemKeys are what a choice for an item is remembered under, best first: the
// shop's item number does not change with how well the print was read.
func itemKeys(code, name string) []string {
	var out []string
	if len(code) >= 3 {
		out = append(out, "#"+code)
	}
	if k := receipt.NameKey(name); len(k) >= 3 {
		out = append(out, k)
	}
	return out
}

// guesses map words on receipts, abbreviated as tills print them, to built-in
// category keys. The first list with a match wins. A word matches the start of
// a word in the name, so TOOTHP covers TOOTHPASTE; a trailing $ means the whole word.
var guesses = []struct{ category, words string }{
	{"pets.pet_food", "DOG CAT$ KIBBLE PUPPY KITTEN LITTER"},
	{"family.kids", "DIAPER HUGGIES PAMPERS LEGO TOY TOYS BABY INFANT KIDS$ PULLUPS"},
	{"transport.gas", "GASOLINE UNLEADED DIESEL FUEL"},
	{"transport.car_upkeep", "TIRE TIRES WIPER ANTIFREEZE MOTOROIL WASHERFLUID"},
	{"personal_care.toiletries", "TOOTHP TOOTHB SHAMP CONDITIONER BODYWASH DEOD RAZOR GILLETTE SCHICK LOTION SUNSCR ORALB COLGATE CREST SENSODYNE FLOSS LISTERINE MOUTHWASH NIVEA AVEENO CETAPHIL KLEENEX QTIP TAMPAX ALWAYS$"},
	{"health.pharmacy", "VITAMIN VIT$ VITD VITC MULTIVIT ADVIL TYLENOL IBUPROFEN ALEVE OMEGA PROBIOTIC REACTINE CLARITIN AERIUS MELATONIN BANDAID GLUCOSAMINE MAGNESIUM COLLAGEN"},
	{"shopping.electronics", "HDMI CABLE$ IPAD AIRPOD IPHONE LAPTOP SSD USB PRINTER INK$ CHARGER HEADPH SPEAKER MONITOR ROUTER TV$ CAMERA SONOS"},
	{"shopping.clothing", "TEE$ TEES TSHIRT SHIRT JEAN SOCK PANT JACKET HOOD SHOE BOOT UNDERWEAR BOXER BRIEF BRA$ BRAS$ LEGGING SHORTS SWEAT PYJAMA PAJAMA PJ$ GLOVE MITT VEST$ COAT DRESS$ SLIPPER SANDAL PUMA LEVIS CHAMPION FLEECE POLO$"},
	{"shopping.household", "TWL TOWEL TISSUE NAPKIN TIDE$ DETERG LAUNDRY DOWNY BOUNCE DISH CASCADE FINISH$ GARBAGE GLAD ZIPLOC FOIL PARCHM BATT DURACELL ENERGIZER LYSOL CLOROX SWIFFER BOUNTY CHARMIN CASHMERE$ BULB LED$ SPONGE WIPES VACUUM PILLOW SHEETS DUVET CANDLE CUTLERY PLATES BLEACH WINDEX FEBREZE CONTAINER FRYPAN COOKWARE"},
	{"food.groceries", "CHIP CHOC CANDY COOKIE COKE PEPSI SODA POP$ POPCORN SPARKL WATER JUICE SNACK NUTS ALMOND CASHEW PISTACH GRANOLA CRACKER CROIS MUFFIN BAGEL BREAD SOURD MILK CREAM CHEESE CHS YOG BUTTER EGG BACON CHICK CHKN BEEF PORK HAM$ TURKEY SALMON SHRIMP TUNA FISH STEAK SAUSAGE APPLE BANANA GRAPE BERR BLUEB STRAWB RASPB ORANGE LEMON LIME$ AVOCADO MANGO TOMATO POTATO ONION GARLIC PEPPER CARROT SPINACH LETTUCE SALAD BROCCOLI MUSHROOM RICE PASTA FLOUR SUGAR$ OLIVE OIL$ SAUCE SALSA HUMMUS SOUP CEREAL OATS HONEY JAM$ COFFEE TEA$ FROZ FROZEN PIZZA ORG$ ORGANIC VEG CORN BEANS TOFU"},
}

// addOns are charged because of the item before them and belong with it.
var addOns = []string{"DEPOSIT", "ECOFEE", "ENVIRO", "RECYCL", "CRF", "EHF", "BOTTLEDEP"}

// foodShops sell basic groceries, which carry no tax in Canada, so a line
// without a tax letter there is most likely food.
var foodShops = []string{
	"costco", "walmart", "superstore", "safeway", "loblaws", "nofrills", "metro", "sobeys", "saveonfoods", "farmboy",
	"freshco", "foodbasics", "wholefoods", "thriftyfoods", "tt",
}

// guessCategory proposes a built-in category key for an item, or "".
func guessCategory(name string) string {
	up := strings.ToUpper(name)
	words := strings.FieldsFunc(up, func(r rune) bool { return (r < 'A' || r > 'Z') && (r < '0' || r > '9') })
	joined := strings.Join(words, "")
	for _, g := range guesses {
		for _, w := range strings.Fields(g.words) {
			whole := strings.HasSuffix(w, "$")
			w = strings.TrimSuffix(w, "$")
			for _, have := range words {
				if have == w || !whole && strings.HasPrefix(have, w) {
					return g.category
				}
			}
			// "PAPER TWL" and "BODY WASH" may be printed apart or together.
			if !whole && len(w) >= 7 && strings.Contains(joined, w) {
				return g.category
			}
		}
	}
	return ""
}

func isAddOn(name string) bool {
	k := receipt.NameKey(name)
	return slices.ContainsFunc(addOns, func(w string) bool { return strings.HasPrefix(k, w) || len(w) > 3 && strings.Contains(k, w) })
}

// categorise fills in categories from what was learned and, failing that, a
// guess. learned maps item keys to categories; builtin maps category keys.
func categorise(shop string, items []ReceiptItem, learned, builtin map[string]uuid.UUID) {
	coded := false
	for _, it := range items {
		coded = coded || it.TaxCode != ""
	}
	food := slices.Contains(foodShops, shop) && coded
	var prev, it *ReceiptItem
	for i := range items {
		prev, it = it, &items[i]
		if it.CategoryID != nil {
			continue
		}
		for _, k := range itemKeys(it.Code, it.Name) {
			if c, ok := learned[k]; ok {
				it.CategoryID, it.CategorySource = &c, CategoryLearned
				break
			}
		}
		if it.CategoryID != nil {
			continue
		}
		if isAddOn(it.Name) && prev != nil {
			if prev.CategoryID != nil {
				it.CategoryID, it.CategorySource = prev.CategoryID, CategoryGuess
			}
			continue
		}
		key := guessCategory(it.Name)
		if key == "" && food && it.TaxCode == "" {
			key = "food.groceries"
		}
		if c, ok := builtin[key]; ok {
			it.CategoryID, it.CategorySource = &c, CategoryGuess
		}
	}
}

// shareTax gives each item its part of the tax. Printed letters say which items
// each tax was charged on; when they do not account for the whole tax, it is
// shared over the lettered items, or over all of them when none has a letter.
func shareTax(items []ReceiptItem, tax int64, byCode map[string]int64) {
	for i := range items {
		items[i].TaxCents = 0
	}
	var named int64
	for code, amount := range byCode {
		on := func(it ReceiptItem) bool { return strings.Contains(it.TaxCode, code) }
		if slices.ContainsFunc(items, on) {
			named += amount
		}
	}
	if named == tax {
		for code, amount := range byCode {
			spreadTax(items, amount, func(it ReceiptItem) bool { return strings.Contains(it.TaxCode, code) })
		}
		return
	}
	lettered := func(it ReceiptItem) bool { return it.TaxCode != "" }
	if !slices.ContainsFunc(items, lettered) {
		lettered = func(ReceiptItem) bool { return true }
	}
	spreadTax(items, tax, lettered)
}

// spreadTax shares amount over the items on accepts, in proportion to their
// price. Rounding the running total keeps the shares adding up to amount.
func spreadTax(items []ReceiptItem, amount int64, on func(ReceiptItem) bool) {
	var base int64
	last := -1
	for i, it := range items {
		if on(it) {
			base += it.NetCents()
			last = i
		}
	}
	if last < 0 {
		return
	}
	if base <= 0 {
		items[last].TaxCents += amount
		return
	}
	var seen, given int64
	for i := range items {
		if !on(items[i]) {
			continue
		}
		seen += items[i].NetCents()
		upTo := (2*amount*seen + base) / (2 * base)
		if i == last {
			upTo = amount
		}
		items[i].TaxCents += upTo - given
		given = upTo
	}
}

// byCategory adds the items up to one order line per category, largest first.
// Something returned takes from its category; a category left with nothing or
// less is folded into the largest, so that every line is worth something and
// the lines still add up to the total.
func byCategory(items []ReceiptItem) []ItemInput {
	type group struct {
		category uuid.UUID
		names    []string
		total    int64
	}
	var gs []*group
	at := map[uuid.UUID]*group{}
	for _, it := range items {
		g := at[*it.CategoryID]
		if g == nil {
			g = &group{category: *it.CategoryID}
			at[g.category] = g
			gs = append(gs, g)
		}
		g.total += it.NetCents() + it.TaxCents
		g.names = append(g.names, it.Name)
	}
	bySize := func(a, b *group) int { return cmp.Compare(b.total, a.total) }
	slices.SortStableFunc(gs, bySize)
	for len(gs) > 1 && gs[len(gs)-1].total <= 0 {
		last := gs[len(gs)-1]
		gs[0].total += last.total
		gs[0].names = append(gs[0].names, last.names...)
		gs = gs[:len(gs)-1]
		slices.SortStableFunc(gs, bySize) // the largest may be so no more
	}
	out := make([]ItemInput, len(gs))
	for i, g := range gs {
		out[i] = ItemInput{Name: truncate(strings.Join(g.names, ", "), 300), Quantity: 1, TotalCents: g.total, CategoryID: &g.category}
	}
	return out
}
