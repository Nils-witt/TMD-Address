// Command address serves the address lookup and management HTTP API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"nilswitt.dev/tmd-address/frontend"
	"nilswitt.dev/tmd-address/internal/api"
	"nilswitt.dev/tmd-address/internal/api/spa"
	"nilswitt.dev/tmd-address/internal/collector"
	"nilswitt.dev/tmd-address/internal/store"
	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/oidcauth"
)

// shutdownTimeout bounds how long requests in flight may finish after
// SIGTERM.
const shutdownTimeout = 15 * time.Second

func main() {
	if len(os.Args) > 1 && os.Args[1] == health.CommandName {
		os.Exit(health.Command(os.Stderr, "LISTEN_ADDR", defaultListenAddr))
	}

	dotenvErr := godotenv.Load()

	logCfg, err := loggingConfig()
	if err != nil {
		fatal("invalid configuration", err)
	}

	// Also routes the log package, used by dependencies, through the logger.
	slog.SetDefault(logging.New(os.Stderr, logCfg))

	if dotenvErr != nil {
		slog.Info("no .env file found, relying on environment variables")
	}

	if err := run(); err != nil {
		fatal("server failed", err)
	}
}

func fatal(msg string, err error) {
	slog.Error(msg, "error", err)
	os.Exit(1)
}

// loggingConfig reads LOG_LEVEL (default info) and LOG_FORMAT (default
// json).
func loggingConfig() (logging.Config, error) {
	cfg := logging.Config{Level: slog.LevelInfo, Format: logging.FormatJSON}

	if v := os.Getenv("LOG_LEVEL"); v != "" {
		if err := cfg.Level.UnmarshalText([]byte(v)); err != nil {
			return logging.Config{}, fmt.Errorf("LOG_LEVEL: %w", err)
		}
	}

	if v := os.Getenv("LOG_FORMAT"); v != "" {
		if err := cfg.Format.UnmarshalText([]byte(v)); err != nil {
			return logging.Config{}, fmt.Errorf("LOG_FORMAT: %w", err)
		}
	}

	return cfg, nil
}

func run() error {
	build := buildinfo.Get()
	slog.Info("starting address", "version", build.Version, "commit", build.Commit)
	logConfig()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	instance, _ := os.Hostname()

	oidc, err := oidcVerifier(ctx)
	if err != nil {
		return err
	}

	db, err := store.Open(ctx, databaseURL())
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer func() { _ = store.Close(db) }()

	if err := store.Migrate(ctx, db); err != nil {
		return fmt.Errorf("failed to run migrations: %w", err)
	}

	ui, err := spa.Handler(frontend.DistFS)
	if err != nil {
		return fmt.Errorf("failed to load web UI: %w", err)
	}

	collectors, err := setUpCollectors(ctx, store.NewCollectorStore(db))
	if err != nil {
		return err
	}

	proxyAuth, err := proxyAuthConfig()
	if err != nil {
		return err
	}

	logouts, err := startLogouts(ctx, db, oidc, instance)
	if err != nil {
		return err
	}

	if err := startDiscovery(ctx, db, strings.TrimSpace(os.Getenv("AMQP_URL")), build, instance); err != nil {
		return err
	}

	ready := health.NewReadiness(instance, health.Check{Name: "database", Check: pingDatabase(db)})

	handler := api.NewHandler(
		api.Config{
			OIDC:              oidc,
			ProxyAuth:         proxyAuth,
			CORSAllowedOrigin: getenvDefault("CORS_ALLOWED_ORIGIN", defaultCORSAllowedOrigin),
			Suggest:           store.NewSuggestStore(db),
			Transfer:          store.NewTransferStore(db),
			UI:                ui,
			UIConfig:          uiConfig(build),
			Collectors:        collectors,
			Build:             build,
			Ready:             ready,
			Status:            health.NewStatus(build, instance),
			Logouts:           logouts,
			Revocations:       logouts,
		},
		store.NewStreetStore(db),
		store.NewHouseNumberStore(db),
		store.NewGeoObjectStore(db),
		store.NewBulkStore(db),
		store.NewAPITokenStore(db),
	)

	addr := getenvDefault("LISTEN_ADDR", defaultListenAddr)
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	return serve(ctx, server, ready)
}

