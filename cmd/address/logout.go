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

// logouts are the back-channel logouts of this server.
type logouts struct {
	*logout.Service

	bus *logoutbus.Bus
	// readOnly is a cache's: its logouts are the cloud's and arrive with the
	// replicated data.
	readOnly bool
}

// newLogouts returns the logouts, which start loads and keeps in sync; with
// AMQP_URL they are shared with the other services. verifier checks the
// back-channel logout tokens sent to this server.
func newLogouts(db *pgxpool.Pool, verifier logout.TokenVerifier, cfg *config.Config, host string) logouts {
	// tmd-address has no sessions of its own: a logout only revokes access
	// tokens, and ends the collector event streams on their next ping.
	deps := logout.Deps{
		Origin:    logoutOrigin,
		Verifier:  verifier,
		Store:     postgres.NewProviderLogoutStore(db),
		Retention: cfg.Logout.Retention,
	}
	l := logouts{readOnly: cfg.Instance.ReadOnly()}

	switch {
	case l.readOnly:
	case cfg.Logout.AMQPURL != "":
		l.bus = logoutbus.New(logoutbus.Options{
			URL: cfg.Logout.AMQPURL, Exchange: cfg.Logout.Exchange, Queue: cfg.Logout.Queue, Name: "tmd-address " + host,
		})
		deps.Broadcast = l.bus
	default:
		slog.Warn("AMQP_URL is unset; back-channel logouts are not shared with the other services")
	}

	l.Service = logout.New(deps)

	return l
}

// start loads the logouts still in effect and keeps them in sync until ctx
// is done.
func (l logouts) start(ctx context.Context) error {
	loadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if err := l.Load(loadCtx); err != nil {
		return fmt.Errorf("failed to load back-channel logouts: %w", err)
	}

	if l.readOnly {
		// Run would delete the expired ones, which are the cloud's.
		return nil
	}

	go l.Run(ctx)

	if l.bus != nil {
		go l.bus.Run(ctx, l.Receive)
	}

	return nil
}
