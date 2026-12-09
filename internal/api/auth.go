package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"nilswitt.dev/tmd-address/internal/store"
	"nilswitt.dev/tmd-kit/oidcauth"
)

type contextKey string

const principalContextKey contextKey = "principal"

var (
	errMissingAuthHeader   = errors.New("missing Authorization header")
	errMalformedAuthHeader = errors.New("authorization header must be in the form 'Bearer <token>'")
)

// principal is who a request was authenticated as.
type principal struct {
	// Subject is the OIDC "sub" of the user, or of the API token's owner.
	Subject string
	// Name is a display name for the user, for recording who owns a token.
	Name string
	// APITokenID is set when the request carried an API token rather than an
	// OIDC token.
	APITokenID *uuid.UUID
	// OIDC is the verified OIDC token's principal; nil for API tokens and
	// proxy-authenticated clients.
	OIDC *oidcauth.Principal
	// ReadOnly principals may only look addresses up (see readOnlyRoutes):
	// OIDC tokens from a read-only issuer, and clients a trusted proxy
	// authenticated.
	ReadOnly bool
}

// principalFrom returns the principal authMiddleware stored in ctx.
func principalFrom(ctx context.Context) (principal, bool) {
	p, ok := ctx.Value(principalContextKey).(principal)
	return p, ok
}

// TokenVerifier verifies the provider's access tokens (*oidcauth.Verifier).
type TokenVerifier interface {
	Verify(ctx context.Context, rawToken string) (oidcauth.Principal, error)
}

// apiTokenAuthenticator resolves an API token secret to its stored token.
type apiTokenAuthenticator interface {
	Authenticate(ctx context.Context, secret string) (store.APIToken, error)
}

// authMiddleware requires a bearer token on every request: either a JWT
// issued by the configured OpenID Connect provider, or an API token (told
// apart by store.APITokenPrefix). An OIDC token a back-channel logout revoked
// (revoked, nil for none) is refused.
func authMiddleware(verifier TokenVerifier, tokens apiTokenAuthenticator, revoked TokenRevocations) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Authenticated by a trusted proxy already.
		if _, ok := principalFrom(c.Request.Context()); ok {
			return
		}

		tokenString, err := bearerToken(c.Request)
		if err != nil {
			writeError(c, http.StatusUnauthorized, err.Error())
			return
		}

		var p principal
		if strings.HasPrefix(tokenString, store.APITokenPrefix) {
			p, err = apiTokenPrincipal(c.Request.Context(), tokens, tokenString)
		} else {
			p, err = oidcPrincipal(c.Request.Context(), verifier, tokenString)
			if err == nil && tokenRevoked(revoked, p.OIDC) {
				err = errSignedOut
			}
			// The response does not say why a token was rejected, so the
			// log has to, or a misconfigured issuer or audience looks
			// like any bad token. Expiry is routine and left out.
			var expired *oidc.TokenExpiredError
			if err != nil && !errors.As(err, &expired) {
				slog.WarnContext(c.Request.Context(), "OIDC token rejected", "error", err)
			}
		}

		if err != nil {
			writeError(c, http.StatusUnauthorized, "invalid or expired token")
			return
		}

		setPrincipal(c, p)
	}
}

// setPrincipal stores p in the request's context, where principalFrom finds
// it. The request context rather than c.Set, so code given only a
// context.Context, such as a store call, could see it too.
func setPrincipal(c *gin.Context, p principal) {
	c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), principalContextKey, p))
}

func oidcPrincipal(ctx context.Context, verifier TokenVerifier, tokenString string) (principal, error) {
	if verifier == nil {
		return principal{}, oidcauth.ErrUnauthenticated
	}

	op, err := verifier.Verify(ctx, tokenString)
	if err != nil {
		return principal{}, err
	}

	// A token without "sub" still authenticates; only owning API tokens
	// needs a subject (see requireTokenOwner).
	return principal{Subject: op.Subject, Name: displayName(op), OIDC: &op, ReadOnly: op.ReadOnly}, nil
}

func apiTokenPrincipal(ctx context.Context, tokens apiTokenAuthenticator, secret string) (principal, error) {
	if tokens == nil {
		return principal{}, store.ErrInvalidAPIToken
	}

	t, err := tokens.Authenticate(ctx, secret)
	if err != nil {
		if !errors.Is(err, store.ErrInvalidAPIToken) {
			slog.ErrorContext(ctx, "API token lookup failed", "error", err)
		}

		return principal{}, err
	}

	return principal{Subject: t.OwnerSub, Name: t.OwnerName, APITokenID: &t.ID}, nil
}

// displayName picks the most readable name claim present, falling back to sub.
func displayName(p oidcauth.Principal) string {
	for _, v := range []string{p.Username, p.Name, p.Email} {
		if v != "" {
			return v
		}
	}

	return p.Subject
}

func bearerToken(r *http.Request) (string, error) {
	header := r.Header.Get("Authorization")
	if header == "" {
		// Browsers can't set headers on a WebSocket handshake, so the UI
		// sends its token as a subprotocol instead.
		if token, ok := webSocketToken(r); ok {
			return token, nil
		}

		return "", errMissingAuthHeader
	}

	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return "", errMalformedAuthHeader
	}

	return token, nil
}
