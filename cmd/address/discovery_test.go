package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"nilswitt.dev/tmd-address/internal/store"
	"nilswitt.dev/tmd-kit/servicebus"
)

// testClient is a service allowed to get a token.
const testClient = "tiles"

type fakeServiceTokens struct {
	client, instance string
	ttl              time.Duration
	err              error
}

func (f *fakeServiceTokens) ReplaceServiceToken(_ context.Context, client, instance string, ttl time.Duration) (store.APIToken, string, error) {
	if f.err != nil {
		return store.APIToken{}, "", f.err
	}

	f.client, f.instance, f.ttl = client, instance, ttl
	expires := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	return store.APIToken{Prefix: "asv_abcdefgh", ExpiresAt: &expires}, "asv_secret", nil
}

func TestTokenIssuer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		client    string
		storeErr  error
		wantToken string
		wantErr   bool
	}{
		{name: "allowed", client: testClient, wantToken: "asv_secret"},
		{name: "not allowed", client: "api", wantErr: true},
		{name: "store fails", client: testClient, storeErr: errors.New("db down"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tokens := &fakeServiceTokens{err: tt.storeErr}
			issue := tokenIssuer(tokens, []string{testClient}, time.Hour)

			token, expires, err := issue(t.Context(), servicebus.TokenRequest{Client: tt.client, ClientInstance: "i1"})
			if (err != nil) != tt.wantErr || token != tt.wantToken {
				t.Fatalf("issue = %q, %v; want %q, err=%v", token, err, tt.wantToken, tt.wantErr)
			}

			if tt.wantErr {
				return
			}

			if tokens.client != testClient || tokens.instance != "i1" || tokens.ttl != time.Hour || expires.IsZero() {
				t.Errorf("store got %+v, expires %v", tokens, expires)
			}
		})
	}
}
