// Package http implements the tmd-address HTTP API.
package http

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/klauspost/compress/gzhttp"

	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/proxyauth"
	"nilswitt.dev/tmd-kit/tokens/apitoken"
	"nilswitt.dev/tmd-kit/tokens/tokenhttp"
)

// Config holds the settings NewHandler needs besides the stores.
type Config struct {
	// OIDC verifies bearer tokens issued by an OpenID Connect provider. API
	// tokens are checked against the apitoken.Service passed to NewHandler.
	OIDC TokenVerifier
	// Certificates tells which requests a client certificate authenticates
	// that a trusted reverse proxy verified; its zero value accepts none.
	Certificates proxyauth.Authenticator
	// CertificateMatch is the field of Users the certificate's name is in.
	CertificateMatch proxyauth.Match
	// Users are recorded as they sign in, and found by their certificates.
	// Nil records none, and refuses every certificate.
	Users Users
	// CORSAllowedOrigins is "*" or a comma-separated list of the origins
	// allowed to call the API from a browser.
	CORSAllowedOrigins string
	// Suggest serves /api/suggest/*. Nil leaves those routes out.
	Suggest *postgres.SuggestStore
	// Transfer serves GET /api/export, POST /api/import and DELETE
	// /api/data. Nil leaves those routes out.
	Transfer *postgres.TransferStore
	// UI serves the embedded web UI under /ui/. Nil disables the UI routes.
	UI http.Handler
	// UIConfig is served to the web UI at GET /ui-config.
	UIConfig UIConfig
	// Collectors wires the collector routes, which need the admin group.
	Collectors CollectorConfig
	// AdminGroup is the group whose members manage the tokens of service
	// accounts (tmd-kit tokenhttp) and delete collectors' rows. Empty lets
	// nobody.
	AdminGroup string
	// Build is served at GET /api/version.
	Build buildinfo.Info
	// Ready and Status serve GET /ready and GET /api/status (tmd-kit
	// health), next to GET /health. Nil serves an instance always ready and
	// the Build.
	Ready  *health.Readiness
	Status *health.Status
	// Logouts verifies and applies the provider's back-channel logout tokens at
	// POST /auth/backchannel-logout; nil leaves the route out.
	Logouts LogoutReceiver
	// TokenLimits limits the static tokens users issue.
	TokenLimits tokenhttp.Config
	// AuthFailures limits the credentials each client address can try; nil
	// does not.
	AuthFailures *kitauth.FailureLimiter
	// Revocations refuses the OIDC tokens a back-channel logout revoked;
	// nil refuses none.
	Revocations TokenRevocations
	// Replica serves the change log to the read-only caches at
	// instance.Path; nil leaves it out.
	Replica http.Handler
	// ReadOnly makes this a read-only cache, which refuses every write.
	ReadOnly bool
}

func (cfg *Config) setDefaults() {
	if cfg.Ready == nil {
		cfg.Ready = health.NewReadiness("")
	}

	if cfg.Status == nil {
		cfg.Status = health.NewStatus(cfg.Build, "")
	}
}

