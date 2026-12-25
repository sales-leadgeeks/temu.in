package auth

import (
	"strings"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

const UserContextKey = "user_claims"

// Middleware requires a valid access token and stores its Claims.
func (s *Service) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
		if !strings.EqualFold(scheme, "Bearer") || token == "" {
			apierr.Respond(c, apierr.Unauthenticated)
			return
		}
		claims, err := s.Authenticate(c.Request.Context(), token)
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		c.Set(UserContextKey, claims)
		c.Next()
	}
}

// RequireRole rejects callers whose account does not have the role.
func RequireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := RequireClaims(c)
		if !ok {
			return
		}
		if claims.NeedsTwoFactor && role == models.RoleAdmin {
			apierr.Respond(c, ErrTwoFactorSetup)
			return
		}
		if claims.Role != role {
			apierr.Respond(c, apierr.Forbidden)
			return
		}
		c.Next()
	}
}
