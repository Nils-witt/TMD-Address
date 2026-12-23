package main

import (
	"context"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/config"
	httpdelivery "nilswitt.dev/tmd-address/internal/delivery/http"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-kit/instance"
	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/replica"
)

// openNode prepares the migrated database for this server's instance role.
func openNode(ctx context.Context, db *pgxpool.Pool, cfg instance.Config, onCommitted func(context.Context, []string)) (*instance.Node, error) {
	schema, err := postgres.SchemaVersion(ctx, db)
	if err != nil {
		return nil, err
	}

	return instance.Open(ctx, db, cfg, instance.Options{ //nolint:wrapcheck // says what failed
		Service: discoveryServiceName, Schema: schema, Tables: postgres.ReplicaTables(), OnCommitted: onCommitted,
		URL: func(in *replica.Instance) string { return in.AddressURL },
	})
}

// applyLogouts returns the hook of a cache that applies the cloud's
// back-channel logouts when they arrive.
func applyLogouts(logouts *logout.Service) func(context.Context, []string) {
	return func(ctx context.Context, tables []string) {
		if !slices.Contains(tables, postgres.TableLogouts) {
			return
		}

		if err := logouts.Load(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "applying replicated logouts failed", "error", err)
		}
	}
}

// tokenVerifier returns what checks the bearer tokens: a cache accepts the
// cloud's offline passes besides access tokens.
func tokenVerifier(cfg *instance.Config, oidc *oidcauth.Verifier) (httpdelivery.TokenVerifier, error) {
	if !cfg.ReadOnly() {
		return oidc, nil
	}

	return instance.NewTokenVerifier(cfg, oidc) //nolint:wrapcheck // names the variable
}

// startBackground starts what depends on the role: a cache only follows the
// cloud, and neither runs collectors nor hears of disabled users itself.
func startBackground(ctx context.Context, cfg *config.Config, db *pgxpool.Pool, node *instance.Node, host string) (httpdelivery.CollectorConfig, error) {
	go node.Run(ctx)

	if node.ReadOnly() {
		slog.InfoContext(ctx, "this is a read-only cache", "cloud", cfg.Instance.CloudURL)
		return httpdelivery.CollectorConfig{}, nil
	}

	startUserEvents(ctx, cfg.Logout.AMQPURL, db, host)

	return setUpCollectors(ctx, cfg.Collectors, cfg.AdminGroup, postgres.NewCollectorStore(db))
}
