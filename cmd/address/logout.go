package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/config"
	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/logoutbus"
)

// logoutOrigin names this server in the logouts it announces.
const logoutOrigin = "address"

// startLogouts loads the logouts still in effect and keeps them in sync for
// as long as ctx lives; with AMQP_URL it also shares them with the other
// services. verifier checks the back-channel logout tokens sent to this
// server.
func startLogouts(ctx context.Context, db *pgxpool.Pool, verifier logout.TokenVerifier, cfg config.Logout, host string) (*logout.Service, error) {
	// tmd-address has no sessions of its own: a logout only revokes access
	// tokens, and ends the collector event streams on their next ping.
	deps := logout.Deps{
		Origin:    logoutOrigin,
		Verifier:  verifier,
		Store:     postgres.NewProviderLogoutStore(db),
		Retention: cfg.Retention,
	}

	var bus *logoutbus.Bus

	if cfg.AMQPURL != "" {
		bus = logoutbus.New(logoutbus.Options{URL: cfg.AMQPURL, Exchange: cfg.Exchange, Queue: cfg.Queue, Name: "tmd-address " + host})
		deps.Broadcast = bus
	} else {
		slog.Warn("AMQP_URL is unset; back-channel logouts are not shared with the other services")
	}

	logouts := logout.New(deps)

	loadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if err := logouts.Load(loadCtx); err != nil {
		return nil, fmt.Errorf("failed to load back-channel logouts: %w", err)
	}

	go logouts.Run(ctx)

	if bus != nil {
		go bus.Run(ctx, logouts.Receive)
	}

	return logouts, nil
}
