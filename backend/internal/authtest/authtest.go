// Package authtest authenticates requests in tests.
package authtest

import (
	"context"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

const userHeader, roleHeader = "X-Test-User", "X-Test-Role"

// Stub replaces auth.Service.Middleware in handler tests: it trusts the headers
// As sets.
func Stub() gin.HandlerFunc {
	return func(c *gin.Context) {
		id, err := strconv.ParseUint(c.GetHeader(userHeader), 10, 32)
		if err != nil {
			apierr.Respond(c, apierr.Unauthenticated)
			return
		}
		c.Set(auth.UserContextKey, &auth.Claims{UserID: uint(id), SessionID: "00000000-0000-0000-0000-000000000001", Role: c.GetHeader(roleHeader), Verified: true})
	}
}

// As marks a request as coming from a user, for Stub.
func As(r *http.Request, userID uint, role string) {
	r.Header.Set(userHeader, strconv.FormatUint(uint64(userID), 10))
	r.Header.Set(roleHeader, role)
}

// Token starts a real session and returns its access token, for tests that run
// the whole router with secret.
func Token(t testing.TB, db *gorm.DB, secret string, user *models.User) string {
	t.Helper()
	tokens, err := auth.NewService(db, notification.NewOutbox(""), auth.Config{Secret: secret, AccessTTL: time.Hour}).StartSession(context.Background(), user, auth.Device{})
	if err != nil {
		t.Fatalf("start session: %v", err)
	}
	return tokens.Access
}
