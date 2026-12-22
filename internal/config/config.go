// Package config reads the bootstrap settings: the few things the process
// needs before it can reach its database, or that must never live in it.
// Everything else is a runtime setting stored in the database and edited in
// the admin panel (see internal/settings).
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// MinSecretKeyBytes is the least key material accepted for the secret key.
// The value is fed through HKDF, so any encoding (raw, base64, hex) works.
const MinSecretKeyBytes = 32

// DefaultTrustedProxies are the peers whose X-Forwarded-* headers are
// believed when LEDGERLENS_TRUSTED_PROXIES is unset: loopback (host nginx
// reaching the published port) and the Docker bridge ranges.
const DefaultTrustedProxies = "127.0.0.0/8,::1/128,172.16.0.0/12"

// Config is the bootstrap configuration, from LEDGERLENS_* environment variables.
type Config struct {
	// DatabaseURL is a libpq connection string or URL. Required.
	DatabaseURL string
	// Listen is the TCP address to bind. Default ":8087".
	Listen string
	// PublicURL is the origin users reach the app at, e.g.
	// https://ledgerlens.example.com. CSRF checks and OIDC redirects are bound to it.
	PublicURL *url.URL
	// SecretKey encrypts secret runtime settings and blobs at rest. Required.
	SecretKey []byte
	// OIDC is the Pocket ID client. Optional until sign-in ships; all or none.
	OIDCIssuer       string
	OIDCClientID     string
	OIDCClientSecret string
	// LogLevel is the level used until the runtime setting log.level loads.
	LogLevel slog.Level
	// TrustedProxies are the networks whose X-Forwarded-For is believed.
	TrustedProxies []netip.Prefix
	// DataDir holds persistent files; blobs live under it. Default /data in
	// the image, ".data" for development (set LEDGERLENS_DATA_DIR).
	DataDir string
}

// BlobDir is where encrypted uploads are stored.
func (c Config) BlobDir() string { return filepath.Join(c.DataDir, "blobs") }

// Load reads the configuration from the process environment.
func Load() (Config, error) { return LoadFrom(os.LookupEnv) }

// LoadFrom reads the configuration through lookup (os.LookupEnv in
// production). It reports every problem at once, so a misconfigured
// deployment is fixed in one round.
func LoadFrom(lookup func(string) (string, bool)) (Config, error) {
	env := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}
	var errs []error
	cfg := Config{
		Listen:  env("LEDGERLENS_LISTEN"),
		DataDir: env("LEDGERLENS_DATA_DIR"),
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8087"
	}
	if cfg.DataDir == "" {
		cfg.DataDir = ".data"
	}

	dbURL, err := secret(lookup, "LEDGERLENS_DATABASE_URL")
	switch {
	case err != nil:
		errs = append(errs, err)
	case len(dbURL) == 0:
		errs = append(errs, errors.New("LEDGERLENS_DATABASE_URL (or _FILE) is required"))
	}
	cfg.DatabaseURL = string(dbURL)

	switch publicURL := env("LEDGERLENS_PUBLIC_URL"); publicURL {
	case "":
		errs = append(errs, errors.New("LEDGERLENS_PUBLIC_URL is required (e.g. https://ledgerlens.example.com)"))
	default:
		u, err := parseOrigin(publicURL)
		if err != nil {
			errs = append(errs, fmt.Errorf("LEDGERLENS_PUBLIC_URL: %w", err))
		}
		cfg.PublicURL = u
	}

	key, err := secret(lookup, "LEDGERLENS_SECRET_KEY")
	switch {
	case err != nil:
		errs = append(errs, err)
	case len(key) == 0:
		errs = append(errs, errors.New("LEDGERLENS_SECRET_KEY_FILE is required (e.g. `head -c 32 /dev/urandom | base64 > key`)"))
	case len(key) < MinSecretKeyBytes:
		errs = append(errs, fmt.Errorf("LEDGERLENS_SECRET_KEY_FILE: %d bytes of key material, want at least %d", len(key), MinSecretKeyBytes))
	}
	cfg.SecretKey = key

	cfg.OIDCIssuer = env("LEDGERLENS_OIDC_ISSUER")
	cfg.OIDCClientID = env("LEDGERLENS_OIDC_CLIENT_ID")
	oidcSecret, err := secret(lookup, "LEDGERLENS_OIDC_CLIENT_SECRET")
	if err != nil {
		errs = append(errs, err)
	}
	cfg.OIDCClientSecret = string(oidcSecret)
	if set := countSet(cfg.OIDCIssuer, cfg.OIDCClientID, cfg.OIDCClientSecret); set != 0 && set != 3 {
		errs = append(errs, errors.New("LEDGERLENS_OIDC_ISSUER, LEDGERLENS_OIDC_CLIENT_ID and LEDGERLENS_OIDC_CLIENT_SECRET_FILE must be set together"))
	} else if cfg.OIDCIssuer != "" {
		if u, err := url.Parse(cfg.OIDCIssuer); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			errs = append(errs, fmt.Errorf("LEDGERLENS_OIDC_ISSUER: %q is not an absolute http(s) URL", cfg.OIDCIssuer))
		}
	}

	if lvl := env("LEDGERLENS_LOG_LEVEL"); lvl != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(lvl)); err != nil {
			errs = append(errs, fmt.Errorf("LEDGERLENS_LOG_LEVEL: %q is not debug, info, warn or error", lvl))
		}
	}

	proxies := env("LEDGERLENS_TRUSTED_PROXIES")
	if proxies == "" {
		proxies = DefaultTrustedProxies
	}
	if cfg.TrustedProxies, err = ParsePrefixes(proxies); err != nil {
		errs = append(errs, fmt.Errorf("LEDGERLENS_TRUSTED_PROXIES: %w", err))
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return cfg, nil
}

