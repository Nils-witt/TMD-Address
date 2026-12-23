// Package config loads tmd-address's configuration from environment
// variables (and an optional .env file), the only way to configure it.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"

	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/servicebus"
)

// Config is tmd-address's configuration.
type Config struct {
	// HTTPAddr is host:port; an empty host listens on every interface.
	HTTPAddr string `env:"HTTP_ADDR" envDefault:":8080"`
	// CORSAllowedOrigins is "*" or a comma-separated list of origins.
	CORSAllowedOrigins string `env:"CORS_ALLOWED_ORIGINS" envDefault:"*"`
	// AdminGroup is the groups claim value whose members are admins: they
	// manage collectors and the API tokens of service accounts. Empty means
	// nobody.
	AdminGroup string `env:"ADMIN_GROUP"`

	// Log is LOG_LEVEL and LOG_FORMAT.
	Log        logging.Config
	Database   Database
	OIDC       OIDC
	ProxyAuth  ProxyAuth
	Logout     Logout
	Discovery  Discovery
	Collectors Collectors
	// Instance is this server's part in a stack with read-only caches.
	Instance instance.Config

	// Obsolete lists the variables of earlier versions that are still set,
	// each with what became of it. They are not read.
	Obsolete []string `env:"-"`
}

// useDatabaseURL is what became of the POSTGRES_* variables.
const useDatabaseURL = "set DATABASE_URL instead"

// obsoleteVars are variables earlier versions read, with what became of
// them. A deployment that still sets an optional one would otherwise run on
// the default without a word; for a required one, the startup error names
// them.
var obsoleteVars = map[string]string{
	"OIDC_JWKS_URL":             "the key set is always found via OpenID discovery",
	"LISTEN_ADDR":               "renamed HTTP_ADDR",
	"CORS_ALLOWED_ORIGIN":       "renamed CORS_ALLOWED_ORIGINS",
	"OIDC_ISSUER_URL":           "renamed OIDC_ISSUER",
	"OIDC_SCOPE":                "renamed OIDC_SCOPES",
	"OIDC_READONLY_ISSUER_URLS": "renamed OIDC_READONLY_ISSUERS, comma-separated",
	"COLLECTOR_ADMIN_GROUP":     "renamed ADMIN_GROUP",
	"POSTGRES_HOST":             useDatabaseURL,
	"POSTGRES_PORT":             useDatabaseURL,
	"POSTGRES_USER":             useDatabaseURL,
	"POSTGRES_PASSWORD":         useDatabaseURL,
	"POSTGRES_DB":               useDatabaseURL,
	"POSTGRES_SSLMODE":          useDatabaseURL,
}

// Database is where the data lives.
type Database struct {
	URL string `env:"DATABASE_URL,required,notEmpty"`
}

// OIDC configures the identity provider: tmd-kit's shared OIDC settings
// (the access tokens accepted as bearer tokens, and the public client the
// web UI signs in with), the scopes the UI asks for, and the audience of
// back-channel logout tokens.
type OIDC struct {
	oidcauth.Config

	// Scopes are what the web UI asks for, the full list.
	Scopes []string `env:"OIDC_SCOPES" envSeparator:" " envDefault:"openid profile email offline_access"`
	// LogoutAudience is the aud of logout tokens; empty is OIDC_CLIENT_ID.
	LogoutAudience string `env:"OIDC_LOGOUT_AUDIENCE"`
}

// Options returns the verifier's options.
func (o OIDC) Options() oidcauth.Options {
	opts := o.Config.Options()
	if o.LogoutAudience != "" {
		opts.ClientID = o.LogoutAudience
	}

	return opts
}

// ProxyAuth lets a trusted reverse proxy name a verified client, read-only.
type ProxyAuth struct {
	// Header names the client, e.g. an mTLS proxy's X-SSL-Client-DN. Empty
	// turns proxy authentication off.
	Header string `env:"PROXY_AUTH_HEADER"`
	// TrustedProxies are the addresses Header is accepted from.
	TrustedProxies Prefixes `env:"TRUSTED_PROXIES"`
}

// Logout shares OpenID Connect back-channel logouts with the other services
// over RabbitMQ. An empty AMQPURL keeps them to this server.
type Logout struct {
	AMQPURL  string `env:"AMQP_URL"`
	Exchange string `env:"AMQP_LOGOUT_EXCHANGE" envDefault:"oidc.logout"`
	Queue    string `env:"AMQP_LOGOUT_QUEUE"    envDefault:"oidc.logout.address"`
	// Retention is how long a logout is remembered: longer than the
	// provider's access tokens live.
	Retention time.Duration `env:"OIDC_LOGOUT_RETENTION" envDefault:"24h"`
}

