package http

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/proxyauth"

	"nilswitt.dev/tmd-address/internal/domain"
)

// Users are the users who signed in here (*postgres.UserStore).
type Users interface {
	// RecordSignIn stores what an access token says of its user.
	RecordSignIn(ctx context.Context, u domain.User) error
	// FindByUsername and FindByEmail return the user a client certificate
	// names, or domain.ErrNotFound.
	FindByUsername(ctx context.Context, username string) (domain.User, error)
	FindByEmail(ctx context.Context, email string) (domain.User, error)
}

// certificateMiddleware authenticates a request without a bearer token as the
// user named by the client certificate a trusted proxy verified, with all their
// rights. A name that is no user's is refused. handleCollectorEvents, which
// checks the Origin header, is the only WebSocket that certificates open.
func certificateMiddleware(certificates proxyauth.Authenticator, match proxyauth.Match, users Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		name, ok := certificateName(certificates, c)
		if !ok {
			return
		}

		ctx := c.Request.Context()

		u, err := findCertificateUser(ctx, users, match, name)
		if errors.Is(err, domain.ErrNotFound) {
			slog.WarnContext(ctx, "rejected a client certificate that names no user")
			writeError(c, http.StatusUnauthorized, "unknown client certificate user")

			return
		}

		if err != nil {
			slog.ErrorContext(ctx, "failed to look up the user of a client certificate", "error", err)
			writeError(c, http.StatusInternalServerError, "failed to check client certificate")

			return
		}

		setPrincipal(c, principal{Subject: u.Subject, Name: userDisplayName(u), CertificateUser: &u})
	}
}

func certificateName(certificates proxyauth.Authenticator, c *gin.Context) (string, bool) {
	if c.FullPath() != collectorEventsPath || !isWebSocketUpgrade(c.Request) {
		return certificates.CommonName(c.Request)
	}

	// A token wins here too, and a rejected one doesn't fall back.
	if _, ok := webSocketToken(c.Request); ok {
		return "", false
	}

	return certificates.CommonNameForWebSocket(c.Request)
}

func findCertificateUser(ctx context.Context, users Users, match proxyauth.Match, name string) (domain.User, error) {
	switch {
	case users == nil:
		return domain.User{}, domain.ErrNotFound
	case match == proxyauth.MatchEmail:
		return users.FindByEmail(ctx, name)
	default:
		return users.FindByUsername(ctx, name)
	}
}

func userDisplayName(u domain.User) string {
	return cmp.Or(u.Username, u.Name, u.Email, u.Subject)
}

// recordSignIns stores the user of every full-access OIDC token, for the
// certificates that name them. An issuer whose tokens may only read doesn't get
// to say whose certificate is whose. A failure is only logged: it doesn't
// concern the request.
func recordSignIns(users Users) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()

		p, _ := principalFrom(ctx)
		if users == nil || p.OIDC == nil || p.ReadOnly {
			return
		}

		err := users.RecordSignIn(ctx, domain.User{
			Subject: p.OIDC.Subject, Username: p.OIDC.Username, Email: p.OIDC.Email, Name: p.OIDC.Name,
			Groups: p.OIDC.Groups, SignedInAt: p.OIDC.IssuedAt,
		})
		if err != nil {
			slog.ErrorContext(ctx, "failed to record a sign-in", "error", err)
		}
	}
}
