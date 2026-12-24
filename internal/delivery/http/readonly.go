package http

import (
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"nilswitt.dev/tmd-kit/instance"
)

// readOnlyRoutes are the path prefixes a read-only principal may GET: the
// address lookups. Token, collector and bulk routes stay out of reach.
var readOnlyRoutes = []string{
	"/api/streets",
	"/api/house-numbers",
	"/api/cities",
	"/api/districts",
	"/api/geo-objects",
	"/api/reverse",
	"/api/addresses/search",
	"/api/suggest",
}

// readOnlyAllowed reports whether a read-only principal may make r.
func readOnlyAllowed(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}

	// Cleaned, so "/api/streets/../tokens" counts as "/api/tokens" even
	// though the router would not match it.
	p := path.Clean(r.URL.Path)

	return slices.ContainsFunc(readOnlyRoutes, func(prefix string) bool {
		return p == prefix || strings.HasPrefix(p, prefix+"/")
	})
}

// requireReadAccess answers 403 to a read-only principal's requests other
// than looking addresses up.
func requireReadAccess(c *gin.Context) {
	if p, ok := principalFrom(c.Request.Context()); ok && p.ReadOnly && !readOnlyAllowed(c.Request) {
		writeError(c, http.StatusForbidden, "this token may only look addresses up")
	}
}

// refuseWrites answers 403 to everything but reads, at a read-only cache.
func refuseWrites(c *gin.Context) {
	read := false

	instance.RefuseWrites(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { read = true }), nil).ServeHTTP(c.Writer, c.Request)

	if !read {
		c.Abort()
	}
}
