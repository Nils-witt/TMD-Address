package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/logout"
)

const (
	testSID  = "sid-1"
	sidClaim = "sid"
)

// fakeLogoutReceiver records the token it gets and answers err.
type fakeLogoutReceiver struct {
	token string
	err   error
}

func (f *fakeLogoutReceiver) BackchannelLogout(_ context.Context, rawToken string) error {
	f.token = rawToken

	return f.err
}

type fakeRevocations struct{ subject, sid string }

func (f fakeRevocations) Revoked(subject, sid string, _ time.Time) bool {
	return subject == f.subject && (f.sid == "" || sid == f.sid)
}

func postLogout(t *testing.T, handler gin.HandlerFunc, token string) *httptest.ResponseRecorder {
	t.Helper()

	form := url.Values{}
	if token != "" {
		form.Set("logout_token", token)
	}

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/auth/backchannel-logout", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	w := httptest.NewRecorder()
	serveGin(handler).ServeHTTP(w, r)

	return w
}

// TestBackchannelLogout covers the answers of the endpoint. Verifying the
// logout token is logout.Service's job, tested in tmd-kit.
func TestBackchannelLogout(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		token      string
		err        error
		wantStatus int
		wantError  string
	}{
		{name: "applied", token: "logout-token", wantStatus: http.StatusOK},
		{name: "missing token", wantStatus: http.StatusBadRequest, wantError: "invalid_request"},
		{
			name: "rejected token", token: "logout-token", err: fmt.Errorf("%w: expired", logout.ErrInvalid),
			wantStatus: http.StatusBadRequest, wantError: "invalid_request",
		},
		{
			name: "not applied", token: "logout-token", err: errors.New("db down"),
			wantStatus: http.StatusBadRequest, wantError: "server_error",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			receiver := &fakeLogoutReceiver{err: tc.err}
			w := postLogout(t, handleBackchannelLogout(receiver), tc.token)

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", w.Code, tc.wantStatus, w.Body.String())
			}

			if w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", w.Header().Get("Cache-Control"))
			}

			if receiver.token != tc.token {
				t.Errorf("receiver got token %q, want %q", receiver.token, tc.token)
			}

			if tc.wantError != "" {
				assertLogoutError(t, w, tc.wantError)
			}
		})
	}
}

func assertLogoutError(t *testing.T, w *httptest.ResponseRecorder, want string) {
	t.Helper()

	var body struct {
		Error string `json:"error"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error != want {
		t.Fatalf("body %q, want error %q", w.Body.String(), want)
	}
}

func TestAuthMiddlewareRefusesRevokedTokens(t *testing.T) {
	t.Parallel()

	provider, verifier := newTestOIDC(t)
	handler := serveGin(authMiddleware(verifier, nil, fakeRevocations{subject: testSubject, sid: testSID}))

	access := func(sid string) string {
		c := accessClaims(provider)
		c[sidClaim] = sid

		return provider.Token(t, c)
	}

	tests := []struct {
		name string
		sid  string
		want int
	}{
		{name: "revoked session", sid: testSID, want: http.StatusUnauthorized},
		{name: "other session", sid: "sid-2", want: http.StatusOK},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/streets", nil)
			r.Header.Set("Authorization", "Bearer "+access(tc.sid))

			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)

			if w.Code != tc.want {
				t.Errorf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}
