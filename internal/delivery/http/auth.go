package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gin-gonic/gin"

	kitauth "nilswitt.dev/tmd-kit/auth"
	"nilswitt.dev/tmd-kit/oidcauth"
	"nilswitt.dev/tmd-kit/tokens"

	"nilswitt.dev/tmd-address/internal/domain"
)

type contextKey string

const principalContextKey contextKey = "principal"

// legacyTokenPrefix starts the API tokens of before tmd-kit, which are
// refused like any unknown token but not logged as a bad OIDC token.
const legacyTokenPrefix = "asv_"

var (
	errMissingAuthHeader   = errors.New("missing Authorization header")
	errMalformedAuthHeader = errors.New("authorization header must be in the form 'Bearer <token>'")
)

// principal is who a request was authenticated as.
type principal struct {
	// Subject is the OIDC "sub" of the user, or of the API token's owner.
	Subject string
	// Name is a display name for the user, recorded as who started a
	// collector run; an API token's owner for a token.
	Name string
	// APIToken is set when the request carried a static API token rather
	// than an OIDC token.
	APIToken *tokens.Token
	// OIDC is the verified OIDC token's principal; nil for API tokens and
	// client certificates.
	OIDC *oidcauth.Principal
	// CertificateUser is the user a client certificate names; nil for
	// tokens.
	CertificateUser *domain.User
	// ReadOnly principals may only look addresses up (see readOnlyRoutes):
	// OIDC tokens from a read-only issuer.
	ReadOnly bool
}

// inGroup reports whether p is in group: as the access token says, or for a
// client certificate as the user's newest one did. API tokens carry no groups.
func (p principal) inGroup(group string) bool {
	switch {
	case p.OIDC != nil:
		return p.OIDC.InGroup(group)
	case p.CertificateUser != nil:
		return slices.Contains(p.CertificateUser.Groups, group)
	default:
		return false
	}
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

// apiTokenAuthenticator resolves an API token to its stored token
// (*apitoken.Service).
type apiTokenAuthenticator interface {
	Authenticate(ctx context.Context, raw string) (tokens.Token, error)
}

// authMiddleware requires a bearer token on every request: either a JWT
// issued by the configured OpenID Connect provider, or a tmd-kit API token
// ("tmd_address_api_…", told apart by tokens.IsToken). An OIDC token a back-channel logout revoked
// (revoked, nil for none) is refused.
func authMiddleware(verifier TokenVerifier, apiTokens apiTokenAuthenticator, revoked TokenRevocations) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Authenticated by a client certificate already.
		if _, ok := principalFrom(c.Request.Context()); ok {
			return
		}

		tokenString, err := bearerToken(c.Request)
		if err != nil {
			writeError(c, http.StatusUnauthorized, err.Error())
			return
		}

		var p principal
		if tokens.IsToken(tokenString) || strings.HasPrefix(tokenString, legacyTokenPrefix) {
			p, err = apiTokenPrincipal(c.Request.Context(), apiTokens, tokenString)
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
// context.Context, such as a store call, could see it too. The tmd-kit
// principal goes along for the token routes (tokenhttp); a client
// certificate gets none, so they refuse it.
func setPrincipal(c *gin.Context, p principal) {
	ctx := context.WithValue(c.Request.Context(), principalContextKey, p)
	if kp, ok := p.kit(); ok {
		ctx = kitauth.WithPrincipal(ctx, kp)
	}

	c.Request = c.Request.WithContext(ctx)
}

// kit returns p as a tmd-kit principal.
func (p principal) kit() (kitauth.Principal, bool) {
	switch {
	case p.APIToken != nil:
		kp := kitauth.Principal{
			Method: kitauth.MethodAPIToken, Subject: p.APIToken.Owner, OwnerKind: p.APIToken.OwnerKind, TokenID: p.APIToken.ID,
		}
		if p.APIToken.ExpiresAt != nil {
			kp.ExpiresAt = *p.APIToken.ExpiresAt
		}

		return kp, true
	case p.OIDC != nil:
		return kitauth.Principal{
			Method: kitauth.MethodOIDC, Subject: p.Subject, OwnerKind: tokens.OwnerUser,
			ReadOnly: p.ReadOnly, OIDC: p.OIDC, ExpiresAt: p.OIDC.ExpiresAt,
		}, true
	default:
		return kitauth.Principal{}, false
	}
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
	// needs a subject.
	return principal{Subject: op.Subject, Name: displayName(op), OIDC: &op, ReadOnly: op.ReadOnly}, nil
}

func apiTokenPrincipal(ctx context.Context, apiTokens apiTokenAuthenticator, raw string) (principal, error) {
	if apiTokens == nil {
		return principal{}, tokens.ErrUnauthenticated
	}

	t, err := apiTokens.Authenticate(ctx, raw)
	if err != nil {
		if !errors.Is(err, tokens.ErrUnauthenticated) {
			slog.ErrorContext(ctx, "API token lookup failed", "error", err)
		}

		return principal{}, err
	}

	return principal{Subject: t.Owner, Name: t.Owner, APIToken: &t}, nil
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