// LoadMigrate reads only what `ledgerlens migrate` needs (the database URL),
// so the one-shot migrate container needs no other secrets.
func LoadMigrate() (Config, error) { return loadMigrateFrom(os.LookupEnv) }

func loadMigrateFrom(lookup func(string) (string, bool)) (Config, error) {
	dbURL, err := secret(lookup, "LEDGERLENS_DATABASE_URL")
	if err == nil && len(dbURL) == 0 {
		err = errors.New("LEDGERLENS_DATABASE_URL (or _FILE) is required")
	}
	if err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	return Config{DatabaseURL: string(dbURL)}, nil
}

// ParsePrefixes parses a comma-separated list of CIDRs or bare addresses.
// "none" (or an empty list) trusts no peer.
func ParsePrefixes(list string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(list, ",") {
		item = strings.TrimSpace(item)
		if item == "" || item == "none" {
			continue
		}
		if p, err := netip.ParsePrefix(item); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("%q is not a CIDR or IP address", item)
		}
		out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
	}
	return out, nil
}

func countSet(vals ...string) int {
	n := 0
	for _, v := range vals {
		if v != "" {
			n++
		}
	}
	return n
}

// parseOrigin accepts an absolute http(s) URL with no path beyond "/".
func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("%q is not an absolute http(s) URL", raw)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("%q must be an origin (scheme://host[:port]) without path, query or credentials", raw)
	}
	host := strings.ToLower(u.Host)
	// Browsers omit the default port from Origin; so must we.
	if p := u.Port(); (u.Scheme == "https" && p == "443") || (u.Scheme == "http" && p == "80") {
		host = strings.ToLower(u.Hostname())
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	return &url.URL{Scheme: u.Scheme, Host: host}, nil
}

// secret reads NAME_FILE (a Compose secret path), or NAME itself for
// development. Setting both is an error, so there is never doubt about
// which value is live.
func secret(lookup func(string) (string, bool), name string) ([]byte, error) {
	direct, hasDirect := lookup(name)
	path, hasFile := lookup(name + "_FILE")
	hasDirect = hasDirect && direct != ""
	hasFile = hasFile && path != ""
	switch {
	case hasDirect && hasFile:
		return nil, fmt.Errorf("set %s or %s_FILE, not both", name, name)
	case hasFile:
		b, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return nil, fmt.Errorf("%s_FILE: %w", name, err)
		}
		return []byte(strings.TrimSpace(string(b))), nil
	case hasDirect:
		return []byte(strings.TrimSpace(direct)), nil
	default:
		return nil, nil
	}
}
