package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nilswitt.dev/tmd-kit/oidcauth"
)

// adminGroup is the group the tests let manage collectors.
const adminGroup = "collector-admins"

func TestRequireAdminGroup(t *testing.T) {
	t.Parallel()

	tokenID := uuid.New()
	member := principal{OIDC: &oidcauth.Principal{Groups: []string{adminGroup}}}

	tests := []struct {
		name     string
		group    string
		p        principal
		wantCode int
		wantBody string
	}{
		{name: "member", group: adminGroup, p: member, wantCode: http.StatusOK},
		{name: "not configured", p: member, wantCode: http.StatusForbidden, wantBody: "set COLLECTOR_ADMIN_GROUP"},
		{name: "not a member", group: adminGroup, p: principal{OIDC: &oidcauth.Principal{Groups: []string{"users"}}}, wantCode: http.StatusForbidden, wantBody: "membership in the group"},
		{name: "API token", group: adminGroup, p: principal{APITokenID: &tokenID}, wantCode: http.StatusForbidden, wantBody: "API tokens"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := serveGin(requireAdminGroup(tt.group))

			ctx := context.WithValue(t.Context(), principalContextKey, tt.p)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/collectors", nil))

			if rec.Code != tt.wantCode || !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("response = %d %s, want %d containing %q", rec.Code, rec.Body, tt.wantCode, tt.wantBody)
			}
		})
	}
}

// apiClient sends authenticated requests to a handler and decodes replies.
type apiClient struct {
	t       *testing.T
	handler http.Handler
}

func (c apiClient) do(method, path, bearer, body string) *httptest.ResponseRecorder {
	c.t.Helper()

	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}

	req := httptest.NewRequestWithContext(c.t.Context(), method, path, r)
	req.Header.Set("Authorization", "Bearer "+bearer)

	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)

	return rec
}

// expect sends a request, fails the test unless it gets want, and decodes
// the reply into out, if not nil.
func (c apiClient) expect(method, path, bearer, body string, want int, out any) string {
	c.t.Helper()

	rec := c.do(method, path, bearer, body)
	if rec.Code != want {
		c.t.Fatalf("%s %s: status = %d, want %d (body %s)", method, path, rec.Code, want, rec.Body)
	}

	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			c.t.Fatalf("%s %s: decode %s: %v", method, path, rec.Body, err)
		}
	}

	return rec.Body.String()
}
