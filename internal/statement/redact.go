package statement

import (
	"strings"
	"unicode"
)

// vocabulary is the fixed list of words Redact leaves readable: calendar names
// and the generic words printed on statements. Everything else is masked.
var vocabulary = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		january february march april may june july august september october november december
		jan feb mar apr jun jul aug sep sept oct nov dec
		monday tuesday wednesday thursday friday saturday sunday
		mon tue tues wed thu thur thurs fri sat sun
		account accounts activity advance amount annual available balance billing cad card cash
		charge charges closing credit credits date dates debit debits deposit deposits description
		details due end fee fees from interest limit minimum new opening of page payment payments
		period posted posting previous purchase purchases rate refund refunds statement summary
		the to total transaction transactions transfer transfers usd withdrawal withdrawals
		and for in cr dr`) {
		m[w] = true
	}
	return m
}()

// Redact returns a text rendering of d that is safe to share: it keeps the
// layout (line breaks, column spacing, punctuation) and nothing else.
//
// It is an allow-list. Every digit becomes '9'. Every run of letters becomes
// 'x' (or 'X' for upper case) unless the whole run is a word in the fixed
// vocabulary, written in lower case, UPPER CASE or Capitalised. Of the other
// characters only printable ASCII, tab, newline and a few typographic symbols
// survive; anything else becomes '?'. PDF pages are separated by a form feed.
// Documents without Pages (OFX, CSV) are redacted from Data.
func Redact(d Document) string {
	if len(d.Pages) > 0 {
		parts := make([]string, len(d.Pages))
		for i, p := range d.Pages {
			parts[i] = redactText(p)
		}
		return strings.Join(parts, "\n\f\n")
	}
	if d.MediaType == MediaPDF {
		return "" // no text layer: the raw PDF bytes are never rendered
	}
	return redactText(DecodeText(d.Data))
}

const keptSymbols = "–—‘’“”•·€£¥"

func redactText(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	rs := []rune(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s))
	for i := 0; i < len(rs); {
		r := rs[i]
		switch {
		case unicode.IsLetter(r):
			j := i
			for j < len(rs) && unicode.IsLetter(rs[j]) {
				j++
			}
			sb.WriteString(maskWord(rs[i:j]))
			i = j
			continue
		case unicode.IsDigit(r):
			sb.WriteByte('9')
		case r == '\n' || r == '\t' || r == '\f':
			sb.WriteRune(r)
		case r >= 0x20 && r < 0x7F:
			sb.WriteRune(r)
		case unicode.IsSpace(r):
			sb.WriteByte(' ')
		case strings.ContainsRune(keptSymbols, r):
			sb.WriteRune(r)
		default:
			sb.WriteByte('?')
		}
		i++
	}
	return sb.String()
}

func maskWord(w []rune) string {
	if isVocab(w) {
		return string(w)
	}
	out := make([]byte, len(w))
	for i, r := range w {
		if unicode.IsUpper(r) {
			out[i] = 'X'
		} else {
			out[i] = 'x'
		}
	}
	return string(out)
}

// isVocab reports whether w is a vocabulary word in one of the three
// accepted spellings (so odd casing cannot carry hidden information).
func isVocab(w []rune) bool {
	for _, r := range w {
		if r > unicode.MaxASCII {
			return false
		}
	}
	s := string(w)
	lower := strings.ToLower(s)
	if !vocabulary[lower] {
		return false
	}
	return s == lower || s == strings.ToUpper(s) || s == strings.ToUpper(lower[:1])+lower[1:]
}

// InVocabulary reports whether w is left readable by Redact.
func InVocabulary(w string) bool { return isVocab([]rune(w)) }
