package http

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-address/internal/infrastructure/postgres"
	"nilswitt.dev/tmd-kit/tokens/apitoken"
	"nilswitt.dev/tmd-kit/tokens/tokenhttp"
)

// TestAPITokenFlow creates an API token as an OIDC user, uses it, and revokes
// it, and issues a service account's token as an admin, through the full
// handler and tmd-kit's token routes against a real database.
func TestAPITokenFlow(t *testing.T) {
	t.Parallel()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	db, err := postgres.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(db.Close)

	if err := postgres.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	provider, oidc := newTestOIDC(t)

	limits := tokenhttp.Config{MaxLifetime: 24 * time.Hour, LoginMaxAge: 15 * time.Minute}
	handler := NewHandler(Config{OIDC: oidc, AdminGroup: adminGroup, TokenLimits: limits}, postgres.NewStreetStore(db), nil, nil, nil, apitoken.New(db, "address", nil))

	claims := provider.Claims()
	claims[subClaim] = "flow-" + uuid.NewString()
	userJWT := provider.Token(t, claims)
	claims[groupsClaim] = []string{adminGroup}
	adminJWT := provider.Token(t, claims)
	claims["auth_time"] = time.Now().Add(-time.Hour).Unix()
	oldJWT := provider.Token(t, claims)

	do := func(method, path, bearer, body string) *httptest.ResponseRecorder {
		t.Helper()

		var r io.Reader
		if body != "" {
			r = strings.NewReader(body)
		}

		req := httptest.NewRequestWithContext(t.Context(), method, path, r)
		req.Header.Set("Authorization", "Bearer "+bearer)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		return rec
	}

	expect := func(rec *httptest.ResponseRecorder, want int, step string) {
		t.Helper()

		if rec.Code != want {
			t.Fatalf("%s: status = %d, want %d (body %s)", step, rec.Code, want, rec.Body)
		}
	}

	rec := do(http.MethodPost, "/api/tokens", oldJWT, `{"name":"x"}`)
	expect(rec, http.StatusForbidden, "create long after the sign-in")

	if !strings.Contains(rec.Body.String(), tokenhttp.ProblemLoginRequired) {
		t.Errorf("old sign-in: body %s, want the type %s", rec.Body, tokenhttp.ProblemLoginRequired)
	}

	rec = do(http.MethodPost, "/api/tokens", userJWT, `{"name":"flow test"}`)
	expect(rec, http.StatusCreated, "create")

	var created struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(created.Token, "tmd_address_api_") {
		t.Fatalf("created token %q, want a tmd_address_api_ token", created.Token)
	}

	expect(do(http.MethodGet, "/api/streets", created.Token, ""), http.StatusOK, "use token")
	expect(do(http.MethodGet, "/api/tokens", created.Token, ""), http.StatusForbidden, "list with token")
	expect(do(http.MethodPost, "/api/tokens", created.Token, `{"name":"x"}`), http.StatusForbidden, "create with token")

	rec = do(http.MethodGet, "/api/tokens", userJWT, "")
	expect(rec, http.StatusOK, "list")

	if strings.Contains(rec.Body.String(), created.Token) {
		t.Fatal("list response contains the token secret")
	}

	expect(do(http.MethodDelete, "/api/tokens/"+created.ID, userJWT, ""), http.StatusNoContent, "revoke")
	expect(do(http.MethodGet, "/api/streets", created.Token, ""), http.StatusUnauthorized, "use revoked token")

	service := "/api/service-accounts/flow-" + strings.ToLower(uuid.NewString()[:8]) + "/tokens"
	expect(do(http.MethodPost, service, userJWT, `{"name":"x"}`), http.StatusForbidden, "service token as a user")
	expect(do(http.MethodPost, service, adminJWT, `{"name":"x"}`), http.StatusCreated, "service token as an admin")
}
