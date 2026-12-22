package ofx

import (
	"strings"
	"time"

	"github.com/a-jay98/ledgerlens/internal/statement"
)

type node struct {
	name     string
	value    string
	children []*node
}

// find returns the first descendant (or n itself) with that name.
func (n *node) find(name string) *node {
	if n.name == name {
		return n
	}
	for _, c := range n.children {
		if f := c.find(name); f != nil {
			return f
		}
	}
	return nil
}

func (n *node) findAll(name string) []*node {
	var out []*node
	var walk func(*node)
	walk = func(x *node) {
		if x.name == name {
			out = append(out, x)
			return
		}
		for _, c := range x.children {
			walk(c)
		}
	}
	walk(n)
	return out
}

// child returns the value of the direct child with that name.
func (n *node) child(name string) string {
	for _, c := range n.children {
		if c.name == name {
			return c.value
		}
	}
	return ""
}

// tokenize builds the element tree. Leaf elements carry text; a tag followed
// by text is a leaf whether or not it is closed. Declarations, comments and
// processing instructions are skipped.
func tokenize(s string) (*node, error) {
	i := indexOFX(s)
	if i < 0 {
		return nil, perr("no <OFX> element")
	}
	s = s[i:]
	root := &node{name: "#root"}
	stack := []*node{root}
	var lastLeaf *node
	lastLeafOpen := false
	count := 0
	for pos := 0; pos < len(s); {
		lt := strings.IndexByte(s[pos:], '<')
		if lt < 0 {
			break
		}
		pos += lt
		if strings.HasPrefix(s[pos:], "<!--") {
			end := strings.Index(s[pos:], "-->")
			if end < 0 {
				break
			}
			pos += end + 3
			continue
		}
		gt := strings.IndexByte(s[pos:], '>')
		if gt < 0 {
			return nil, perr("unterminated tag")
		}
		tag := s[pos+1 : pos+gt]
		pos += gt + 1
		if tag == "" || tag[0] == '?' || tag[0] == '!' {
			continue
		}
		if tag[0] == '/' {
			name := strings.ToUpper(strings.TrimSpace(tag[1:]))
			if lastLeaf != nil && lastLeafOpen && lastLeaf.name == name {
				lastLeafOpen = false
				continue
			}
			lastLeaf = nil
			for k := len(stack) - 1; k > 0; k-- {
				if stack[k].name == name {
					stack = stack[:k]
					break
				}
			}
			continue
		}
		selfClose := strings.HasSuffix(tag, "/")
		fields := strings.Fields(strings.TrimSuffix(tag, "/"))
		if len(fields) == 0 {
			continue
		}
		name := strings.ToUpper(fields[0])
		count++
		if count > maxElements {
			return nil, perr("too many elements")
		}
		n := &node{name: name}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, n)
		if selfClose {
			continue
		}
		next := strings.IndexByte(s[pos:], '<')
		text := s[pos:]
		if next >= 0 {
			text = s[pos : pos+next]
		}
		if strings.TrimSpace(text) != "" {
			n.value = unescape(strings.TrimSpace(text))
			lastLeaf, lastLeafOpen = n, true
			continue
		}
		lastLeaf = nil
		if len(stack) >= maxDepth {
			return nil, perr("nesting too deep")
		}
		stack = append(stack, n)
	}
	return root, nil
}

var entities = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&")

func unescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return entities.Replace(s)
}

// parseDate reads YYYYMMDD[HHMMSS[.XXX][[offset:TZ]]] as the printed calendar
// day at UTC midnight (the time and zone are ignored, never applied).
func parseDate(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if len(v) < 8 {
		return time.Time{}, perr("bad date")
	}
	for _, r := range v[:8] {
		if r < '0' || r > '9' {
			return time.Time{}, perr("bad date")
		}
	}
	t, err := time.Parse("20060102", v[:8])
	if err != nil {
		return time.Time{}, perr("bad date")
	}
	return statement.Day(t.Year(), t.Month(), t.Day()), nil
}

func optDate(v string) (time.Time, error) {
	if strings.TrimSpace(v) == "" {
		return time.Time{}, nil
	}
	return parseDate(v)
}

// parseCents converts an OFX decimal amount to cents exactly. OFX allows "."
// or "," as the one decimal mark and no thousands separator, so a second
// separator, or more than two significant decimals, is an error rather than a
// guess. A leading sign or surrounding parentheses mean negative.
func parseCents(v string) (int64, error) {
	v = strings.ReplaceAll(strings.TrimSpace(v), " ", "")
	neg := false
	if strings.HasPrefix(v, "(") && strings.HasSuffix(v, ")") {
		neg, v = true, v[1:len(v)-1]
	}
	switch {
	case strings.HasPrefix(v, "-"):
		neg, v = !neg, v[1:]
	case strings.HasPrefix(v, "+"):
		v = v[1:]
	}
	whole, frac := v, ""
	if k := strings.IndexAny(v, ".,"); k >= 0 {
		whole, frac = v[:k], v[k+1:]
	}
	if whole == "" && frac == "" {
		return 0, errAmount
	}
	// "1,250" or "1.500" is a thousands separator, not a decimal mark: reject
	// rather than read it 100 times too small. Trailing zeros beyond two
	// decimals ("12.500") are tolerated only after a ".".
	if len(frac) > 2 && !(v[len(whole)] == '.' && strings.Trim(frac[2:], "0") == "") {
		return 0, errAmount
	}
	frac = strings.TrimRight(frac, "0")
	if whole == "" {
		whole = "0"
	}
	if len(whole) > 15 || !allDigits(whole) || !allDigits(frac) {
		return 0, errAmount
	}
	for len(frac) < 2 {
		frac += "0"
	}
	var c int64
	for _, r := range whole + frac {
		c = c*10 + int64(r-'0')
	}
	if neg {
		c = -c
	}
	return c, nil
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

type amountError struct{}

func (amountError) Error() string { return "not a valid amount" }

var errAmount = amountError{}

// indexOFX finds "<OFX" case-insensitively without changing byte offsets
// (strings.ToUpper can change the length of non-ASCII text).
func indexOFX(s string) int {
	for i := 0; i+4 <= len(s); i++ {
		if s[i] == '<' && strings.EqualFold(s[i+1:i+4], "OFX") {
			return i
		}
	}
	return -1
}
