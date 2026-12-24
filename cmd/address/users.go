package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-kit/tokens"
	"nilswitt.dev/tmd-kit/userbus"

	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
)

// userEventsQueue is tmd-address's queue on the tmd.users exchange, shared
// by its instances, so the broker keeps the events of a disabled user while
// every instance is down.
const userEventsQueue = "tmd.users.address"

// startUserEvents revokes the API tokens of the users the API's directory
// sync disables, and shuts out their client certificates, until ctx is done.
// Without an AMQP URL it does nothing: such a user's certificates keep working,
// and their tokens do until they expire or are revoked here.
func startUserEvents(ctx context.Context, amqpURL string, db *pgxpool.Pool, host string) {
	if amqpURL == "" {
		slog.Warn("AMQP_URL is unset; the API tokens and client certificates of users disabled in the directory keep working")
		return
	}

	bus := userbus.New(userbus.Options{
		URL: amqpURL, Queue: userEventsQueue, Origin: logoutOrigin, Name: "tmd-address users " + host,
	})

	go bus.Run(ctx, userbus.DisableUsers(postgres.NewUserStore(db), userbus.RevokeTokens(tokens.NewStore(db), slog.Default())))
}
