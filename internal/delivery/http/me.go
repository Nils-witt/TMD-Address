package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// callerView is who a request was authenticated as.
type callerView struct {
	Name string `json:"name"`
}

// registerMeRoutes serves GET /api/me, by which the web UI finds out whether
// the browser's client certificate signs a user in.
func registerMeRoutes(rg gin.IRouter) {
	get(rg, "/api/me", func(c *gin.Context) {
		p, _ := principalFrom(c.Request.Context())
		// It depends on more than the URL: the token, or the certificate.
		c.Header("Cache-Control", "no-store")
		writeJSON(c, http.StatusOK, callerView{Name: p.Name})
	})
}
