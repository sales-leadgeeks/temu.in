// Package inbox shows a user's notifications inside the app. The rows are the
// ones the email outbox delivers.
package inbox

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/validator"
)

// hidden messages carry secret links or no longer apply. What went out on
// another channel too is shown once.
var hiddenTypes = []string{models.NotificationTypePasswordReset, models.NotificationTypeEmailVerification}

type Handlers struct {
	db *gorm.DB
}

func NewHandlers(db *gorm.DB) *Handlers { return &Handlers{db: db} }

func (h *Handlers) Register(private *gin.RouterGroup) {
	private.GET("/notifications", h.List)
	private.POST("/notifications/read", h.MarkRead)
}

type item struct {
	ID        uint      `json:"id"`
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	When      string    `json:"when"`
	Link      string    `json:"link"`
	IsRead    bool      `json:"is_read"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *Handlers) visible(ctx context.Context, userID uint) *gorm.DB {
	return h.db.WithContext(ctx).Model(&models.Notification{}).
		Where("user_id = ? AND channel = ? AND type NOT IN ? AND status <> ?", userID, models.NotificationChannelEmail, hiddenTypes, models.NotificationStatusSkipped)
}

func (h *Handlers) List(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	page, limit := paging.Params(c)
	var total, unread int64
	if err := h.visible(ctx, claims.UserID).Count(&total).Error; err != nil {
		apierr.Respond(c, fmt.Errorf("count notifications: %w", err))
		return
	}
	if err := h.visible(ctx, claims.UserID).Where("read_at IS NULL").Count(&unread).Error; err != nil {
		apierr.Respond(c, fmt.Errorf("count unread notifications: %w", err))
		return
	}
	var rows []models.Notification
	if err := h.visible(ctx, claims.UserID).Order("id DESC").Offset((page - 1) * limit).Limit(limit).Find(&rows).Error; err != nil {
		apierr.Respond(c, fmt.Errorf("list notifications: %w", err))
		return
	}
	var locale string
	if err := h.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", claims.UserID).Pluck("locale", &locale).Error; err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]item, 0, len(rows))
	for i := range rows {
		brief, err := notification.Summarize(&rows[i], locale)
		if err != nil {
			slog.WarnContext(ctx, "notification cannot be shown", "notification_id", rows[i].ID, "error", err)
			continue
		}
		out = append(out, item{ID: rows[i].ID, Type: rows[i].Type, Title: brief.Title, Body: brief.Body, When: brief.When, Link: brief.Link,
			IsRead: rows[i].ReadAt != nil, CreatedAt: rows[i].CreatedAt})
	}
	c.JSON(http.StatusOK, gin.H{"notifications": out, "unread": unread, "pagination": paging.Meta(page, limit, total)})
}

type markReadRequest struct {
	// IDs to mark. Empty marks everything up to now.
	IDs []uint `json:"ids" binding:"max=100"`
}

func (h *Handlers) MarkRead(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req markReadRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	ctx := c.Request.Context()
	q := h.visible(ctx, claims.UserID).Where("read_at IS NULL")
	if len(req.IDs) > 0 {
		q = q.Where("id IN ?", req.IDs)
	}
	if err := q.UpdateColumn("read_at", time.Now()).Error; err != nil {
		apierr.Respond(c, fmt.Errorf("mark notifications read: %w", err))
		return
	}
	var unread int64
	if err := h.visible(ctx, claims.UserID).Where("read_at IS NULL").Count(&unread).Error; err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"unread": unread})
}
