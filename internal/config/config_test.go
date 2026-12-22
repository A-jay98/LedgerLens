package config

import (
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKey = "0123456789abcdef0123456789abcdef"

func lookupMap(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestLoadProduction(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cfg, err := LoadFrom(lookupMap(map[string]string{
		"LEDGERLENS_DATABASE_URL_FILE":       write("db", "postgres://u:p@postgres/ledgerlens\n"),
		"LEDGERLENS_PUBLIC_URL":              "https://ledgerlens.example.com/",
		"LEDGERLENS_SECRET_KEY_FILE":         write("key", testKey+"\n"),
		"LEDGERLENS_OIDC_ISSUER":             "https://id.example.test",
		"LEDGERLENS_OIDC_CLIENT_ID":          "abc",
		"LEDGERLENS_OIDC_CLIENT_SECRET_FILE": write("oidc", "s3cret\n"),
		"LEDGERLENS_LOG_LEVEL":               "warn",
		"LEDGERLENS_TRUSTED_PROXIES":         "10.0.0.1, 192.168.0.0/16",
		"LEDGERLENS_DATA_DIR":                "/data",
		"LEDGERLENS_LISTEN":                  "127.0.0.1:9000",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.PublicURL.String(); got != "https://ledgerlens.example.com" {
		t.Errorf("PublicURL = %q", got)
	}
	if cfg.DatabaseURL != "postgres://u:p@postgres/ledgerlens" || string(cfg.SecretKey) != testKey || cfg.OIDCClientSecret != "s3cret" {
		t.Errorf("secrets must be read from files and trimmed: %+v", cfg)
	}
	if cfg.LogLevel != slog.LevelWarn || cfg.Listen != "127.0.0.1:9000" || cfg.BlobDir() != "/data/blobs" {
		t.Errorf("config: %+v", cfg)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.1/32"), netip.MustParsePrefix("192.168.0.0/16")}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0] != want[0] || cfg.TrustedProxies[1] != want[1] {
		t.Errorf("TrustedProxies = %v", cfg.TrustedProxies)
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFrom(lookupMap(map[string]string{
		"LEDGERLENS_DATABASE_URL": "postgres:///x",
		"LEDGERLENS_PUBLIC_URL":   "http://localhost:5173",
		"LEDGERLENS_SECRET_KEY":   testKey,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != ":8087" || cfg.LogLevel != slog.LevelInfo || cfg.BlobDir() != filepath.Join(".data", "blobs") {
		t.Errorf("defaults: %+v", cfg)
	}
	if !contains(cfg.TrustedProxies, netip.MustParseAddr("127.0.0.1")) || !contains(cfg.TrustedProxies, netip.MustParseAddr("172.17.0.1")) || contains(cfg.TrustedProxies, netip.MustParseAddr("8.8.8.8")) {
		t.Errorf("default trusted proxies: %v", cfg.TrustedProxies)
	}
	if cfg.OIDCIssuer != "" {
		t.Errorf("OIDC must be optional")
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := LoadFrom(lookupMap(map[string]string{
		"LEDGERLENS_PUBLIC_URL":        "ledgerlens.example.com",
		"LEDGERLENS_SECRET_KEY":        "short",
		"LEDGERLENS_OIDC_ISSUER":       "https://id.example.test",
		"LEDGERLENS_LOG_LEVEL":         "loud",
		"LEDGERLENS_TRUSTED_PROXIES":   "nonsense",
		"LEDGERLENS_DATABASE_URL":      "a",
		"LEDGERLENS_DATABASE_URL_FILE": "/nonexistent",
	}))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"LEDGERLENS_PUBLIC_URL", "at least 32", "not both", "set together", "LEDGERLENS_LOG_LEVEL", "LEDGERLENS_TRUSTED_PROXIES"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

func TestRequired(t *testing.T) {
	_, err := LoadFrom(lookupMap(nil))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") || !strings.Contains(err.Error(), "SECRET_KEY") || !strings.Contains(err.Error(), "PUBLIC_URL") {
		t.Fatalf("got %v", err)
	}
}

func TestParsePrefixesNone(t *testing.T) {
	p, err := ParsePrefixes("none")
	if err != nil || len(p) != 0 {
		t.Fatalf("got %v, %v", p, err)
	}
}

func contains(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}
