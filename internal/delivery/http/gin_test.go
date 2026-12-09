package http

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// serveGin serves handlers, in order, on a Gin engine for every method and
// path, so a test can drive middleware and handlers as one http.Handler.
func serveGin(handlers ...gin.HandlerFunc) http.Handler {
	engine := newEngine()
	engine.HandleMethodNotAllowed = false

	// Gin presets 404 before NoRoute; a handler that writes without setting
	// a status must still answer 200, as it would on a registered route.
	presetOK := func(c *gin.Context) { c.Status(http.StatusOK) }
	engine.NoRoute(append([]gin.HandlerFunc{presetOK}, handlers...)...)

	return engine
}
