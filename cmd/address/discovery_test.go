package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"nilswitt.dev/tmd-kit/servicebus"
)

// testClient is a service allowed to get a token.
const testClient = "tiles"

//nolint:gosec // G101: a made-up token
const testSecret = "tmd_address_api_0123456789abcdef"

type fakeServiceTokens struct {
	owner, name string
	ttl         time.Duration
	err         error
}

func (f *fakeServiceTokens) Replace(_ context.Context, owner, name string, ttl time.Duration) (string, time.Time, error) {
	if f.err != nil {
		return "", time.Time{}, f.err
	}

	f.owner, f.name, f.ttl = owner, name, ttl

	return testSecret, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), nil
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
		{name: "allowed", client: testClient, wantToken: testSecret},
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

			if tokens.owner != "service:"+testClient || tokens.name != "auto:i1" || tokens.ttl != time.Hour || expires.IsZero() {
				t.Errorf("store got %+v, expires %v", tokens, expires)
			}
		})
	}
}
