package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/logout"
	"nilswitt.dev/tmd-kit/oidcauth"
)

// maxLogoutRequestBytes caps the body of a request that stays
// unauthenticated until its logout token is verified.
const maxLogoutRequestBytes = 64 << 10

// LogoutReceiver verifies a back-channel logout token and applies the logout
// it announces (logout.Service). Errors wrap logout.ErrInvalid for a token
// that is not accepted.
type LogoutReceiver interface {
	BackchannelLogout(ctx context.Context, rawToken string) error
}

// TokenRevocations tells which access tokens a sign-out at the provider
// revoked (logout.Service).
type TokenRevocations interface {
	Revoked(subject, sid string, issuedAt time.Time) bool
}

// errSignedOut rejects an OIDC token a back-channel logout revoked.
var errSignedOut = errors.New("token revoked: the user signed out")

// handleBackchannelLogout serves POST /auth/backchannel-logout (OpenID
// Connect Back-Channel Logout 1.0). The provider calls it when a user's
// session there ends; the logout token is the only authentication. As the
// spec requires, it answers 200 or 400 with an OAuth-style JSON error,
// neither cacheable.
func handleBackchannelLogout(logouts LogoutReceiver) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Cache-Control", "no-store")

		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxLogoutRequestBytes)

		rawToken := c.Request.PostFormValue("logout_token")
		if rawToken == "" {
			writeLogoutError(c, "invalid_request", "missing logout_token")
			return
		}

		err := logouts.BackchannelLogout(c.Request.Context(), rawToken)

		switch {
		case err == nil:
			c.Status(http.StatusOK)
		case errors.Is(err, logout.ErrInvalid):
			slog.WarnContext(c.Request.Context(), "back-channel logout token rejected", "error", err)
			writeLogoutError(c, "invalid_request", "invalid logout_token")
		default:
			slog.ErrorContext(c.Request.Context(), "back-channel logout failed", "error", err)
			writeLogoutError(c, "server_error", "the logout could not be applied")
		}
	}
}

func writeLogoutError(c *gin.Context, code, description string) {
	writeJSON(c, http.StatusBadRequest, map[string]string{"error": code, "error_description": description})
}

// tokenRevoked reports whether a back-channel logout revoked the OIDC token
// of p; nil (not an OIDC token) never is.
func tokenRevoked(revoked TokenRevocations, p *oidcauth.Principal) bool {
	if revoked == nil || p == nil {
		return false
	}

	return revoked.Revoked(p.Subject, p.SID, p.IssuedAt)
}
