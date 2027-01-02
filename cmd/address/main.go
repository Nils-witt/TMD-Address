// Command address serves the address lookup and management HTTP API.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/frontend"
	"nilswitt.dev/tmd-address/internal/config"
	httpdelivery "nilswitt.dev/tmd-address/internal/delivery/http"
	"nilswitt.dev/tmd-address/internal/delivery/http/spa"
	"nilswitt.dev/tmd-address/internal/infrastructure/collectorexec"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	collectors "nilswitt.dev/tmd-address/internal/usecase/collectors"
	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/configlog"
	"nilswitt.dev/tmd-kit/health"
	"nilswitt.dev/tmd-kit/logging"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/proxyauth"
	"nilswitt.dev/tmd-kit/tokens/apitoken"
)

// shutdownTimeout bounds how long requests in flight may finish after
// SIGTERM.
const shutdownTimeout = 15 * time.Second

// tokenService names tmd-address in its static API tokens
// ("tmd_address_api_…").
const tokenService = "address"

func main() {
	if len(os.Args) > 1 {
		if os.Args[1] == health.CommandName {
			os.Exit(health.Command(os.Stderr, "HTTP_ADDR", ":8080"))
		}

		// Configuration comes only from the environment; ignoring an argument
		// would start the server with a setting its operator didn't mean.
		fatal("invalid arguments", fmt.Errorf("address takes no arguments, set environment variables instead; got %q", os.Args[1:]))
	}

	cfg, err := config.Load(".env")
	if err != nil {
		fatal("invalid configuration", err)
	}

	// Also routes the log package, used by dependencies, through the logger.
	slog.SetDefault(logging.New(os.Stderr, cfg.Log))

	if err := run(&cfg); err != nil {
		fatal("server failed", err)
	}
}

func fatal(msg string, err error) {
	slog.Error(msg, "error", err)
	os.Exit(1)
}

// configUnset describes in the startup log what an unset variable without a
// default stands for.
var configUnset = map[string]string{
	"OIDC_AUDIENCE":            "OIDC_CLIENT_ID",
	"OIDC_LOGOUT_AUDIENCE":     "OIDC_CLIENT_ID",
	"AMQP_URL":                 "back-channel logouts not shared",
	"SERVICE_DISCOVERY_SECRET": "service discovery off",
	"COLLECTORS_DIR":           "collectors folder next to the binary",
}

// warnAboutConfig logs the settings that are valid but probably not meant.
func warnAboutConfig(cfg *config.Config) {
	if len(cfg.Obsolete) > 0 {
		slog.Warn("ignoring environment variables of earlier versions, set the new names instead", "obsolete", cfg.Obsolete)
	}

	if cfg.Discovery.Secret != "" && cfg.Logout.AMQPURL == "" {
		slog.Warn("SERVICE_DISCOVERY_SECRET is set but AMQP_URL is not; service discovery is off")
	}

	if cfg.AdminGroup == "" {
		slog.Warn("ADMIN_GROUP is unset; nobody can manage collectors or service account tokens")
	}

	if cfg.ProxyAuth.Enabled() {
		slog.Info("client certificates accepted from TRUSTED_PROXIES")
	}
}

