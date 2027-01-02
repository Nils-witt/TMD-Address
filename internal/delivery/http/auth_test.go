package http

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/oidcauth/oidctest"
	"nilswitt.dev/tmd-kit/tokens"
)

// fakeAPITokens authenticates the tokens it holds as keys.
type fakeAPITokens map[string]tokens.Token

func (f fakeAPITokens) Authenticate(_ context.Context, raw string) (tokens.Token, error) {
	t, ok := f[raw]
	if !ok {
		return tokens.Token{}, tokens.ErrUnauthenticated
	}

	return t, nil
}

const (
	testAPIToken = "tmd_address_api_test-secret" //nolint:gosec // G101: a made-up token
	testAudience = "address-serv"
	testClientID = "address-ui"
	testSubject  = "user-1"
	subClaim     = "sub"
	groupsClaim  = "groups"
)

// newTestOIDC starts a fake OpenID provider and a verifier that accepts its
// access tokens for testAudience, its logout tokens for testClientID, and
// the tokens of readOnlyIssuers as read-only.
func newTestOIDC(t *testing.T, readOnlyIssuers ...string) (*oidctest.Provider, *oidcauth.Verifier) {
	t.Helper()

	provider := oidctest.New(t, testAudience)

	verifier, err := oidcauth.New(t.Context(), oidcauth.Options{
		Issuer: provider.Issuer(), Audience: testAudience, ClientID: testClientID, ReadOnlyIssuers: readOnlyIssuers,
	})
	if err != nil {
		t.Fatal(err)
	}

	return provider, verifier
}

// accessClaims returns the claims of a valid access token of provider for
// testSubject.
func accessClaims(provider *oidctest.Provider) map[string]any {
	c := provider.Claims()
	c[subClaim] = testSubject

	return c
}

// signTestToken signs claims with key under the key ID of the fake
// providers, so a token signed with another provider's key reaches the
// signature check.
func signTestToken(t *testing.T, key *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()

	return oidctest.TokenWith(t, jose.RS256, jose.JSONWebKey{Key: key, KeyID: "test-key"}, claims)
}

func TestAuthMiddleware(t *testing.T) {
	t.Parallel()

	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	provider, oidc := newTestOIDC(t)

	apiTokens := fakeAPITokens{testAPIToken: {ID: uuid.NewString(), Owner: testSubject, OwnerKind: tokens.OwnerUser}}

	handler := serveGin(authMiddleware(oidc, apiTokens, nil), func(c *gin.Context) {
		p, _ := principalFrom(c.Request.Context())
		writeJSON(c, http.StatusOK, map[string]any{subClaim: p.Subject})
	})

	with := func(mutate func(map[string]any)) map[string]any {
		c := accessClaims(provider)
		mutate(c)

		return c
	}

	signRSA := func(claims map[string]any) string { return provider.Token(t, claims) }
	signHMAC := func(secret []byte, claims map[string]any) string {
		return oidctest.TokenWith(t, jose.HS256, secret, claims)
	}

	pubDER, err := x509.MarshalPKIXPublicKey(&provider.Key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER})

	tests := []struct {
		name  string
		token string
		want  int
	}{
		{"oidc valid", signRSA(accessClaims(provider)), http.StatusOK},
		{"oidc wrong audience", signRSA(with(func(c map[string]any) { c["aud"] = "other" })), http.StatusUnauthorized},
		{"oidc wrong issuer", signRSA(with(func(c map[string]any) { c["iss"] = "https://evil.example" })), http.StatusUnauthorized},
		{"oidc expired", signRSA(with(func(c map[string]any) { c["exp"] = time.Now().Add(-time.Hour).Unix() })), http.StatusUnauthorized},
		{"oidc missing exp", signRSA(with(func(c map[string]any) { delete(c, "exp") })), http.StatusUnauthorized},
		{"oidc wrong key", signTestToken(t, otherKey, accessClaims(provider)), http.StatusUnauthorized},
		{"hmac shared secret", signHMAC([]byte("a-shared-secret-of-thirty-two-bytes"), accessClaims(provider)), http.StatusUnauthorized},
		{"hmac signed with public key", signHMAC(pubPEM, accessClaims(provider)), http.StatusUnauthorized},
		{"garbage", "not-a-jwt", http.StatusUnauthorized},
		{"api token valid", testAPIToken, http.StatusOK},
		{"api token unknown", "tmd_address_api_unknown", http.StatusUnauthorized},
		{"api token of another service", "tmd_tiles_api_test-secret", http.StatusUnauthorized},
		{"api token of before tmd-kit", "asv_test-secret", http.StatusUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
			req.Header.Set("Authorization", "Bearer "+tt.token)

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.want, rec.Body)
			}

			if tt.want == http.StatusOK {
				var body map[string]any
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}

				if body[subClaim] != testSubject {
					t.Fatalf("claims not passed to handler: %v", body)
				}
			}
		})
	}
}

