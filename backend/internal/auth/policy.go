package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

// ErrProviderNotFound answers requests for a provider that does not exist.
var ErrProviderNotFound = apierr.New(http.StatusNotFound, "provider_not_found", "provider not found")

// ActingAsAdminKey holds what an administrator changes on somebody else's
// behalf. The audit log reads it.
const ActingAsAdminKey = "acting_as_admin"

// ProviderLookup is the smallest dependency needed to authorize a provider
// scoped action. Keeping the policy here prevents each feature package from
// implementing subtly different ownership checks.
type ProviderLookup interface {
	GetProvider(id string) (*models.ServiceProvider, error)
}

// ClaimsFromContext returns the authenticated claims placed on the request by
// Middleware. It intentionally does not write a response so callers can use
// it in non-HTTP policy code as well.
func ClaimsFromContext(c *gin.Context) (*Claims, bool) {
	v, ok := c.Get(UserContextKey)
	if !ok {
		return nil, false
	}
	claims, ok := v.(*Claims)
	return claims, ok && claims != nil
}

// RequireClaims is ClaimsFromContext for handlers: it answers 401 when the
// request is anonymous.
func RequireClaims(c *gin.Context) (*Claims, bool) {
	claims, ok := ClaimsFromContext(c)
	if !ok {
		apierr.Respond(c, apierr.Unauthenticated)
	}
	return claims, ok
}

// RequireProviderAccess authorizes a provider owner or an administrator for a
// provider-scoped resource. The provider is loaded before the role override so
// an administrator cannot mutate a resource under a nonexistent provider.
func RequireProviderAccess(c *gin.Context, providerID string, lookup ProviderLookup) bool {
	claims, ok := ClaimsFromContext(c)
	if !ok {
		apierr.Respond(c, apierr.Unauthenticated)
		return false
	}
	if lookup == nil {
		apierr.Respond(c, apierr.Internal)
		return false
	}

	provider, err := lookup.GetProvider(providerID)
	if err != nil || provider == nil {
		apierr.Respond(c, ErrProviderNotFound)
		return false
	}
	if provider.UserID == claims.UserID {
		return true
	}
	if claims.Role == models.RoleAdmin {
		c.Set(ActingAsAdminKey, "provider:"+provider.ID)
		return true
	}

	apierr.Respond(c, apierr.Forbidden)
	return false
}
