// Package audit records what administrators do.
package audit

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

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

// Middleware lets handlers record what an administrator is about to do to
// somebody else's business through the routes its owner uses. Afterwards the
// outcome is added, so a refused attempt can be told from a change.
func Middleware(db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := context.WithoutCancel(c.Request.Context())
		var entry *models.AdminAudit
		c.Set(auth.RecorderKey, func(target string) error {
			claims, ok := auth.ClaimsFromContext(c)
			if !ok || entry != nil {
				return nil
			}
			entry = &models.AdminAudit{ActorID: claims.UserID, Action: c.Request.Method + " " + c.FullPath(), Target: target, Details: c.Request.URL.Path}
			if err := db.WithContext(ctx).Omit(clause.Associations).Create(entry).Error; err != nil {
				return fmt.Errorf("record admin action: %w", err)
			}
			return nil
		})
		c.Next()
		if entry == nil {
			return
		}
		details := fmt.Sprintf("%s (%d)", entry.Details, c.Writer.Status())
		if err := db.WithContext(ctx).Model(entry).Update("details", details).Error; err != nil {
			slog.ErrorContext(ctx, "outcome of an admin action was not recorded", "audit_id", entry.ID, "error", err)
		}
	}
}