// NewHandler returns the root handler serving every API route, wrapped in
// logging, compression, CORS and auth middleware. The web UI, its config, the
// API docs, the build information, the probes and the back-channel logout
// (authenticated by its logout token) are the only routes served without
// auth.
func NewHandler(
	cfg Config,
	streets *postgres.StreetStore,
	houseNumbers *postgres.HouseNumberStore,
	geoObjects *postgres.GeoObjectStore,
	bulk *postgres.BulkStore,
	apiTokens *apitoken.Service,
) http.Handler {
	engine := newEngine()
	engine.Use(loggingMiddleware, corsMiddleware(cfg.CORSAllowedOrigins))

	if cfg.ReadOnly {
		engine.Use(refuseWrites)
	}

	cfg.setDefaults()
	health.Register(engine, cfg.Ready, cfg.Status)
	registerDocsRoutes(engine)
	registerVersionRoutes(engine, cfg.Build)

	if cfg.UI != nil {
		registerUIRoutes(engine, cfg.UI, cfg.UIConfig)
	}

	if cfg.Logouts != nil {
		engine.POST("/auth/backchannel-logout", handleBackchannelLogout(cfg.Logouts))
	}

	// A nil *apitoken.Service must become a nil interface, not a non-nil
	// one wrapping a nil pointer.
	var tokenAuth apiTokenAuthenticator
	if apiTokens != nil {
		tokenAuth = apiTokens
	}

	authed := engine.Group("",
		certificateMiddleware(cfg.Certificates, cfg.CertificateMatch, cfg.Users),
		cfg.AuthFailures.Wrap(authMiddleware(cfg.OIDC, tokenAuth, cfg.Revocations)),
		recordSignIns(cfg.Users),
		requireReadAccess,
	)

	registerMeRoutes(authed)
	registerStreetRoutes(authed, streets)
	registerHouseNumberRoutes(authed, houseNumbers)
	registerGeoObjectRoutes(authed, geoObjects)
	registerReverseRoutes(authed, houseNumbers, geoObjects)
	registerAddressSearchRoutes(authed, houseNumbers)
	registerBulkRoutes(authed, bulk)

	if apiTokens != nil {
		tokenhttp.Register(authed, tokenhttp.Options{Config: cfg.TokenLimits, APITokens: apiTokens, AdminGroup: cfg.AdminGroup})
	}

	if cfg.Suggest != nil {
		registerSuggestRoutes(authed, cfg.Suggest, houseNumbers, geoObjects)
	}

	if cfg.Transfer != nil {
		registerTransferRoutes(authed, cfg.Transfer, cfg.AdminGroup)
	}

	if cfg.Collectors.Runner != nil {
		cfg.Collectors.Revocations = cfg.Revocations
		cfg.Collectors.AllowedOrigins = AllowedOrigins(cfg.CORSAllowedOrigins)
		registerCollectorRoutes(authed, cfg.Collectors)
	}

	return compress(engine, cfg.Replica)
}

// compress serves engine with compression, and replicas, which may be nil,
// next to it.
func compress(engine, replicas http.Handler) http.Handler {
	// gzip shrinks the unfiltered street list ~5x (833 KB → 156 KB for 5,000
	// streets) and the UI bundles ~3x; responses under 1 KB, already
	// compressed content types and range requests are passed through as is.
	// WebSocket handshakes skip it: their connection is hijacked, and
	// messages are not HTTP bodies it could compress.
	gzipped := gzhttp.GzipHandler(engine)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// It checks the signature of the requests itself, compresses its
		// answers and holds requests, so it goes outside the middleware.
		if replicas != nil && strings.HasPrefix(r.URL.Path, instance.Path+"/") {
			replicas.ServeHTTP(w, r)
			return
		}

		if isWebSocketUpgrade(r) {
			engine.ServeHTTP(w, r)
			return
		}

		gzipped.ServeHTTP(w, r)
	})
}

// newEngine returns a Gin engine that routes like the http.ServeMux it
// replaced: matching on escaped path segments, so an external ID holding an
// escaped "/" stays one segment, answering 405 for a known path, and never
// redirecting to a cleaned or slash-trimmed path.
func newEngine() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)

	engine := gin.New()
	engine.HandleMethodNotAllowed = true
	engine.RedirectTrailingSlash = false
	engine.RedirectFixedPath = false
	engine.UseEscapedPath = true
	engine.UnescapePathValues = true
	engine.Use(gin.Recovery())

	// Nothing asks Gin for the client IP; proxyauth checks RemoteAddr against
	// TRUSTED_PROXIES itself. Trusting none keeps c.ClientIP from ever
	// believing a forwarded header.
	_ = engine.SetTrustedProxies(nil)

	return engine
}

// get registers h for GET and HEAD, as a "GET" ServeMux pattern did.
func get(rg gin.IRoutes, path string, h ...gin.HandlerFunc) {
	rg.GET(path, h...)
	rg.HEAD(path, h...)
}

func writeJSON(c *gin.Context, status int, v any) {
	c.JSON(status, v)
}

// writeError answers with a JSON error and stops the handler chain, so a
// middleware rejecting a request needs no separate c.Abort.
func writeError(c *gin.Context, status int, msg string) {
	c.AbortWithStatusJSON(status, map[string]string{"error": msg})
}

func idFromRequest(c *gin.Context) (uuid.UUID, error) {
	return uuid.Parse(c.Param("id"))
}
