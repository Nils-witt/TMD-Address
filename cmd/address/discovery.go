package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nilswitt.dev/tmd-address/internal/config"
	"nilswitt.dev/tmd-address/internal/store"
	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/servicebus"
)

// discoveryServiceName is what tmd-address announces itself as.
const discoveryServiceName = "address"

// errClientNotAllowed refuses a token request from a service not listed in
// SERVICE_TOKEN_CLIENTS.
var errClientNotAllowed = errors.New("this service may not get a token here")

// startDiscovery announces tmd-address on the broker at amqpURL and
// answers the token requests of the allowed services, until ctx is done.
// It does nothing without SERVICE_DISCOVERY_SECRET or AMQP_URL.
func startDiscovery(ctx context.Context, db *pgxpool.Pool, cfg config.Discovery, amqpURL string, build buildinfo.Info, host string) error {
	if cfg.Secret == "" || amqpURL == "" {
		return nil
	}

	bus, err := servicebus.New(servicebus.Options{
		URL:    amqpURL,
		Secret: []byte(cfg.Secret),
		Name:   "tmd-address discovery " + host,
		Self: servicebus.Announcement{
			Service: discoveryServiceName, InstanceID: host, Name: "tmd-address " + host,
			URL: cfg.URL, Version: build.Version,
		},
		AnnounceInterval: cfg.AnnounceInterval,
	})
	if err != nil {
		return fmt.Errorf("service discovery: %w", err)
	}

	bus.ServeTokens(tokenIssuer(store.NewAPITokenStore(db), cfg.TokenClients, cfg.TokenTTL))

	go bus.Run(ctx)

	slog.Info("service discovery on", "url", cfg.URL, "token_clients", strings.Join(cfg.TokenClients, ", "))

	return nil
}

// serviceTokenStore issues service tokens; *store.APITokenStore implements it.
type serviceTokenStore interface {
	ReplaceServiceToken(ctx context.Context, client, instance string, ttl time.Duration) (store.APIToken, string, error)
}

// tokenIssuer issues a token valid for ttl to the services in clients.
func tokenIssuer(tokens serviceTokenStore, clients []string, ttl time.Duration) servicebus.IssueFunc {
	return func(ctx context.Context, req servicebus.TokenRequest) (string, time.Time, error) {
		if !slices.Contains(clients, req.Client) {
			return "", time.Time{}, fmt.Errorf("%w: %q", errClientNotAllowed, req.Client)
		}

		t, secret, err := tokens.ReplaceServiceToken(ctx, req.Client, req.ClientInstance, ttl)
		if err != nil {
			slog.ErrorContext(ctx, "service discovery: issuing a token failed", "client", req.Client, "error", err)
			return "", time.Time{}, errors.New("issuing the token failed")
		}

		slog.InfoContext(ctx, "service discovery: issued a token", "prefix", t.Prefix, "client", req.Client, "client_instance", req.ClientInstance)

		var expiresAt time.Time
		if t.ExpiresAt != nil {
			expiresAt = *t.ExpiresAt
		}

		return secret, expiresAt, nil
	}
}
