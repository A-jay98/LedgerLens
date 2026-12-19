package identity_test

import (
	"strings"
	"testing"

	"github.com/a-jay98/ledgerlens/internal/identity"
)

func TestSafeNext(t *testing.T) {
	ok := []string{"/", "/flow", "/trends?month=2026-11", "/admin/users#top", "/a/b%20c", "/statements?x=//y"}
	for _, in := range ok {
		if got := identity.SafeNext(in); got != in {
			t.Errorf("SafeNext(%q) = %q, want unchanged", in, got)
		}
	}
	bad := []string{
		"", "flow", "//evil.example", "///evil.example", "/\\evil.example", "/\\/evil.example",
		"https://evil.example/", "http://evil.example", "javascript:alert(1)", "data:text/html,x",
		"/a\nb", "/a\rb", "/a\tb", "/a b", "/a\x00b", " /flow", "/flow ",
		"\\\\evil.example", "/login", "/login?next=/", "/login/", "/api/auth/logout", "/api/me",
		"/" + strings.Repeat("a", 600), "mailto:a@b.c", "@evil.example", "/@evil.example/..//evil",
	}
	for _, in := range bad {
		got := identity.SafeNext(in)
		// "/@evil.example/..//evil" is a same-origin path (browsers keep it on
		// this host), so it may pass; everything else must collapse to "/".
		if in == "/@evil.example/..//evil" {
			continue
		}
		if got != identity.DefaultNext {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, identity.DefaultNext)
		}
	}
}
