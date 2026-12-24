package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-address/internal/domain"
	collectors "nilswitt.dev/tmd-address/internal/usecase/collectors"
)

const (
	cnHeader    = "X-SSL-Client-CN"
	certUser    = "alice"
	certEmail   = "alice@example.com"
	certSubject = "alice-sub"
	certGroup   = "admins"
	failingUser = "failing"
	trustedPeer = "10.1.2.3:4567"

	ownOrigin    = "https://address.example"
	listedOrigin = "https://app.example"
	otherOrigin  = "https://evil.example"
)

// fakeUsers knows only alice, and keeps the sign-ins it is told of.
type fakeUsers struct {
	recorded []domain.User
}

func (f *fakeUsers) RecordSignIn(_ context.Context, u domain.User) error {
	f.recorded = append(f.recorded, u)
	return nil
}

func (f *fakeUsers) FindByUsername(_ context.Context, username string) (domain.User, error) {
	if username == failingUser {
		return domain.User{}, errors.New("database down")
	}

	return f.find(username, certUser)
}

func (f *fakeUsers) FindByEmail(_ context.Context, email string) (domain.User, error) {
	return f.find(email, certEmail)
}

func (*fakeUsers) find(got, want string) (domain.User, error) {
	if got != want {
		return domain.User{}, domain.ErrNotFound
	}

	return domain.User{Subject: certSubject, Username: certUser, Email: certEmail, Groups: []string{certGroup}}, nil
}

func testCertificates(t *testing.T) proxyauth.Authenticator {
	t.Helper()

	certificates, err := proxyauth.New(proxyauth.Config{
		Header:         cnHeader,
		TrustedProxies: proxyauth.Prefixes{netip.MustParsePrefix("10.0.0.0/8")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}

	return certificates
}

func TestCertificates(t *testing.T) {
	t.Parallel()

	handler, iss := readOnlyTestHandler(t, testCertificates(t), &fakeUsers{})
	token := iss.sign(iss.main, iss.mainKey, testAudience)

	tests := []struct {
		name, method, path, remote, cn, token string
		want                                  int
		wantSubject                           string
	}{
		{"reads", http.MethodGet, pathCities, trustedPeer, certUser, "", http.StatusOK, certSubject},
		{"writes", http.MethodPost, pathStreets, trustedPeer, certUser, "", http.StatusOK, certSubject},
		{"unknown name", http.MethodGet, pathCities, trustedPeer, "mallory", "", http.StatusUnauthorized, ""},
		{"lookup fails", http.MethodGet, pathCities, trustedPeer, failingUser, "", http.StatusInternalServerError, ""},
		{"untrusted peer", http.MethodGet, pathCities, "192.0.2.1:4567", certUser, "", http.StatusUnauthorized, ""},
		{"no client named", http.MethodGet, pathCities, trustedPeer, "  ", "", http.StatusUnauthorized, ""},
		{"bearer token wins", http.MethodPost, pathStreets, trustedPeer, certUser, token, http.StatusOK, testSubject},
		{"rejected bearer token doesn't fall back", http.MethodGet, pathCities, trustedPeer, certUser, "invalid", http.StatusUnauthorized, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil)
			req.RemoteAddr = tt.remote
			req.Header.Set(cnHeader, tt.cn)

			if tt.token != "" {
				req.Header.Set("Authorization", "Bearer "+tt.token)
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tt.want, rec.Body)
			}

			if got := rec.Header().Get("X-Subject"); got != tt.wantSubject {
				t.Fatalf("subject = %q, want %q", got, tt.wantSubject)
			}
		})
	}
}

// TestCertificates_Rights checks the match by email, and that a certificate
// brings its user's groups but doesn't manage tokens.
func TestCertificates_Rights(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		match proxyauth.Match
		cn    string
		group string
		want  int
	}{
		{"admin", proxyauth.MatchUsername, certUser, certGroup, http.StatusOK},
		{"no admin", proxyauth.MatchUsername, certUser, "others", http.StatusForbidden},
		{"by email", proxyauth.MatchEmail, certEmail, certGroup, http.StatusOK},
		{"a username is no email", proxyauth.MatchEmail, certUser, certGroup, http.StatusUnauthorized},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := serveGin(certificateMiddleware(testCertificates(t), tt.match, &fakeUsers{}), requireAdminGroup(tt.group), func(c *gin.Context) {
				if p, _ := principalFrom(c.Request.Context()); p.CertificateUser == nil {
					t.Error("no certificate user")
				} else if _, ok := p.kit(); ok {
					t.Error("a certificate must not reach the token routes")
				}

				c.Status(http.StatusOK)
			})

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
			req.RemoteAddr = trustedPeer
			req.Header.Set(cnHeader, tt.cn)

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d (body %s)", rec.Code, tt.want, rec.Body)
			}
		})
	}
}

