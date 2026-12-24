package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

// ErrProviderNotFound answers requests for a provider that does not exist.
var ErrProviderNotFound = apierr.New(http.StatusNotFound, "provider_not_found", "provider not found")

// RecorderKey holds the function that writes to the audit log; see
// audit.Middleware.
const RecorderKey = "audit_recorder"

// RecordAsAdmin notes what an administrator is about to change on somebody
// else's behalf. It runs before the change: without a record there is no
// action. When it returns false the response has been written.
func RecordAsAdmin(c *gin.Context, target string) bool {
	record, ok := c.Value(RecorderKey).(func(target string) error)
	if !ok || c.Request.Method == http.MethodGet {
		return true
	}
	if err := record(target); err != nil {
		apierr.Respond(c, err)
		return false
	}
	return true
}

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
		return RecordAsAdmin(c, "provider:"+provider.ID)
	}

	apierr.Respond(c, apierr.Forbidden)
	return false
}