// serve runs server until ctx is done, then stops taking new requests and
// lets those in flight finish. /ready answers 503 from then on, so a load
// balancer stops sending requests first.
func serve(ctx context.Context, server *http.Server, ready *health.Readiness) error {
	errs := make(chan error, 1)

	go func() {
		slog.Info("listening", "addr", server.Addr)

		errs <- server.ListenAndServe()
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	ready.Drain()

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down: %w", err)
	}

	return nil
}

// pingDatabase is the readiness check of the database.
func pingDatabase(db *gorm.DB) func(context.Context) error {
	return func(ctx context.Context) error {
		sqlDB, err := db.DB()
		if err != nil {
			return fmt.Errorf("database handle: %w", err)
		}

		return sqlDB.PingContext(ctx)
	}
}

// setUpCollectors configures the collector runner from the COLLECTOR*
// variables, fails the runs a previous process left running, scans the
// collectors folder once, and starts the scheduler. A folder that can't be scanned is logged, not
// fatal: it can be fixed and reloaded from the UI.
func setUpCollectors(ctx context.Context, cs *store.CollectorStore) (api.CollectorConfig, error) {
	if !collector.Supported {
		slog.Warn("collectors are not supported on this OS; their routes are disabled")
		return api.CollectorConfig{}, nil
	}

	cfg, err := collectorConfig()
	if err != nil {
		return api.CollectorConfig{}, err
	}

	if n, err := cs.FailInterruptedRuns(ctx); err != nil {
		return api.CollectorConfig{}, fmt.Errorf("failed to recover collector runs: %w", err)
	} else if n > 0 {
		slog.Warn("marked collector runs interrupted by the last shutdown as failed", "runs", n)
	}

	runner := collector.NewRunner(cs, cfg)

	found, err := runner.Reload(ctx)
	if err != nil {
		slog.Error("collectors could not be scanned", "dir", cfg.Dir, "error", err)
	} else {
		slog.Info("collectors scanned", "known", len(found), "dir", cfg.Dir)
	}

	// The scheduler lives as long as the process; runs it started are
	// recovered by FailInterruptedRuns on the next start.
	go runner.RunSchedules(ctx)

	adminGroup := os.Getenv("COLLECTOR_ADMIN_GROUP")
	if adminGroup == "" {
		slog.Warn("COLLECTOR_ADMIN_GROUP is unset; nobody can manage collectors")
	}

	return api.CollectorConfig{Runner: runner, Store: cs, AdminGroup: adminGroup}, nil
}

// collectorConfig reads the runner's settings from the environment.
func collectorConfig() (collector.Config, error) {
	cfg := collector.Config{Dir: os.Getenv("COLLECTORS_DIR")}

	if cfg.Dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return collector.Config{}, fmt.Errorf("locate the collectors folder: %w; set COLLECTORS_DIR", err)
		}

		cfg.Dir = filepath.Join(filepath.Dir(exe), "collectors")
	}

	var err error

	if cfg.Timeout, err = time.ParseDuration(getenvDefault("COLLECTOR_TIMEOUT", defaultCollectorTimeout)); err != nil || cfg.Timeout <= 0 {
		return collector.Config{}, errors.New("COLLECTOR_TIMEOUT must be a positive duration such as 10m")
	}

	cfg.GeoMaxDistanceMeters, err = strconv.ParseFloat(getenvDefault("COLLECTOR_GEO_MAX_DISTANCE_M", defaultCollectorGeoMaxM), 64)
	if err != nil || cfg.GeoMaxDistanceMeters < 0 {
		return collector.Config{}, errors.New("COLLECTOR_GEO_MAX_DISTANCE_M must be a non-negative number of metres")
	}

	if cfg.RunHistory, err = strconv.Atoi(getenvDefault("COLLECTOR_RUN_HISTORY", defaultCollectorRuns)); err != nil || cfg.RunHistory < 1 {
		return collector.Config{}, errors.New("COLLECTOR_RUN_HISTORY must be a positive integer")
	}

	return cfg, nil
}

// oidcVerifierTimeout bounds the discovery of every issuer at startup.
const oidcVerifierTimeout = 15 * time.Second

