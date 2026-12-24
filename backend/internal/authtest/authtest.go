// Package authtest authenticates requests in tests.
package authtest

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/ids"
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

// Call sends a JSON request as user (nil is anonymous) to an engine that uses
// Stub.
func Call(t testing.TB, engine http.Handler, user *models.User, method, path string, payload any) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, "/api"+path, bytes.NewReader(raw))
	if user != nil {
		As(req, user.ID, user.Role)
	}
	res := httptest.NewRecorder()
	engine.ServeHTTP(res, req)
	var out map[string]any
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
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

// Providers finds businesses directly in the database.
type Providers struct{ DB *gorm.DB }

func (p Providers) GetProvider(id string) (*models.ServiceProvider, error) {
	var out models.ServiceProvider
	if !ids.Valid(id) || p.DB.First(&out, "id = ?", id).Error != nil {
		return nil, auth.ErrProviderNotFound
	}
	return &out, nil
}
