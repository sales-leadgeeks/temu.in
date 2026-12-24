package auth

import (
	"strings"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
)

const UserContextKey = "user_claims"

func Middleware(secret string) gin.HandlerFunc {
	return func(c *gin.Context) {
		auth := c.GetHeader("Authorization")
		if auth == "" {
			apierr.Respond(c, apierr.Unauthenticated)
			return
		}
		parts := strings.SplitN(auth, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			apierr.Respond(c, apierr.Unauthenticated)
			return
		}

		claims, err := ParseToken(secret, parts[1])
		if err != nil {
			apierr.Respond(c, apierr.Unauthenticated)
			return
		}

		c.Set(UserContextKey, claims)
		c.Next()
	}
}

// RequireRole returns middleware that checks the JWT role claim
func RequireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		v, ok := c.Get(UserContextKey)
		if !ok {
			apierr.Respond(c, apierr.Forbidden)
			return
		}
		claims, ok := v.(*Claims)
		if !ok {
			apierr.Respond(c, apierr.Forbidden)
			return
		}
		if claims.Role != role {
			apierr.Respond(c, apierr.Forbidden)
			return
		}
		c.Next()
	}
}
