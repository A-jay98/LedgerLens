// Package config reads the bootstrap configuration from the environment.
// Everything else is a runtime setting (added with the settings registry).
package config

import "os"

// Config is the process-level configuration.
type Config struct {
	// Listen is the address the HTTP server binds, e.g. ":8087".
	Listen string
}

// Load reads LEDGERLENS_* variables.
func Load() (Config, error) {
	return Config{Listen: env("LEDGERLENS_LISTEN", ":8087")}, nil
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
