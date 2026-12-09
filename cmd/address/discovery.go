package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"nilswitt.dev/tmd-address/internal/config"
	"nilswitt.dev/tmd-kit/buildinfo"
	"nilswitt.dev/tmd-kit/servicebus"
	kittokens "nilswitt.dev/tmd-kit/tokens"
	"nilswitt.dev/tmd-kit/tokens/apitoken"
)

// discoveryServiceName is what tmd-address announces itself as.
const discoveryServiceName = "address"

// errClientNotAllowed refuses a token request from a service not listed in
// SERVICE_TOKEN_CLIENTS.
var errClientNotAllowed = errors.New("this service may not get a token here")

// startDiscovery announces tmd-address on the broker at amqpURL and
// answers the token requests of the allowed services, until ctx is done.
// It does nothing without SERVICE_DISCOVERY_SECRET or AMQP_URL.
func startDiscovery(ctx context.Context, apiTokens *apitoken.Service, cfg config.Discovery, amqpURL string, build buildinfo.Info, host string) error {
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

	bus.ServeTokens(tokenIssuer(apiTokens, cfg.TokenClients, cfg.TokenTTL))

	go bus.Run(ctx)

	slog.Info("service discovery on", "url", cfg.URL, "token_clients", strings.Join(cfg.TokenClients, ", "))

	return nil
}

// serviceTokens issues service tokens; *apitoken.Service implements it.
type serviceTokens interface {
	Replace(ctx context.Context, owner, name string, ttl time.Duration) (string, time.Time, error)
}

// tokenIssuer issues a token valid for ttl to the services in clients. Each
// instance of a client holds one token at a time: its next request revokes
// the last one (owner "service:<client>", name "auto:<instance>", D44).
func tokenIssuer(tokens serviceTokens, clients []string, ttl time.Duration) servicebus.IssueFunc {
	return func(ctx context.Context, req servicebus.TokenRequest) (string, time.Time, error) {
		if !slices.Contains(clients, req.Client) {
			return "", time.Time{}, fmt.Errorf("%w: %q", errClientNotAllowed, req.Client)
		}

		owner, err := kittokens.ServiceOwner(req.Client)
		if err != nil {
			return "", time.Time{}, fmt.Errorf("%w: %w", errClientNotAllowed, err)
		}

		secret, expiresAt, err := tokens.Replace(ctx, owner, "auto:"+req.ClientInstance, ttl)
		if err != nil {
			slog.ErrorContext(ctx, "service discovery: issuing a token failed", "client", req.Client, "error", err)
			return "", time.Time{}, errors.New("issuing the token failed")
		}

		slog.InfoContext(ctx, "service discovery: issued a token", "hint", kittokens.Hint(secret), "client", req.Client, "client_instance", req.ClientInstance)

		return secret, expiresAt, nil
	}
}
