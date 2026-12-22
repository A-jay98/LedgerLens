package identity

import (
	"net/url"
	"strings"
)

// DefaultNext is where sign-in lands when the requested destination is absent
// or unsafe.
const DefaultNext = "/"

// maxNextLen bounds the stored destination.
const maxNextLen = 512

// SafeNext returns raw when it is a same-origin path (and optional query or
// fragment) the app may redirect to after sign-in, else DefaultNext. It is a
// strict allow-list rather than a block-list: the value must start with a
// single "/", contain no backslash, control character or whitespace (browsers
// treat "\" like "/", so "/\evil.example" would leave the site), and parse to
// a URL without scheme or host. Callers must apply it both when a login
// starts and when it finishes.
func SafeNext(raw string) string {
	if raw == "" || len(raw) > maxNextLen || raw[0] != '/' || strings.HasPrefix(raw, "//") {
		return DefaultNext
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f || r == '\\' {
			return DefaultNext
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return DefaultNext
	}
	// The login page itself would loop.
	if u.Path == "/login" || strings.HasPrefix(u.Path, "/login/") || strings.HasPrefix(u.Path, "/api/") {
		return DefaultNext
	}
	return raw
}
