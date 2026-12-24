package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
)

// HealthPathPrefixes are the probe paths.
var HealthPathPrefixes = []string{"/health/", "/api/health/"}

// SecurityHeaders hardens API responses. The API never serves a page, so its
// policy forbids everything; the web app's own headers come from its server.
func SecurityHeaders(https bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		h := c.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-site")
		h.Set("Cache-Control", "no-store")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

// ErrTooLarge answers a body over the limit.
var ErrTooLarge = apierr.New(http.StatusRequestEntityTooLarge, "body_too_large", "the request body is too large")

// BodyLimit bounds request bodies. A declared length over the limit is refused
// at once; anything else is cut off while reading. larger raises the limit for
// single routes, by gin path.
func BodyLimit(limit int64, larger map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := max(limit, larger[c.FullPath()])
		if c.Request.ContentLength > limit {
			apierr.Respond(c, ErrTooLarge)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
