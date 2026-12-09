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

	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/servicebus"
)

// Config is tmd-address's configuration.
type Config struct {
	// ListenAddr is host:port; an empty host listens on every interface.
	ListenAddr string `env:"LISTEN_ADDR" envDefault:":8080"`
	// CORSAllowedOrigin is "*" or a comma-separated list of origins.
	CORSAllowedOrigin string `env:"CORS_ALLOWED_ORIGIN" envDefault:"*"`

	// Log is LOG_LEVEL and LOG_FORMAT.
	Log        logging.Config
	Database   Database
	OIDC       OIDC
	ProxyAuth  ProxyAuth
	Logout     Logout
	Discovery  Discovery
	Collectors Collectors

	// Obsolete lists the variables of earlier versions that are still set,
	// each with what became of it. They are not read.
	Obsolete []string `env:"-"`
}

// obsoleteVars are variables earlier versions read. Each is optional, so a
// deployment that still sets one would otherwise not notice it is ignored.
var obsoleteVars = map[string]string{
	"OIDC_JWKS_URL": "the key set is always found via OpenID discovery",
}

// Database is where the data lives: DATABASE_URL, or a URL built from the
// POSTGRES_* parts when it is unset.
type Database struct {
	URL      string `env:"DATABASE_URL"`
	Host     string `env:"POSTGRES_HOST"     envDefault:"localhost"`
	Port     string `env:"POSTGRES_PORT"     envDefault:"5432"`
	User     string `env:"POSTGRES_USER"     envDefault:"address_serv"`
	Password string `env:"POSTGRES_PASSWORD" envDefault:"address_serv"`
	Name     string `env:"POSTGRES_DB"       envDefault:"address_serv"`
	SSLMode  string `env:"POSTGRES_SSLMODE"  envDefault:"disable"`
}

// DSN returns the connection string.
func (d Database) DSN() string {
	if d.URL != "" {
		return d.URL
	}

	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(d.User, d.Password),
		Host:     net.JoinHostPort(d.Host, d.Port),
		Path:     "/" + d.Name,
		RawQuery: url.Values{"sslmode": {d.SSLMode}}.Encode(),
	}

	return u.String()
}

// OIDC configures the identity provider: the access tokens accepted as
// bearer tokens, the public client the web UI signs in with, and the
// back-channel logout tokens.
type OIDC struct {
	// Issuer's access tokens may write.
	Issuer   string `env:"OIDC_ISSUER_URL,required,notEmpty"`
	Audience string `env:"OIDC_AUDIENCE,required,notEmpty"`
	// ReadOnlyIssuers' tokens, of any audience, may only look addresses up.
	ReadOnlyIssuers List `env:"OIDC_READONLY_ISSUER_URLS"`
	// ClientID is the web UI's public client; empty is Audience, which fits
	// providers that put a public client's own ID in the audience.
	ClientID string `env:"OIDC_CLIENT_ID"`
	Scope    string `env:"OIDC_SCOPE" envDefault:"openid profile email"`
	// LogoutAudience is the aud of logout tokens; empty is the UI's client.
	LogoutAudience string `env:"OIDC_LOGOUT_AUDIENCE"`
}

// UIClientID is the client the web UI signs in with.
func (o OIDC) UIClientID() string {
	if o.ClientID != "" {
		return o.ClientID
	}

	return o.Audience
}

// Options returns the verifier's options. Logout tokens are issued to the
// client, like the UI's tokens.
func (o OIDC) Options() oidcauth.Options {
	clientID := o.LogoutAudience
	if clientID == "" {
		clientID = o.UIClientID()
	}

	return oidcauth.Options{
		Issuer:          o.Issuer,
		Audience:        o.Audience,
		ClientID:        clientID,
		ReadOnlyIssuers: o.ReadOnlyIssuers,
	}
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
	Dir string `env:"COLLECTORS_DIR"`
	// AdminGroup is the groups claim value whose members manage collectors
	// and the API tokens of service accounts; empty means nobody.
	AdminGroup string        `env:"COLLECTOR_ADMIN_GROUP"`
	Timeout    time.Duration `env:"COLLECTOR_TIMEOUT"    envDefault:"10m"`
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
	c, err := env.ParseAsWithOptions[Config](env.Options{Environment: environ})
	if err != nil {
		return Config{}, fmt.Errorf("parse environment: %w", err)
	}

	c.normalize()
	c.Obsolete = obsoleteIn(environ)

	if err := c.Validate(); err != nil {
		return Config{}, err
	}

	return c, nil
}

func (c *Config) normalize() {
	c.ListenAddr = strings.TrimSpace(c.ListenAddr)
	c.CORSAllowedOrigin = strings.TrimSpace(c.CORSAllowedOrigin)
	c.OIDC.Issuer = strings.TrimSpace(c.OIDC.Issuer)
	c.OIDC.Audience = strings.TrimSpace(c.OIDC.Audience)
	c.OIDC.ClientID = strings.TrimSpace(c.OIDC.ClientID)
	c.OIDC.LogoutAudience = strings.TrimSpace(c.OIDC.LogoutAudience)
	c.ProxyAuth.Header = strings.TrimSpace(c.ProxyAuth.Header)
	c.Logout.AMQPURL = strings.TrimSpace(c.Logout.AMQPURL)
	c.Logout.Exchange = strings.TrimSpace(c.Logout.Exchange)
	c.Logout.Queue = strings.TrimSpace(c.Logout.Queue)
	c.Discovery.Secret = strings.TrimSpace(c.Discovery.Secret)
	c.Discovery.URL = strings.TrimSpace(c.Discovery.URL)
	c.Discovery.TokenClients = trimList(c.Discovery.TokenClients)
	c.Collectors.AdminGroup = strings.TrimSpace(c.Collectors.AdminGroup)
}

// Validate rejects a configuration the server can't start with, before it
// touches the database.
func (c *Config) Validate() error {
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("LISTEN_ADDR %q must be host:port, e.g. :8080: %w", c.ListenAddr, err)
	}

	if c.ProxyAuth.Header != "" && len(c.ProxyAuth.TrustedProxies) == 0 {
		return errors.New("PROXY_AUTH_HEADER requires TRUSTED_PROXIES: the header is only accepted from trusted proxies")
	}

	for _, validate := range []func() error{c.OIDC.validate, c.Logout.validate, c.Discovery.validate, c.Collectors.validate} {
		if err := validate(); err != nil {
			return err
		}
	}

	return nil
}

func (o OIDC) validate() error {
	if slices.Contains(o.ReadOnlyIssuers, o.Issuer) {
		return fmt.Errorf("OIDC_READONLY_ISSUER_URLS: %s is OIDC_ISSUER_URL", o.Issuer)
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

// List is a list separated by commas or white space.
type List []string

// UnmarshalText implements encoding.TextUnmarshaler.
func (l *List) UnmarshalText(text []byte) error {
	*l = splitList(string(text))

	return nil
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