func run(cfg *config.Config) error {
	build := buildinfo.Get()
	slog.Info("starting address", "version", build.Version, "commit", build.Commit)
	configlog.Log[config.Config](slog.Default(), configUnset)
	warnAboutConfig(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	host, _ := os.Hostname()

	oidc, err := oidcVerifier(ctx, cfg.OIDC)
	if err != nil {
		return err
	}

	verifier, err := tokenVerifier(&cfg.Instance, oidc)
	if err != nil {
		return err
	}

	db, err := openDatabase(ctx, cfg.Database.URL)
	if err != nil {
		return err
	}
	defer db.Close()

	logouts := newLogouts(db, oidc, cfg, host)

	// Before anything writes, so that the caches get every change.
	node, err := openNode(ctx, db, cfg.Instance, applyLogouts(logouts.Service))
	if err != nil {
		return err
	}

	if err := logouts.start(ctx); err != nil {
		return err
	}

	collectors, err := startBackground(ctx, cfg, db, node, host)
	if err != nil {
		return err
	}

	apiTokens := apitoken.New(db, tokenService, slog.Default())

	if err := startDiscovery(ctx, apiTokens, cfg.Discovery, cfg.Logout.AMQPURL, build, host); err != nil {
		return err
	}

	ui, err := spa.Handler(frontend.DistFS)
	if err != nil {
		return fmt.Errorf("failed to load web UI: %w", err)
	}

	certificates, err := proxyauth.New(cfg.ProxyAuth, httpdelivery.AllowedOrigins(cfg.CORSAllowedOrigins))
	if err != nil {
		return fmt.Errorf("client certificates: %w", err)
	}

	ready := health.NewReadiness(host, health.Check{Name: "database", Check: pingDatabase(db)})

	handler := httpdelivery.NewHandler(
		httpdelivery.Config{
			OIDC:               verifier,
			Certificates:       certificates,
			CertificateMatch:   cfg.ProxyAuth.Match,
			Users:              certificateUsers(db, node.ReadOnly()),
			CORSAllowedOrigins: cfg.CORSAllowedOrigins,
			Suggest:            postgres.NewSuggestStore(db),
			Transfer:           postgres.NewTransferStore(db),
			UI:                 ui,
			UIConfig:           uiConfig(build, cfg.OIDC),
			Collectors:         collectors,
			AdminGroup:         cfg.AdminGroup,
			Build:              build,
			Ready:              ready,
			Status:             health.NewStatus(build, host).With("replica", node.StatusFields),
			Logouts:            logouts,
			Revocations:        logouts,
			TokenLimits:        cfg.Tokens,
			AuthFailures:       kitauth.NewFailureLimiter(cfg.AuthFailures, cfg.ProxyAuth.TrustedProxies.ClientAddr),
			Replica:            node.Handler(),
			ReadOnly:           node.ReadOnly(),
		},
		postgres.NewStreetStore(db),
		postgres.NewHouseNumberStore(db),
		postgres.NewGeoObjectStore(db),
		postgres.NewBulkStore(db),
		apiTokens,
	)

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	return serve(ctx, server, ready)
}

// certificateUsers returns the users client certificates may name. A read-only
// cache has none: it doesn't get them from the cloud, and records none.
func certificateUsers(db *pgxpool.Pool, readOnly bool) httpdelivery.Users {
	if readOnly {
		return nil
	}

	return postgres.NewUserStore(db)
}

// openDatabase connects to the database at url and migrates it. The caller
// closes it.
func openDatabase(ctx context.Context, url string) (*pgxpool.Pool, error) {
	db, err := postgres.Open(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	if err := postgres.Migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	return db, nil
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
func pingDatabase(db *pgxpool.Pool) func(context.Context) error {
	return db.Ping
}

// setUpCollectors configures the collector runner from the COLLECTOR*
// variables and ADMIN_GROUP, fails the runs a previous process left
// running, scans the collectors folder once, and starts the scheduler. A
// folder that can't be scanned is logged, not fatal: it can be fixed and
// reloaded from the UI.
func setUpCollectors(ctx context.Context, settings config.Collectors, adminGroup string, cs *postgres.CollectorStore) (httpdelivery.CollectorConfig, error) {
	if !collectorexec.Supported {
		slog.Warn("collectors are not supported on this OS; their routes are disabled")
		return httpdelivery.CollectorConfig{}, nil
	}

	cfg, err := collectorConfig(settings)
	if err != nil {
		return httpdelivery.CollectorConfig{}, err
	}

	if n, err := cs.FailInterruptedRuns(ctx); err != nil {
		return httpdelivery.CollectorConfig{}, fmt.Errorf("failed to recover collector runs: %w", err)
	} else if n > 0 {
		slog.Warn("marked collector runs interrupted by the last shutdown as failed", "runs", n)
	}

	runner := collectors.NewRunner(cs, collectorexec.Processes{}, cfg)

	found, err := runner.Reload(ctx)
	if err != nil {
		slog.Error("collectors could not be scanned", "dir", cfg.Dir, "error", err)
	} else {
		slog.Info("collectors scanned", "known", len(found), "dir", cfg.Dir)
	}

	// The scheduler lives as long as the process; runs it started are
	// recovered by FailInterruptedRuns on the next start.
	go runner.RunSchedules(ctx)

	return httpdelivery.CollectorConfig{Runner: runner, Store: cs, AdminGroup: adminGroup}, nil
}

// collectorConfig is the runner's configuration. An unset COLLECTORS_DIR
// is the collectors folder next to the binary.
func collectorConfig(c config.Collectors) (collectors.Config, error) {
	cfg := collectors.Config{
		Dir:                  c.Dir,
		Timeout:              c.Timeout,
		GeoMaxDistanceMeters: c.GeoMaxDistanceMeters,
		RunHistory:           c.RunHistory,
	}

	if cfg.Dir == "" {
		exe, err := os.Executable()
		if err != nil {
			return collectors.Config{}, fmt.Errorf("locate the collectors folder: %w; set COLLECTORS_DIR", err)
		}

		cfg.Dir = filepath.Join(filepath.Dir(exe), "collectors")
	}

	return cfg, nil
}

// oidcVerifier returns a verifier for the tokens of the OpenID Connect
// provider at OIDC_ISSUER, of OIDC_TRUSTED_ISSUERS and of
// OIDC_READONLY_ISSUERS.
func oidcVerifier(ctx context.Context, cfg config.OIDC) (*oidcauth.Verifier, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.DiscoveryTimeout)
	defer cancel()

	verifier, err := oidcauth.New(ctx, cfg.Options())
	if err != nil {
		return nil, fmt.Errorf("failed to set up OIDC: %w", err)
	}

	return verifier, nil
}

// uiConfig describes the OIDC client the web UI signs in with.
func uiConfig(build buildinfo.Info, cfg config.OIDC) httpdelivery.UIConfig {
	return httpdelivery.UIConfig{
		OIDC: httpdelivery.UIOIDCConfig{
			Issuer:   cfg.Issuer,
			ClientID: cfg.ClientID,
			Scope:    strings.Join(cfg.Scopes, " "),
		},
		Version: build.Version,
		Commit:  build.Commit,
	}
}
