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
	keyReadOnly        = "OIDC_READONLY_ISSUER_URLS"
	keyTrustedProxies  = "TRUSTED_PROXIES"
	keyClientID        = "OIDC_CLIENT_ID"
	testIssuer         = "https://idp.example.com/application/o/address/"
	spaIssuer          = "https://idp.example.com/application/o/spa/"
	testAudience       = "address-serv"
	testUIClient       = "address-ui"
)

// minimal is the smallest environment the server starts with.
func minimal() map[string]string {
	return map[string]string{
		"OIDC_ISSUER_URL": testIssuer,
		"OIDC_AUDIENCE":   testAudience,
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
		{"ListenAddr", c.ListenAddr, ":8080"},
		{"CORSAllowedOrigin", c.CORSAllowedOrigin, "*"},
		{"Log", c.Log, logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}},
		{"DSN", c.Database.DSN(), "postgres://address_serv:address_serv@localhost:5432/address_serv?sslmode=disable"},
		{"Scope", c.OIDC.Scope, "openid profile email"},
		{"UIClientID", c.OIDC.UIClientID(), testAudience},
		{"Logout.Queue", c.Logout.Queue, "oidc.logout.address"},
		{"Logout.Retention", c.Logout.Retention, 24 * time.Hour},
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
		{"no issuer", without("OIDC_ISSUER_URL"), "OIDC_ISSUER_URL"},
		{"no audience", without("OIDC_AUDIENCE"), "OIDC_AUDIENCE"},
		{"bare port", with(map[string]string{"LISTEN_ADDR": "8080"}), "LISTEN_ADDR"},
		{"bad log level", with(map[string]string{"LOG_LEVEL": "loud"}), `"Level"`},
		{"bad log format", with(map[string]string{"LOG_FORMAT": "xml"}), "Format"},
		{"read-only issuer is the issuer", with(map[string]string{keyReadOnly: testIssuer}), keyReadOnly},
		{"proxy header without proxies", with(map[string]string{"PROXY_AUTH_HEADER": "X-SSL-Client-DN"}), "TRUSTED_PROXIES"},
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
		wantClientID string
		wantUI       string
		wantReaders  []string
	}{
		{name: "everything is the audience", wantClientID: testAudience, wantUI: testAudience},
		{
			name:         "logout tokens go to the UI's client",
			environ:      map[string]string{keyClientID: testUIClient},
			wantClientID: testUIClient,
			wantUI:       testUIClient,
		},
		{
			name:         "OIDC_LOGOUT_AUDIENCE wins",
			environ:      map[string]string{keyClientID: testUIClient, "OIDC_LOGOUT_AUDIENCE": "other"},
			wantClientID: "other",
			wantUI:       testUIClient,
		},
		{
			name:         "read-only issuers, comma or space separated",
			environ:      map[string]string{keyReadOnly: spaIssuer + ", https://b.example/ https://c.example/"},
			wantClientID: testAudience,
			wantUI:       testAudience,
			wantReaders:  []string{spaIssuer, "https://b.example/", "https://c.example/"},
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
			if opts.Issuer != testIssuer || opts.Audience != testAudience {
				t.Errorf("issuer %q, audience %q", opts.Issuer, opts.Audience)
			}

			if opts.ClientID != tt.wantClientID {
				t.Errorf("ClientID = %q, want %q", opts.ClientID, tt.wantClientID)
			}

			if got := c.OIDC.UIClientID(); got != tt.wantUI {
				t.Errorf("UIClientID = %q, want %q", got, tt.wantUI)
			}

			if !slices.Equal(opts.ReadOnlyIssuers, tt.wantReaders) {
				t.Errorf("ReadOnlyIssuers = %q, want %q", opts.ReadOnlyIssuers, tt.wantReaders)
			}
		})
	}
}

func TestLoadParses(t *testing.T) {
	t.Parallel()

	c, err := load(with(map[string]string{ //nolint:gosec // G101: made-up test settings, not credentials.
		"DATABASE_URL":          "postgres://app@db/app",
		"LOG_LEVEL":             "debug",
		"LOG_FORMAT":            "text",
		keyTrustedProxies:       "10.0.0.5, 192.168.1.0/16 ::ffff:10.0.0.6",
		"PROXY_AUTH_HEADER":     " X-SSL-Client-DN ",
		keyDiscoverySecret:      testSecret,
		keyServiceURL:           "http://address:8080",
		"SERVICE_TOKEN_CLIENTS": "tiles, units,",
		"OIDC_JWKS_URL":         "https://idp.example.com/jwks",
	}))
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if got := c.Database.DSN(); got != "postgres://app@db/app" {
		t.Errorf("DSN = %q, DATABASE_URL should win", got)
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

	if c.ProxyAuth.Header != "X-SSL-Client-DN" {
		t.Errorf("Header = %q", c.ProxyAuth.Header)
	}

	if !slices.Equal(c.Discovery.TokenClients, []string{"tiles", "units"}) {
		t.Errorf("TokenClients = %q", c.Discovery.TokenClients)
	}

	if len(c.Obsolete) != 1 || !strings.HasPrefix(c.Obsolete[0], "OIDC_JWKS_URL ") {
		t.Errorf("Obsolete = %q, want OIDC_JWKS_URL", c.Obsolete)
	}
}

func TestDSNEscapes(t *testing.T) {
	t.Parallel()

	d := Database{Host: "db", Port: "5432", User: "app", Password: "p@ss/word", Name: "app", SSLMode: "require"}
	//nolint:gosec // G101: a made-up test password.
	if got, want := d.DSN(), "postgres://app:p%40ss%2Fword@db:5432/app?sslmode=require"; got != want {
		t.Errorf("DSN = %q, want %q", got, want)
	}
}
