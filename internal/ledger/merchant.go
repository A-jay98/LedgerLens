package ledger

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	spaceRun = regexp.MustCompile(`\s+`)
	// Processor prefixes: Square, Toast, PayPal. The merchant follows.
	processorPrefix = regexp.MustCompile(`^(?:SQ|TST|PAYPAL|PP)\s*\*\s*`)
	// SP is Shopify's prefix; it needs a following word.
	shopifyPrefix = regexp.MustCompile(`^SP\s+`)
	amazonMarket  = regexp.MustCompile(`^(?:AMZN\s*MKTP|AMAZON\.(?:CA|COM)|AMAZON\s*MKTPL|AMAZON\s*MARKETPLACE|AMZ\s*\*)`)
	primeWord     = regexp.MustCompile(`\bPRIME\b`)
	phone         = regexp.MustCompile(`(?:\b1[-. ])?\(?\b\d{3}\)?[-. ]\d{3}[-. ]\d{4}\b|\b\d{3}-\d{4}\b`)
	date          = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b|\b\d{1,2}/\d{1,2}(?:/\d{2,4})?\b`)
	// A code after '*' that mixes letters and digits is a reference, not a name.
	starCode = regexp.MustCompile(`\*[A-Z0-9]*\d[A-Z0-9]*`)
	keepRune = func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '&' || r == '.' || r == '-'
	}
)

// placeSuffix are province and country codes that end a descriptor.
var placeSuffix = map[string]bool{
	"AB": true, "BC": true, "MB": true, "NB": true, "NL": true, "NS": true, "NT": true,
	"NU": true, "ON": true, "PE": true, "QC": true, "SK": true, "YT": true,
	"CA": true, "CAN": true, "US": true, "USA": true,
}

// NormaliseMerchant turns a statement descriptor into a stable merchant key
// and a display name. The key is upper case with store numbers, reference
// codes, phone numbers, dates, URL tails, a trailing province or country and
// a trailing city (only when a store number precedes it) removed. Processor
// prefixes (SQ *, TST*, PAYPAL *, SP ) are dropped but what follows is kept;
// Amazon marketplace codes collapse to AMAZON. The key is never empty.
func NormaliseMerchant(descriptor string) (key, display string) {
	s := spaceRun.ReplaceAllString(strings.ToUpper(strings.TrimSpace(descriptor)), " ")
	fallback := s
	if fallback == "" {
		fallback = "UNKNOWN"
	}

	s = processorPrefix.ReplaceAllString(s, "")
	if rest := shopifyPrefix.ReplaceAllString(s, ""); rest != "" {
		s = rest
	}
	if amazonMarket.MatchString(s) {
		if primeWord.MatchString(s) {
			return finish("AMAZON PRIME", fallback)
		}
		return finish("AMAZON", fallback)
	}

	s = phone.ReplaceAllString(s, " ")
	s = date.ReplaceAllString(s, " ")
	s = starCode.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "*", " ")

	var tokens []string
	for _, t := range strings.Fields(s) {
		if i := strings.Index(t, "/"); i >= 0 { // URL tail
			t = t[:i]
		}
		t = strings.TrimPrefix(t, "WWW.")
		t = strings.Map(func(r rune) rune {
			if keepRune(r) {
				return r
			}
			if r == '#' {
				return r
			}
			return -1
		}, t)
		t = strings.Trim(t, ".-")
		if t != "" {
			tokens = append(tokens, t)
		}
	}

	// Trailing country then province (… TORONTO ON CAN).
	for range 2 {
		if n := len(tokens); n > 1 && placeSuffix[tokens[n-1]] {
			tokens = tokens[:n-1]
		}
	}
	// The first store number ends the name; a short city after it goes too.
	for i := 1; i < len(tokens); i++ {
		if isStoreNumber(tokens[i]) {
			if len(tokens)-i-1 <= 3 {
				tokens = tokens[:i]
			} else {
				tokens = append(tokens[:i:i], tokens[i+1:]...)
			}
			break
		}
	}
	// Any remaining reference tokens.
	kept := tokens[:0]
	for i, t := range tokens {
		if i > 0 && isStoreNumber(t) {
			continue
		}
		kept = append(kept, strings.TrimPrefix(t, "#"))
	}
	return finish(strings.Join(kept, " "), fallback)
}

// isStoreNumber reports #123, 1234, or a code such as W1234 / 2K4HG8Z.
func isStoreNumber(t string) bool {
	if strings.HasPrefix(t, "#") {
		return true
	}
	digits, letters := 0, 0
	for _, r := range t {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letters++
		}
	}
	switch {
	case digits == 0:
		return false
	case letters == 0:
		return digits >= 2
	default:
		return digits >= 3 && len(t) >= 4
	}
}

func finish(key, fallback string) (string, string) {
	key = strings.TrimSpace(spaceRun.ReplaceAllString(key, " "))
	if key == "" {
		key = fallback
	}
	return key, titleCase(key)
}

func titleCase(key string) string {
	words := strings.Fields(strings.ToLower(key))
	for i, w := range words {
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}
