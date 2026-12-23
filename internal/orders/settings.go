package orders

import (
	"strings"

	"github.com/a-jay98/ledgerlens/internal/settings"
)

// ShopNames lists the shops whose charges the Orders screen offers. It shows
// up in Admin → Settings by itself. Shops of imported orders count too.
var ShopNames = settings.Define(settings.Def[string]{
	Key:     "orders.shop_names",
	Default: "amazon",
	Description: "Online shops whose card charges are offered for matching to orders, comma separated, " +
		"as they appear in the merchant name (lower case, no spaces). Shops that have imported orders are always included.",
})

// shopKey reduces a name to lower case letters and digits.
func shopKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// orderShop is the part of an order's merchant that a card descriptor carries:
// "Amazon.ca" is "amazon".
func orderShop(merchant string) string {
	merchant = strings.TrimSpace(merchant)
	name := merchant
	// Only a domain-like first word ("Amazon.ca Marketplace") is cut at the dot;
	// "St. Lawrence Market" has a space right after it, so it is not.
	if first, _, _ := strings.Cut(merchant, " "); strings.Contains(first, ".") && !strings.HasSuffix(first, ".") {
		name, _, _ = strings.Cut(first, ".")
	}
	if k := shopKey(name); k != "" {
		return k
	}
	return shopKey(merchant)
}

func parseShops(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if k := shopKey(p); k != "" {
			out = append(out, k)
		}
	}
	return out
}