// Discovery announces tmd-address over the message broker (AMQP_URL) and
// hands API tokens to the services in TokenClients. An empty Secret turns
// it off.
type Discovery struct {
	// Secret is shared by every service; messages not signed with it are
	// ignored.
	Secret string `env:"SERVICE_DISCOVERY_SECRET"`
	// URL is where the other services reach tmd-address.
	URL              string        `env:"SERVICE_URL"`
	TokenClients     []string      `env:"SERVICE_TOKEN_CLIENTS"     envDefault:"tiles" envSeparator:","`
	TokenTTL         time.Duration `env:"SERVICE_TOKEN_TTL"         envDefault:"168h"`
	AnnounceInterval time.Duration `env:"SERVICE_ANNOUNCE_INTERVAL" envDefault:"1m"`
}

// Collectors configures the collector runner.
type Collectors struct {
	// Dir empty is a collectors folder next to the binary, which cmd/address
	// resolves.
	Dir     string        `env:"COLLECTORS_DIR"`
	Timeout time.Duration `env:"COLLECTOR_TIMEOUT" envDefault:"10m"`
	// GeoMaxDistanceMeters bounds the nearest-house-number fallback for geo
	// objects; 0 turns it off.
	GeoMaxDistanceMeters float64 `env:"COLLECTOR_GEO_MAX_DISTANCE_M" envDefault:"100"`
	RunHistory           int     `env:"COLLECTOR_RUN_HISTORY"        envDefault:"50"`
}

// Load reads the configuration from the environment and validates it. An
// envFile that exists (".env" for local development) fills in the variables
// the environment doesn't set.
func Load(envFile string) (Config, error) {
	if envFile != "" {
		if err := godotenv.Load(envFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Config{}, fmt.Errorf("load %s: %w", envFile, err)
		}
	}

	return load(env.ToMap(os.Environ()))
}

// load reads the configuration from environ, so tests needn't touch the
// process environment.
func load(environ map[string]string) (Config, error) {
	obsolete := obsoleteIn(environ)

	c, err := env.ParseAsWithOptions[Config](env.Options{Environment: environ})
	if err != nil {
		// A required variable missing is most likely one an upgrade renamed.
		if len(obsolete) > 0 {
			return Config{}, fmt.Errorf("parse environment: %w (variables of earlier versions are set: %s)", err, strings.Join(obsolete, "; "))
		}

		return Config{}, fmt.Errorf("parse environment: %w", err)
	}

	c.normalize()
	c.Obsolete = obsolete

	if err := c.Validate(); err != nil {
		return Config{}, err
	}

	return c, nil
}

func (c *Config) normalize() {
	c.HTTPAddr = strings.TrimSpace(c.HTTPAddr)
	c.CORSAllowedOrigins = strings.TrimSpace(c.CORSAllowedOrigins)
	c.AdminGroup = strings.TrimSpace(c.AdminGroup)
	c.Database.URL = strings.TrimSpace(c.Database.URL)
	c.OIDC.Issuer = strings.TrimSpace(c.OIDC.Issuer)
	c.OIDC.ClientID = strings.TrimSpace(c.OIDC.ClientID)
	c.OIDC.Audience = strings.TrimSpace(c.OIDC.Audience)
	c.OIDC.GroupsClaim = strings.TrimSpace(c.OIDC.GroupsClaim)
	// The provider is the verifier's own issuer; tmd-kit refuses an issuer
	// given twice.
	c.OIDC.TrustedIssuers = slices.DeleteFunc(trimList(c.OIDC.TrustedIssuers), func(iss string) bool {
		return iss == c.OIDC.Issuer
	})
	c.OIDC.ReadOnlyIssuers = trimList(c.OIDC.ReadOnlyIssuers)
	c.OIDC.Scopes = trimList(c.OIDC.Scopes)
	c.OIDC.LogoutAudience = strings.TrimSpace(c.OIDC.LogoutAudience)
	c.ProxyAuth.Header = strings.TrimSpace(c.ProxyAuth.Header)
	c.Logout.AMQPURL = strings.TrimSpace(c.Logout.AMQPURL)
	c.Logout.Exchange = strings.TrimSpace(c.Logout.Exchange)
	c.Logout.Queue = strings.TrimSpace(c.Logout.Queue)
	c.Discovery.Secret = strings.TrimSpace(c.Discovery.Secret)
	c.Discovery.URL = strings.TrimSpace(c.Discovery.URL)
	c.Discovery.TokenClients = trimList(c.Discovery.TokenClients)
}

