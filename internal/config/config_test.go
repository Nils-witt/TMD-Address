package config

import (
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"nilswitt.dev/tmd-kit/logging"
)

// testSecret is just long enough for service discovery.
var testSecret = strings.Repeat("s", 32)

const (
	keyDiscoverySecret = "SERVICE_DISCOVERY_SECRET"
	keyServiceURL      = "SERVICE_URL"
	keyReadOnly        = "OIDC_READONLY_ISSUERS"
	keyTrustedProxies  = "TRUSTED_PROXIES"
	keyClientID        = "OIDC_CLIENT_ID"
	testIssuer         = "https://idp.example.com/application/o/address/"
	spaIssuer          = "https://idp.example.com/application/o/spa/"
	testAudience       = "address-serv"
	testUIClient       = "address-ui"
	envAudience        = "OIDC_AUDIENCE"
)

// minimal is the smallest environment the server starts with.
func minimal() map[string]string {
	return map[string]string{
		"OIDC_ISSUER":    testIssuer,
		"OIDC_CLIENT_ID": testUIClient,
		envAudience:      testAudience,
		"DATABASE_URL":   "postgres://app@db/app",
	}
}

func with(overrides map[string]string) map[string]string {
	environ := minimal()
	maps.Copy(environ, overrides)

	return environ
}

func without(key string) map[string]string {
	environ := minimal()
	delete(environ, key)

	return environ
}

func TestLoadDefaults(t *testing.T) {
	t.Parallel()

	c, err := load(minimal())
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	checks := []struct {
		name      string
		got, want any
	}{
		{"HTTPAddr", c.HTTPAddr, ":8080"},
		{"CORSAllowedOrigins", c.CORSAllowedOrigins, "*"},
		{"AdminGroup", c.AdminGroup, ""},
		{"Log", c.Log, logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}},
		{"Database.URL", c.Database.URL, "postgres://app@db/app"},
		{"GroupsClaim", c.OIDC.GroupsClaim, "groups"},
		{"DiscoveryTimeout", c.OIDC.DiscoveryTimeout, 15 * time.Second},
		{"Logout.Queue", c.Logout.Queue, "oidc.logout.address"},
		{"Logout.Retention", c.Logout.Retention, 48 * time.Hour},
		{"TokenTTL", c.Discovery.TokenTTL, 168 * time.Hour},
		{"AnnounceInterval", c.Discovery.AnnounceInterval, time.Minute},
		{"Collectors.Timeout", c.Collectors.Timeout, 10 * time.Minute},
		{"GeoMaxDistanceMeters", c.Collectors.GeoMaxDistanceMeters, 100.0},
		{"RunHistory", c.Collectors.RunHistory, 50},
	}

	for _, ch := range checks {
		if ch.got != ch.want {
			t.Errorf("%s = %v, want %v", ch.name, ch.got, ch.want)
		}
	}

	if !slices.Equal(c.Discovery.TokenClients, []string{"tiles"}) {
		t.Errorf("TokenClients = %q, want [tiles]", c.Discovery.TokenClients)
	}

	if !slices.Equal(c.OIDC.Scopes, []string{"openid", "profile", "email", "offline_access"}) {
		t.Errorf("Scopes = %q, want openid profile email offline_access", c.OIDC.Scopes)
	}

	if len(c.Obsolete) != 0 {
		t.Errorf("Obsolete = %q, want none", c.Obsolete)
	}
}

