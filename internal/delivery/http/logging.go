package http

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// loggingMiddleware logs each request with its status and duration.
func loggingMiddleware(c *gin.Context) {
	start := time.Now()

	c.Next()

	slog.InfoContext(c.Request.Context(), "request",
		"method", c.Request.Method,
		"path", c.Request.URL.Path,
		"status", c.Writer.Status(),
		"duration", time.Since(start),
	)
}