// Validate rejects a configuration the server can't start with, before it
// touches the database.
func (c *Config) Validate() error {
	// A bare port is the most likely mistake.
	if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		return fmt.Errorf("HTTP_ADDR %q must be host:port, e.g. :8080: %w", c.HTTPAddr, err)
	}

	if c.ProxyAuth.Header != "" && len(c.ProxyAuth.TrustedProxies) == 0 {
		return errors.New("PROXY_AUTH_HEADER requires TRUSTED_PROXIES: the header is only accepted from trusted proxies")
	}

	for _, validate := range []func() error{c.OIDC.validate, c.Logout.validate, c.Discovery.validate, c.Collectors.validate, c.Instance.Validate} {
		if err := validate(); err != nil {
			return err
		}
	}

	if c.Instance.ReadOnly() && c.OIDC.CacheDir == "" {
		return errors.New("INSTANCE_ROLE=cache requires OIDC_CACHE_DIR: a cache must start while the provider cannot be reached")
	}

	return nil
}

func (o OIDC) validate() error {
	if strings.ContainsAny(o.Audience, ", ") {
		return errors.New("OIDC_AUDIENCE takes a single audience")
	}

	for _, iss := range o.ReadOnlyIssuers {
		if iss == o.Issuer || slices.Contains(o.TrustedIssuers, iss) {
			return fmt.Errorf("OIDC_READONLY_ISSUERS: %s is also a full-access issuer", iss)
		}
	}

	if len(o.Scopes) == 0 {
		return errors.New("OIDC_SCOPES must not be empty")
	}

	if o.DiscoveryTimeout <= 0 {
		return fmt.Errorf("OIDC_DISCOVERY_TIMEOUT %s must be positive", o.DiscoveryTimeout)
	}

	return nil
}

func (l Logout) validate() error {
	if l.Retention <= 0 {
		return fmt.Errorf("OIDC_LOGOUT_RETENTION %s must be positive", l.Retention)
	}

	if l.AMQPURL == "" {
		return nil
	}

	if !strings.HasPrefix(l.AMQPURL, "amqp://") && !strings.HasPrefix(l.AMQPURL, "amqps://") {
		return errors.New("AMQP_URL must start with amqp:// or amqps://")
	}

	if l.Exchange == "" || l.Queue == "" {
		return errors.New("AMQP_LOGOUT_EXCHANGE and AMQP_LOGOUT_QUEUE must not be empty")
	}

	return nil
}

func (d Discovery) validate() error {
	if d.TokenTTL < time.Hour {
		return fmt.Errorf("SERVICE_TOKEN_TTL %s must be at least 1h", d.TokenTTL)
	}

	if d.AnnounceInterval < time.Second {
		return fmt.Errorf("SERVICE_ANNOUNCE_INTERVAL %s must be at least 1s", d.AnnounceInterval)
	}

	if d.Secret == "" {
		return nil
	}

	if len(d.Secret) < servicebus.MinSecretLen {
		return fmt.Errorf("SERVICE_DISCOVERY_SECRET must be at least %d bytes", servicebus.MinSecretLen)
	}

	if u, err := url.Parse(d.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("SERVICE_URL must be the http(s):// URL the other services reach tmd-address at, e.g. http://address:8080")
	}

	return nil
}

func (c Collectors) validate() error {
	if c.Timeout <= 0 {
		return fmt.Errorf("COLLECTOR_TIMEOUT %s must be positive", c.Timeout)
	}

	if c.GeoMaxDistanceMeters < 0 {
		return fmt.Errorf("COLLECTOR_GEO_MAX_DISTANCE_M %g must not be negative", c.GeoMaxDistanceMeters)
	}

	if c.RunHistory < 1 {
		return fmt.Errorf("COLLECTOR_RUN_HISTORY %d must be at least 1", c.RunHistory)
	}

	return nil
}

func obsoleteIn(environ map[string]string) []string {
	var found []string

	for old, why := range obsoleteVars {
		if _, ok := environ[old]; ok {
			found = append(found, old+" ("+why+")")
		}
	}

	slices.Sort(found)

	return found
}

// Prefixes is a list of IP addresses and CIDR subnets, separated by commas
// or white space. A bare address is a single-host subnet.
type Prefixes []netip.Prefix

// UnmarshalText implements encoding.TextUnmarshaler.
func (p *Prefixes) UnmarshalText(text []byte) error {
	var prefixes Prefixes

	for _, v := range splitList(string(text)) {
		prefix, err := netip.ParsePrefix(v)
		if err != nil {
			addr, aerr := netip.ParseAddr(v)
			if aerr != nil {
				return fmt.Errorf("%q is neither an IP address nor a CIDR", v)
			}

			addr = addr.Unmap()
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}

		prefixes = append(prefixes, prefix.Masked())
	}

	*p = prefixes

	return nil
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

func trimList(items []string) []string {
	var out []string

	for _, it := range items {
		if it = strings.TrimSpace(it); it != "" {
			out = append(out, it)
		}
	}

	return out
}
