package main

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/caarlos0/env/v11"

	"nilswitt.dev/tmd-address/internal/config"
)

// secretVisibleChars is how many trailing characters of a secret the startup
// log shows: enough to tell which secret is configured, not enough to use it.
const secretVisibleChars = 5

// configEntry is one environment variable as the startup log shows it.
type configEntry struct {
	key string
	// def describes the value used when key is unset.
	def string
	// mask hides the value, or the secret inside it, before logging.
	mask func(string) string
}

// configMasks hide the secrets among the variables.
var configMasks = map[string]func(string) string{
	"DATABASE_URL":             maskDSN,
	"POSTGRES_PASSWORD":        maskSecret,
	"AMQP_URL":                 maskDSN,
	"SERVICE_DISCOVERY_SECRET": maskSecret,
}

// configFallbacks describe what an unset variable without a fixed default
// stands for.
var configFallbacks = map[string]string{
	"DATABASE_URL":             "built from POSTGRES_*",
	"OIDC_CLIENT_ID":           "OIDC_AUDIENCE",
	"OIDC_LOGOUT_AUDIENCE":     "OIDC_CLIENT_ID",
	"AMQP_URL":                 "back-channel logouts not shared",
	"SERVICE_DISCOVERY_SECRET": "service discovery off",
	"COLLECTORS_DIR":           "collectors folder next to the binary",
}

// configEntries lists every environment variable the server reads, in the
// order of config.Config, and TZ.
func configEntries() ([]configEntry, error) {
	params, err := env.GetFieldParams(&config.Config{})
	if err != nil {
		return nil, fmt.Errorf("list the configuration: %w", err)
	}

	entries := make([]configEntry, 0, len(params)+1)

	for _, p := range params {
		e := configEntry{key: p.Key, def: configFallbacks[p.Key], mask: configMasks[p.Key]}

		if p.HasDefaultValue {
			e.def = p.DefaultValue
			if e.mask != nil {
				e.def = e.mask(e.def)
			}
		}

		entries = append(entries, e)
	}

	return append(entries, configEntry{key: "TZ", def: "system time zone"}), nil
}

// logConfig logs each setting once at startup, so a misconfigured deployment
// shows what it runs with. Secrets are masked.
func logConfig() {
	entries, err := configEntries()
	if err != nil {
		slog.Warn("startup config log skipped", "error", err)
		return
	}

	for _, e := range entries {
		slog.Info("config", "setting", formatConfigEntry(e, os.Getenv(e.key)))
	}
}

// formatConfigEntry renders one setting given its raw value.
func formatConfigEntry(e configEntry, value string) string {
	if value == "" {
		if e.def == "" {
			return e.key + " unset"
		}

		return e.key + " unset (default: " + e.def + ")"
	}

	if e.mask != nil {
		value = e.mask(value)
	}

	// Quoted, so a value holding a newline can't forge further log lines.
	return e.key + "=" + strconv.Quote(value)
}

// maskSecret keeps the last secretVisibleChars characters of s. A secret
// that short or shorter would be shown whole, so it is hidden entirely.
func maskSecret(s string) string {
	r := []rune(s)
	if len(r) <= 2*secretVisibleChars {
		return strings.Repeat("*", secretVisibleChars)
	}

	return strings.Repeat("*", secretVisibleChars) + string(r[len(r)-secretVisibleChars:])
}

// maskDSN masks the password in a postgres:// URL and keeps the rest
// readable. Anything it can't parse as such a URL, such as a key=value DSN,
// is masked as a whole, as it may hold a password anywhere.
func maskDSN(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return maskSecret(dsn)
	}

	if pw, ok := u.User.Password(); ok {
		u.User = url.UserPassword(u.User.Username(), maskSecret(pw))
	}

	if q := u.Query(); q.Has("password") {
		q.Set("password", maskSecret(q.Get("password")))
		u.RawQuery = q.Encode()
	}

	return u.String()
}
