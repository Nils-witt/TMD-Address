package http

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"nilswitt.dev/tmd-address/internal/domain"

	"github.com/gin-gonic/gin"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	collectors "nilswitt.dev/tmd-address/internal/usecase/collectors"
)

const (
	collectorEventsPath = "/api/collector-events"

	// eventsProtocol is the WebSocket subprotocol of /api/collector-events.
	// The client offers it next to its token, and the server picks it:
	// browsers fail a handshake that picks none of the offered ones, and
	// picking the token would echo it back.
	eventsProtocol = "address-serv.v1"
	// tokenProtocolPrefix marks the subprotocol that carries the bearer
	// token, since browsers can't set an Authorization header on a WebSocket.
	tokenProtocolPrefix = "bearer."

	// eventsPingInterval keeps proxies from closing an idle connection and
	// notices a peer that is gone without closing it.
	eventsPingInterval = 30 * time.Second
	eventsWriteTimeout = 10 * time.Second

	// certificateStreamLifetime is how long a client certificate's connection
	// lasts. Reconnecting checks again that the user is not disabled and still
	// an administrator, as an access token's expiry does.
	certificateStreamLifetime = 15 * time.Minute

	// statusSessionExpired closes the connection when the token it was
	// opened with expires, or a certificate's connection has lasted
	// certificateStreamLifetime; the client reconnects.
	statusSessionExpired websocket.StatusCode = 4001
)

var errFellBehind = errors.New("fell behind")

// collectorEvent is a message on /api/collector-events.
type collectorEvent struct {
	// Type is "run": a run started, changed phase, saved more of its log,
	// or ended.
	Type string              `json:"type"`
	Run  domain.CollectorRun `json:"run"`
}

// isWebSocketUpgrade reports whether r is a WebSocket handshake.
func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

// webSocketToken returns the bearer token a WebSocket handshake carries as
// the subprotocol "bearer.<token>".
func webSocketToken(r *http.Request) (string, bool) {
	if !isWebSocketUpgrade(r) {
		return "", false
	}

	for _, header := range r.Header.Values("Sec-WebSocket-Protocol") {
		for proto := range strings.SplitSeq(header, ",") {
			token, ok := strings.CutPrefix(strings.TrimSpace(proto), tokenProtocolPrefix)
			if ok && token != "" {
				return token, true
			}
		}
	}

	return "", false
}

// eventsAcceptOptions says from which sites p may open the event stream.
// Origin checks guard against pages riding on credentials the browser adds by
// itself. A token is sent explicitly, as on every other route, whose CORS
// policy lets any origin call them. A client certificate is added by the
// browser: it needs this server's own origin or one listed by name.
func eventsAcceptOptions(p principal, allowedOrigins []string) *websocket.AcceptOptions {
	opts := &websocket.AcceptOptions{Subprotocols: []string{eventsProtocol}}
	if p.CertificateUser == nil {
		opts.InsecureSkipVerify = true
		return opts
	}

	// OriginPatterns are globs, so "*" would let in any site.
	opts.OriginPatterns = slices.DeleteFunc(slices.Clone(allowedOrigins), func(origin string) bool {
		return !strings.Contains(origin, "://") || strings.ContainsAny(origin, `*?[\`)
	})

	return opts
}

// streamContext ends when the credentials p opened the stream with have to be
// checked again.
func streamContext(ctx context.Context, p principal) (context.Context, context.CancelFunc) {
	switch {
	case p.CertificateUser != nil:
		return context.WithTimeout(ctx, certificateStreamLifetime)
	case p.OIDC != nil && !p.OIDC.ExpiresAt.IsZero():
		return context.WithDeadline(ctx, p.OIDC.ExpiresAt)
	default:
		return context.WithCancel(ctx)
	}
}

// handleCollectorEvents pushes run updates over a WebSocket, so the UI can
// follow runs without polling. Updates missed while disconnected are not
// replayed: a client reloads the runs whenever it (re)connects.
func handleCollectorEvents(runner *collectors.Runner, revoked TokenRevocations, allowedOrigins []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, _ := principalFrom(c.Request.Context())

		// The server's read and write timeouts are meant for one request,
		// not for a connection that stays open.
		rc := http.NewResponseController(c.Writer)
		_ = rc.SetReadDeadline(time.Time{})
		_ = rc.SetWriteDeadline(time.Time{})

		conn, err := websocket.Accept(c.Writer, c.Request, eventsAcceptOptions(p, allowedOrigins))
		if err != nil {
			return // Accept has answered the handshake.
		}
		defer func() { _ = conn.CloseNow() }()

		if conn.Subprotocol() != eventsProtocol {
			_ = conn.Close(websocket.StatusPolicyViolation, "offer the subprotocol "+eventsProtocol)
			return
		}

		// The client sends nothing; reading only handles its pongs and close.
		ctx, cancel := streamContext(conn.CloseRead(c.Request.Context()), p)
		defer cancel()

		runs, unsubscribe := runner.Subscribe()
		defer unsubscribe()

		signedOut := func() bool { return tokenRevoked(revoked, p.OIDC) }
		err = sendCollectorEvents(ctx, conn, runs, signedOut)

		switch {
		case errors.Is(err, errSignedOut):
			_ = conn.Close(statusSessionExpired, "signed out")
		case errors.Is(err, errFellBehind):
			_ = conn.Close(websocket.StatusTryAgainLater, "fell behind; reconnect and reload")
		// Not err: a write that timed out wraps DeadlineExceeded too.
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			_ = conn.Close(statusSessionExpired, "session check due")
		}
	}
}

// sendCollectorEvents writes each run update to conn, pinging it while idle,
// until ctx ends, a write fails, the subscription is dropped, or signedOut
// reports at a ping that its token was revoked (errSignedOut).
func sendCollectorEvents(ctx context.Context, conn *websocket.Conn, runs <-chan domain.CollectorRun, signedOut func() bool) error {
	ping := time.NewTicker(eventsPingInterval)
	defer ping.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case run, ok := <-runs:
			if !ok {
				return errFellBehind
			}

			if err := writeWithTimeout(ctx, func(ctx context.Context) error {
				return wsjson.Write(ctx, conn, collectorEvent{Type: "run", Run: run})
			}); err != nil {
				return err
			}
		case <-ping.C:
			if signedOut() {
				return errSignedOut
			}

			if err := writeWithTimeout(ctx, conn.Ping); err != nil {
				return err
			}
		}
	}
}

func writeWithTimeout(ctx context.Context, write func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, eventsWriteTimeout)
	defer cancel()

	return write(ctx)
}