// oidcVerifier returns a verifier for the tokens of the OpenID Connect
// provider at OIDC_ISSUER_URL, and of OIDC_READONLY_ISSUER_URLS.
func oidcVerifier(ctx context.Context) (*oidcauth.Verifier, error) {
	opts, err := oidcOptions()
	if err != nil {
		return nil, err
	}

	if os.Getenv("OIDC_JWKS_URL") != "" {
		slog.Warn("ignoring OIDC_JWKS_URL: the key set is always found via OpenID discovery")
	}

	ctx, cancel := context.WithTimeout(ctx, oidcVerifierTimeout)
	defer cancel()

	verifier, err := oidcauth.New(ctx, opts)
	if err != nil {
		return nil, fmt.Errorf("failed to set up OIDC: %w", err)
	}

	return verifier, nil
}

// oidcOptions maps the OIDC_* variables to the verifier's options.
func oidcOptions() (oidcauth.Options, error) {
	opts := oidcauth.Options{
		Issuer:          os.Getenv("OIDC_ISSUER_URL"),
		Audience:        os.Getenv("OIDC_AUDIENCE"),
		ReadOnlyIssuers: splitList(os.Getenv("OIDC_READONLY_ISSUER_URLS")),
		// Logout tokens are issued to the client, like the UI's tokens.
		ClientID: getenvDefault("OIDC_LOGOUT_AUDIENCE", os.Getenv("OIDC_CLIENT_ID")),
	}

	switch {
	case opts.Issuer == "":
		return oidcauth.Options{}, errors.New("OIDC_ISSUER_URL environment variable must be set")
	case opts.Audience == "":
		return oidcauth.Options{}, errors.New("OIDC_AUDIENCE environment variable must be set")
	}

	return opts, nil
}

// proxyAuthConfig reads PROXY_AUTH_HEADER and TRUSTED_PROXIES. The header
// is only accepted from trusted proxies, so it needs them.
func proxyAuthConfig() (api.ProxyAuthConfig, error) {
	cfg := api.ProxyAuthConfig{Header: strings.TrimSpace(os.Getenv("PROXY_AUTH_HEADER"))}

	for _, v := range splitList(os.Getenv("TRUSTED_PROXIES")) {
		p, err := netip.ParsePrefix(v)
		if err != nil {
			a, aerr := netip.ParseAddr(v)
			if aerr != nil {
				return api.ProxyAuthConfig{}, fmt.Errorf("TRUSTED_PROXIES: %q is neither an IP address nor a CIDR", v)
			}

			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}

		cfg.TrustedProxies = append(cfg.TrustedProxies, p.Masked())
	}

	if cfg.Header != "" && len(cfg.TrustedProxies) == 0 {
		return api.ProxyAuthConfig{}, errors.New("PROXY_AUTH_HEADER requires TRUSTED_PROXIES: the header is only accepted from trusted proxies")
	}

	if cfg.Header != "" {
		slog.Info("proxy authentication enabled for TRUSTED_PROXIES, read-only")
	}

	return cfg, nil
}

// splitList splits a list separated by commas or spaces.
func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

// uiConfig describes the OIDC client the web UI signs in with. The client ID
// defaults to OIDC_AUDIENCE, which fits providers where a public client's own
// ID ends up in the access token's audience.
func uiConfig(build buildinfo.Info) api.UIConfig {
	return api.UIConfig{
		OIDC: api.UIOIDCConfig{
			Issuer:   os.Getenv("OIDC_ISSUER_URL"),
			ClientID: getenvDefault("OIDC_CLIENT_ID", os.Getenv("OIDC_AUDIENCE")),
			Scope:    getenvDefault("OIDC_SCOPE", defaultOIDCScope),
		},
		Version: build.Version,
		Commit:  build.Commit,
	}
}

// databaseURL returns DATABASE_URL, or builds a DSN from the POSTGRES_*
// variables when it is unset.
func databaseURL() string {
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		return dsn
	}

	host := getenvDefault("POSTGRES_HOST", defaultPostgresHost)
	port := getenvDefault("POSTGRES_PORT", defaultPostgresPort)
	user := getenvDefault("POSTGRES_USER", defaultPostgresUser)
	password := getenvDefault("POSTGRES_PASSWORD", defaultPostgresPassword)
	dbname := getenvDefault("POSTGRES_DB", defaultPostgresDB)
	sslmode := getenvDefault("POSTGRES_SSLMODE", defaultPostgresSSLMode)

	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s", user, password, host, port, dbname, sslmode)
}

func getenvDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}

	return fallback
}
