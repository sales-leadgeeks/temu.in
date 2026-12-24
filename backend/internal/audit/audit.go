// Package audit records what administrators do.
package audit

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
)

// Record stores one action. Pass the transaction of the change itself, so
// neither can exist without the other.
func Record(tx *gorm.DB, actorID uint, action, target, details string) error {
	if err := tx.Create(&models.AdminAudit{ActorID: actorID, Action: action, Target: target, Details: details}).Error; err != nil {
		return fmt.Errorf("record admin action: %w", err)
	}
	return nil
}

// Middleware records changes an administrator makes to somebody else's
// business through the routes its owner uses.
func Middleware(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		target := c.GetString(auth.ActingAsAdminKey)
		if target == "" || c.Request.Method == http.MethodGet || c.Writer.Status() >= http.StatusBadRequest {
			return
		}
		claims, ok := auth.ClaimsFromContext(c)
		if !ok {
			return
		}
		if err := Record(db.WithContext(c.Request.Context()), claims.UserID, c.Request.Method+" "+c.FullPath(), target, c.Request.URL.Path); err != nil {
			slog.ErrorContext(c.Request.Context(), "admin action was not recorded", "target", target, "error", err)
		}
	}
}
