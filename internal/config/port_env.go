package config

import (
	"os"
	"strconv"
	"strings"
)

// PortEnvKey is the environment variable that overrides the configured server port.
// It exists so hosted platforms that inject a dynamic port (for example Render's
// $PORT, or PORT=10000) work without rewriting the YAML/DB config. The server
// always binds all interfaces unless server.host restricts it.
const PortEnvKey = "PORT"

// ApplyPortEnvOverride applies the PORT environment variable on top of cfg.
//
// Precedence: a valid, non-empty PORT (integer 1..65535) wins over server.port.
// An unset, empty, or invalid PORT leaves cfg unchanged so existing behavior is
// preserved. Apply this after configuration is loaded and again on every reload
// so the listen address and derived callbacks (e.g. management OAuth forwarders)
// always agree with the actual bound port. It never touches any other setting.
func ApplyPortEnvOverride(cfg *Config) {
	if cfg == nil {
		return
	}
	raw, ok := os.LookupEnv(PortEnvKey)
	if !ok {
		return
	}
	value := strings.TrimSpace(raw)
	if value == "" {
		return
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return
	}
	cfg.Port = port
}

// EffectivePort returns the port the server should bind to after applying the
// PORT environment override. A non-positive cfgPort falls back to fallback.
func EffectivePort(cfgPort int, fallback int) int {
	if raw, ok := os.LookupEnv(PortEnvKey); ok {
		if value := strings.TrimSpace(raw); value != "" {
			if port, err := strconv.Atoi(value); err == nil && port >= 1 && port <= 65535 {
				return port
			}
		}
	}
	if cfgPort > 0 {
		return cfgPort
	}
	return fallback
}