func TestRecordSignIns(t *testing.T) {
	t.Parallel()

	users := &fakeUsers{}
	handler, iss := readOnlyTestHandler(t, proxyauth.Authenticator{}, users)

	for _, token := range []string{
		iss.sign(iss.readOnly, iss.readOnlyKey, testReadOnlyAudience),
		iss.sign(iss.main, iss.mainKey, testAudience),
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, pathStreets, nil)
		req.Header.Set("Authorization", "Bearer "+token)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d (body %s)", rec.Code, rec.Body)
		}
	}

	if len(users.recorded) != 1 || users.recorded[0].Subject != testSubject {
		t.Errorf("recorded %+v, want only the full-access token's user", users.recorded)
	}
}

func TestMe(t *testing.T) {
	t.Parallel()

	handler := NewHandler(Config{Certificates: testCertificates(t), Users: &fakeUsers{}}, nil, nil, nil, nil, nil)

	for cn, want := range map[string]struct {
		status int
		body   string
	}{
		certUser:  {http.StatusOK, `{"name":"alice"}`},
		"mallory": {http.StatusUnauthorized, `{"error":"unknown client certificate user"}`},
		"":        {http.StatusUnauthorized, `{"error":"missing Authorization header"}`},
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/me", nil)
		req.RemoteAddr = trustedPeer
		req.Header.Set(cnHeader, cn)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if got := strings.TrimSpace(rec.Body.String()); rec.Code != want.status || got != want.body {
			t.Errorf("CN %q: %d %s, want %d %s", cn, rec.Code, got, want.status, want.body)
		}
	}
}

// TestCertificates_WebSocket checks that a certificate opens the collector
// events, only from a site listed by name, and no other route's WebSocket.
func TestCertificates_WebSocket(t *testing.T) {
	t.Parallel()

	runner := collectors.NewRunner(nil, nil, collectors.Config{})

	for _, tt := range []struct {
		name, path, cn, origin, token, cors string
		want                                int
	}{
		{"own site", collectorEventsPath, certUser, ownOrigin, "", "", http.StatusSwitchingProtocols},
		{"own site with any origin allowed", collectorEventsPath, certUser, ownOrigin, "", "*", http.StatusSwitchingProtocols},
		{"listed site", collectorEventsPath, certUser, listedOrigin, "", "*," + listedOrigin, http.StatusSwitchingProtocols},
		{"no browser", collectorEventsPath, certUser, "", "", "", http.StatusSwitchingProtocols},
		{"other site", collectorEventsPath, certUser, otherOrigin, "", listedOrigin, http.StatusForbidden},
		{"any origin is no name", collectorEventsPath, certUser, otherOrigin, "", "*", http.StatusForbidden},
		{"a pattern is no name", collectorEventsPath, certUser, otherOrigin, "", "https://*", http.StatusForbidden},
		{"opaque origin", collectorEventsPath, certUser, "null", "", "*", http.StatusForbidden},
		{"unknown name", collectorEventsPath, "mallory", ownOrigin, "", "", http.StatusUnauthorized},
		{"no client named", collectorEventsPath, "", ownOrigin, "", "", http.StatusUnauthorized},
		{"rejected token doesn't fall back", collectorEventsPath, certUser, ownOrigin, "invalid", "", http.StatusUnauthorized},
		{"other route", "/api/me", certUser, ownOrigin, "", "", http.StatusUnauthorized},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler := NewHandler(Config{
				Certificates: testCertificates(t), Users: &fakeUsers{}, CORSAllowedOrigins: tt.cors,
				Collectors: CollectorConfig{Runner: runner, AdminGroup: certGroup},
			}, nil, nil, nil, nil, nil)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.RemoteAddr = trustedPeer
				handler.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)

			protocols := []string{eventsProtocol}
			if tt.token != "" {
				protocols = append(protocols, tokenProtocolPrefix+tt.token)
			}

			header := http.Header{cnHeader: {tt.cn}}
			if tt.origin != "" {
				header.Set("Origin", tt.origin)
			}

			conn, res, err := websocket.Dial(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http")+tt.path,
				&websocket.DialOptions{Subprotocols: protocols, HTTPHeader: header, Host: "address.example"})
			if res == nil {
				t.Fatal(err)
			}

			if res.Body != nil { // nil after a successful handshake
				_ = res.Body.Close()
			}

			if conn != nil {
				defer func() { _ = conn.CloseNow() }()
			}

			if res.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", res.StatusCode, tt.want)
			}
		})
	}
}