func TestLoadRejects(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		environ map[string]string
		// want is part of the error, naming the variable at fault.
		want string
	}{
		{"no issuer", without("OIDC_ISSUER"), "OIDC_ISSUER"},
		{"no client", without(keyClientID), keyClientID},
		{"no database", without("DATABASE_URL"), "DATABASE_URL"},
		{"renamed required variable", with(map[string]string{"OIDC_ISSUER": "", "OIDC_ISSUER_URL": testIssuer}), "OIDC_ISSUER_URL (renamed OIDC_ISSUER)"},
		{"database parts", with(map[string]string{"DATABASE_URL": "", "POSTGRES_HOST": "db"}), "POSTGRES_HOST (set DATABASE_URL instead)"},
		{"two audiences", with(map[string]string{envAudience: "a,b"}), envAudience},
		{"no scopes", with(map[string]string{"OIDC_SCOPES": " "}), "OIDC_SCOPES"},
		{"zero discovery timeout", with(map[string]string{"OIDC_DISCOVERY_TIMEOUT": "0s"}), "OIDC_DISCOVERY_TIMEOUT"},
		{"trusted issuer read-only too", with(map[string]string{"OIDC_TRUSTED_ISSUERS": spaIssuer, keyReadOnly: spaIssuer}), keyReadOnly},
		{"logouts forgotten before the tokens expire", with(map[string]string{"OIDC_LOGOUT_RETENTION": "24h"}), "OIDC_LOGOUT_RETENTION 24h"},
		{"bare port", with(map[string]string{"HTTP_ADDR": "8080"}), "HTTP_ADDR"},
		{"bad log level", with(map[string]string{"LOG_LEVEL": "loud"}), `"Level"`},
		{"bad log format", with(map[string]string{"LOG_FORMAT": "xml"}), "Format"},
		{"read-only issuer is the issuer", with(map[string]string{keyReadOnly: testIssuer}), keyReadOnly},
		{"proxy header without proxies", with(map[string]string{"PROXY_AUTH_HEADER": "X-SSL-Client-CN"}), "TRUSTED_PROXIES"},
		{"unknown certificate match", with(map[string]string{"PROXY_AUTH_MATCH": "mail"}), "PROXY_AUTH_MATCH"},
		{"bad proxy", with(map[string]string{keyTrustedProxies: "proxy.example"}), "proxy.example"},
		{"zero retention", with(map[string]string{"OIDC_LOGOUT_RETENTION": "0s"}), "OIDC_LOGOUT_RETENTION"},
		{"bad AMQP URL", with(map[string]string{"AMQP_URL": "http://broker"}), "AMQP_URL"},
		{"empty queue", with(map[string]string{"AMQP_URL": "amqp://broker", "AMQP_LOGOUT_QUEUE": " "}), "AMQP_LOGOUT_QUEUE"},
		{"short token TTL", with(map[string]string{"SERVICE_TOKEN_TTL": "5m"}), "SERVICE_TOKEN_TTL"},
		{"fast announcements", with(map[string]string{"SERVICE_ANNOUNCE_INTERVAL": "10ms"}), "SERVICE_ANNOUNCE_INTERVAL"},
		{"short secret", with(map[string]string{keyDiscoverySecret: "short", keyServiceURL: "http://address:8080"}), keyDiscoverySecret},
		{"secret without URL", with(map[string]string{keyDiscoverySecret: testSecret}), keyServiceURL},
		{"URL without scheme", with(map[string]string{keyDiscoverySecret: testSecret, keyServiceURL: "address:8080"}), keyServiceURL},
		{"zero collector timeout", with(map[string]string{"COLLECTOR_TIMEOUT": "0s"}), "COLLECTOR_TIMEOUT"},
		{"negative distance", with(map[string]string{"COLLECTOR_GEO_MAX_DISTANCE_M": "-1"}), "COLLECTOR_GEO_MAX_DISTANCE_M"},
		{"no run history", with(map[string]string{"COLLECTOR_RUN_HISTORY": "0"}), "COLLECTOR_RUN_HISTORY"},
		{"not a number", with(map[string]string{"COLLECTOR_RUN_HISTORY": "many"}), "RunHistory"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := load(tt.environ)
			if err == nil {
				t.Fatal("load succeeded, want an error")
			}

			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q doesn't mention %s", err, tt.want)
			}
		})
	}
}

func TestOIDCOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		environ      map[string]string
		wantAudience string
		wantClientID string
		wantReaders  []string
		wantTrusted  []string
	}{
		{name: "defaults", wantAudience: testAudience, wantClientID: testUIClient},
		{
			name:         "the audience defaults to the client",
			environ:      map[string]string{envAudience: ""},
			wantAudience: testUIClient,
			wantClientID: testUIClient,
		},
		{
			name:         "OIDC_LOGOUT_AUDIENCE wins",
			environ:      map[string]string{"OIDC_LOGOUT_AUDIENCE": "other"},
			wantAudience: testAudience,
			wantClientID: "other",
		},
		{
			name: "issuer lists, comma-separated and trimmed",
			environ: map[string]string{
				keyReadOnly:            spaIssuer + ", https://b.example/,",
				"OIDC_TRUSTED_ISSUERS": testIssuer + ", https://c.example/",
			},
			wantAudience: testAudience,
			wantClientID: testUIClient,
			wantReaders:  []string{spaIssuer, "https://b.example/"},
			wantTrusted:  []string{"https://c.example/"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			c, err := load(with(tt.environ))
			if err != nil {
				t.Fatalf("load: %v", err)
			}

			opts := c.OIDC.Options()
			if opts.Issuer != testIssuer || opts.Audience != tt.wantAudience {
				t.Errorf("issuer %q, audience %q, want audience %q", opts.Issuer, opts.Audience, tt.wantAudience)
			}

			if opts.ClientID != tt.wantClientID {
				t.Errorf("ClientID = %q, want %q", opts.ClientID, tt.wantClientID)
			}

			if !slices.Equal(opts.ReadOnlyIssuers, tt.wantReaders) {
				t.Errorf("ReadOnlyIssuers = %q, want %q", opts.ReadOnlyIssuers, tt.wantReaders)
			}

			if !slices.Equal(opts.TrustedIssuers, tt.wantTrusted) {
				t.Errorf("TrustedIssuers = %q, want %q", opts.TrustedIssuers, tt.wantTrusted)
			}
		})
	}
}

func TestLoadParses(t *testing.T) {
	t.Parallel()

	c, err := load(with(map[string]string{ //nolint:gosec // G101: made-up test settings, not credentials.
		"LOG_LEVEL":             "debug",
		"LOG_FORMAT":            "text",
		keyTrustedProxies:       "10.0.0.5, 192.168.1.0/16 ::ffff:10.0.0.6",
		"PROXY_AUTH_HEADER":     " X-SSL-Client-CN ",
		keyDiscoverySecret:      testSecret,
		keyServiceURL:           "http://address:8080",
		"SERVICE_TOKEN_CLIENTS": "tiles, units,",
		"OIDC_JWKS_URL":         "https://idp.example.com/jwks",
		"LISTEN_ADDR":           ":9000",
		"OIDC_SCOPES":           "openid  offline_access",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if !slices.Equal(c.OIDC.Scopes, []string{"openid", "offline_access"}) {
		t.Errorf("Scopes = %q", c.OIDC.Scopes)
	}

	if c.Log != (logging.Config{Level: slog.LevelDebug, Format: logging.FormatText}) {
		t.Errorf("Log = %+v", c.Log)
	}

	wantProxies := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.5/32"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("10.0.0.6/32"),
	}
	if !slices.Equal(c.ProxyAuth.TrustedProxies, wantProxies) {
		t.Errorf("TrustedProxies = %v, want %v", c.ProxyAuth.TrustedProxies, wantProxies)
	}

	if c.ProxyAuth.Header != "X-SSL-Client-CN" {
		t.Errorf("Header = %q", c.ProxyAuth.Header)
	}

	if !slices.Equal(c.Discovery.TokenClients, []string{"tiles", "units"}) {
		t.Errorf("TokenClients = %q", c.Discovery.TokenClients)
	}

	if want := []string{"LISTEN_ADDR (renamed HTTP_ADDR)", "OIDC_JWKS_URL (the key set is always found via OpenID discovery)"}; !slices.Equal(c.Obsolete, want) {
		t.Errorf("Obsolete = %q, want %q", c.Obsolete, want)
	}

	if c.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, LISTEN_ADDR must not be read", c.HTTPAddr)
	}
}

func TestLoad_CacheNeedsACacheDir(t *testing.T) {
	t.Parallel()

	environ := minimal()
	maps.Copy(environ, map[string]string{
		"INSTANCE_ROLE": "cache", "INSTANCE_KEYS_DIR": "/keys", "INSTANCE_API_URL": "http://api:8080",
		"CLOUD_URL": "https://address.example.com", "CLOUD_SERVER_ID": "0190a3f0-0000-7000-8000-000000000000", "CLOUD_PUBLIC_KEY_FILE": "/cloud.pem",
	})

	if _, err := load(environ); err == nil || !strings.Contains(err.Error(), "OIDC_CACHE_DIR") {
		t.Errorf("load without OIDC_CACHE_DIR: %v", err)
	}

	environ["OIDC_CACHE_DIR"] = "/data/oidc"

	if c, err := load(environ); err != nil || !c.Instance.ReadOnly() {
		t.Errorf("load: %+v, %v", c.Instance, err)
	}
}
