package api

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"

	"nilswitt.dev/tmd-address/internal/store"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/oidcauth/oidctest"
)

// fakeAPITokens authenticates the secrets it holds as keys.
type fakeAPITokens map[string]store.APIToken

func (f fakeAPITokens) Authenticate(_ context.Context, secret string) (store.APIToken, error) {
	t, ok := f[secret]
	if !ok {
		return store.APIToken{}, store.ErrInvalidAPIToken
	}

	return t, nil
}

const (
	testAPIToken = store.APITokenPrefix + "test-secret"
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

	tokens := fakeAPITokens{testAPIToken: {ID: uuid.New(), OwnerSub: testSubject, OwnerName: "User One"}}

	handler := serveGin(authMiddleware(oidc, tokens, nil), func(c *gin.Context) {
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
		{"api token unknown", store.APITokenPrefix + "unknown", http.StatusUnauthorized},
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

func TestRequireTokenOwner(t *testing.T) {
	t.Parallel()

	tokenID := uuid.New()

	tests := []struct {
		name      string
		principal *principal
		want      int
	}{
		{"oidc user", &principal{Subject: testSubject}, http.StatusOK},
		{"api token", &principal{Subject: testSubject, APITokenID: &tokenID}, http.StatusForbidden},
		{"oidc without subject", &principal{}, http.StatusForbidden},
		{"unauthenticated", nil, http.StatusForbidden},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := t.Context()
			if tt.principal != nil {
				ctx = context.WithValue(ctx, principalContextKey, *tt.principal)
			}

			req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/tokens", nil)
			rec := httptest.NewRecorder()

			serveGin(func(c *gin.Context) {
				if _, ok := requireTokenOwner(c); ok {
					c.Status(http.StatusOK)
				}
			}).ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}

func TestCreateAPITokenRequestValidate(t *testing.T) {
	t.Parallel()

	now := time.Now()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)

	tests := []struct {
		name    string
		req     createAPITokenRequest
		wantErr bool
	}{
		{"name only", createAPITokenRequest{Name: " ci "}, false},
		{"future expiry", createAPITokenRequest{Name: "ci", ExpiresAt: &future}, false},
		{"blank name", createAPITokenRequest{Name: "  "}, true},
		{"long name", createAPITokenRequest{Name: strings.Repeat("x", maxAPITokenNameLen+1)}, true},
		{"past expiry", createAPITokenRequest{Name: "ci", ExpiresAt: &past}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := tt.req.validate(now); (err != nil) != tt.wantErr {
				t.Fatalf("validate() = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