func TestPrincipalKit(t *testing.T) {
	t.Parallel()

	expires := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	token := tokens.Token{ID: "t1", Owner: "service:tiles", OwnerKind: tokens.OwnerService, ExpiresAt: &expires}
	user := oidcauth.Principal{Subject: testSubject, ExpiresAt: expires}
	readOnly := oidcauth.Principal{Subject: testSubject, ReadOnly: true}

	tests := []struct {
		name       string
		p          principal
		wantOK     bool
		wantMethod kitauth.Method
		wantOIDC   bool
	}{
		{"oidc user", principal{Subject: testSubject, OIDC: &user}, true, kitauth.MethodOIDC, true},
		{"read-only oidc", principal{Subject: testSubject, OIDC: &readOnly, ReadOnly: true}, true, kitauth.MethodOIDC, false},
		{"api token", principal{Subject: token.Owner, APIToken: &token}, true, kitauth.MethodAPIToken, false},
		{"proxy client", principal{Subject: "client", ReadOnly: true}, false, "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			kp, ok := tt.p.kit()
			if ok != tt.wantOK || kp.Method != tt.wantMethod || kp.IsOIDC() != tt.wantOIDC {
				t.Fatalf("kit() = %+v, %v; want method %q, ok %v, IsOIDC %v", kp, ok, tt.wantMethod, tt.wantOK, tt.wantOIDC)
			}

			if ok && kp.Subject != tt.p.Subject {
				t.Errorf("kit() subject = %q, want %q", kp.Subject, tt.p.Subject)
			}

			if tt.wantMethod == kitauth.MethodAPIToken && (!kp.ExpiresAt.Equal(expires) || kp.TokenID != token.ID) {
				t.Errorf("kit() = %+v, want token %q expiring %v", kp, token.ID, expires)
			}
		})
	}
}

func TestAuthFailuresLimited(t *testing.T) {
	t.Parallel()

	provider, oidc := newTestOIDC(t)
	handler := NewHandler(Config{
		OIDC: oidc,
		AuthFailures: kitauth.NewFailureLimiter(kitauth.FailureConfig{PerMinute: 2}, func(*http.Request) (netip.Addr, bool) {
			return netip.MustParseAddr("203.0.113.7"), true
		}),
	}, nil, nil, nil, nil, nil)

	valid := provider.Token(t, accessClaims(provider))

	for _, tt := range []struct {
		name, token string
		want        int
	}{
		{"valid", valid, http.StatusOK},
		{"first guess", "guess-1", http.StatusUnauthorized},
		{"second guess", "guess-2", http.StatusUnauthorized},
		{"third guess", "guess-3", http.StatusTooManyRequests},
		{"valid again", valid, http.StatusOK},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer "+tt.token)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != tt.want {
			t.Errorf("%s: status = %d, want %d (body %s)", tt.name, rec.Code, tt.want, rec.Body)
		}
	}
}
