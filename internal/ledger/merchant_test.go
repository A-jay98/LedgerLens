package ledger

import "testing"

func TestNormaliseMerchant(t *testing.T) {
	cases := []struct{ in, key, display string }{
		{"tim hortons #1234 toronto on", "TIM HORTONS", "Tim Hortons"},
		{"TIM HORTONS #1234", "TIM HORTONS", "Tim Hortons"},
		{"SQ *BLUE BOTTLE COFFEE", "BLUE BOTTLE COFFEE", "Blue Bottle Coffee"},
		{"SQ*BLUE BOTTLE COFFEE", "BLUE BOTTLE COFFEE", "Blue Bottle Coffee"},
		{"TST* THE PUB", "THE PUB", "The Pub"},
		{"PAYPAL *SPOTIFYAB", "SPOTIFYAB", "Spotifyab"},
		{"SP GOODS CO", "GOODS CO", "Goods Co"},
		{"AMZN Mktp CA*2K4HG8Z1", "AMAZON", "Amazon"},
		{"AMAZON.CA*1A2B3C4D", "AMAZON", "Amazon"},
		{"Amazon.ca Prime Membership", "AMAZON PRIME", "Amazon Prime"},
		{"NETFLIX.COM 866-579-7172 ON", "NETFLIX.COM", "Netflix.com"},
		{"APPLE.COM/BILL", "APPLE.COM", "Apple.com"},
		{"WWW.SOMESHOP.CA/ORDERS/12", "SOMESHOP.CA", "Someshop.ca"},
		{"LOBLAWS 05/14 #0123", "LOBLAWS", "Loblaws"},
		{"PETRO CANADA 2024-05-14 CALGARY AB", "PETRO CANADA CALGARY", "Petro Canada Calgary"},
		{"SHELL C12345 CALGARY AB", "SHELL", "Shell"},
		{"COSTCO WHOLESALE W1234 TORONTO ON CAN", "COSTCO WHOLESALE", "Costco Wholesale"},
		{"7 ELEVEN 12345", "7 ELEVEN", "7 Eleven"},
		{"UBER *EATS", "UBER EATS", "Uber Eats"},
		{"SPOTIFY*P3A4B5C", "SPOTIFY", "Spotify"},
		{"  lots   of   space  ", "LOTS OF SPACE", "Lots Of Space"},
		{"CA", "CA", "Ca"}, // a lone place code is not stripped to nothing
		{"#1234", "1234", "1234"},
		{"", "UNKNOWN", "Unknown"},
		{"***", "***", "***"},
	}
	for _, c := range cases {
		k, d := NormaliseMerchant(c.in)
		if k != c.key || d != c.display {
			t.Errorf("NormaliseMerchant(%q) = %q, %q; want %q, %q", c.in, k, d, c.key, c.display)
		}
		if k == "" || d == "" {
			t.Errorf("NormaliseMerchant(%q) returned an empty value", c.in)
		}
	}
}

func TestNormaliseMerchantIsStable(t *testing.T) {
	// Same merchant, different store numbers, one key.
	a, _ := NormaliseMerchant("TIM HORTONS #1234 TORONTO ON")
	b, _ := NormaliseMerchant("Tim Hortons #9 OTTAWA ON")
	if a != b {
		t.Fatalf("%q != %q", a, b)
	}
	// Idempotent.
	k, _ := NormaliseMerchant(a)
	if k != a {
		t.Fatalf("not idempotent: %q -> %q", a, k)
	}
}
