package admin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

var (
	ErrCategoryNotFound     = apierr.New(http.StatusNotFound, "category_not_found", "category not found")
	ErrCategoryExists       = apierr.New(http.StatusConflict, "category_exists", "a category with this slug exists already")
	ErrCategorySlug         = apierr.New(http.StatusBadRequest, "invalid_slug", "use lowercase letters, digits and dashes")
	ErrNotificationNotFound = apierr.New(http.StatusNotFound, "notification_not_found", "notification not found")
	// ErrChannelOff: nothing would deliver the message.
	ErrChannelOff          = apierr.New(http.StatusConflict, "channel_off", "WhatsApp messages are switched off")
	ErrNotificationNotDead = apierr.New(http.StatusConflict, "notification_not_failed", "only a failed notification can be sent again")
)

type ProviderFilter struct {
	Query, Status string
	Page, Limit   int
}

// Providers lists businesses. Those waiting for a decision come first in the
// order they applied.
func (s *Service) Providers(ctx context.Context, f ProviderFilter) ([]models.ServiceProvider, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.ServiceProvider{}).Preload("User").Preload("Category")
	if f.Query != "" {
		q = q.Where("business_name ILIKE ? OR user_id IN (SELECT id FROM users WHERE email ILIKE ? OR name ILIKE ?)", database.Contains(f.Query), database.Contains(f.Query), database.Contains(f.Query))
	}
	order := "created_at DESC, id"
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Status == models.ProviderPending {
		order = "updated_at, id"
	}
	return page[models.ServiceProvider](q, order, f.Page, f.Limit)
}

type BookingFilter struct {
	Query, Status, ProviderID string
	From, To                  *time.Time
	Page, Limit               int
}

// Bookings searches every booking by customer, provider or number.
func (s *Service) Bookings(ctx context.Context, f BookingFilter) ([]models.Booking, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Booking{}).Preload("User").Preload("ServiceProvider", models.WithDeleted).Preload("Payment")
	if f.Query != "" {
		id, _ := strconv.ParseUint(f.Query, 10, 31)
		term := database.Contains(f.Query)
		q = q.Where(`(id = ? OR customer_name ILIKE ? OR user_id IN (SELECT id FROM users WHERE email ILIKE ?)
			OR provider_id IN (SELECT id FROM service_providers WHERE business_name ILIKE ?))`, id, term, term, term)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.ProviderID != "" {
		q = q.Where("provider_id = ?", f.ProviderID)
	}
	if f.From != nil {
		q = q.Where("booking_date >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("booking_date <= ?", *f.To)
	}
	return page[models.Booking](q, "id DESC", f.Page, f.Limit)
}

type PaymentFilter struct {
	Query, Status string
	Page, Limit   int
}

func (s *Service) Payments(ctx context.Context, f PaymentFilter) ([]models.Payment, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Payment{})
	if f.Query != "" {
		id, _ := strconv.ParseUint(f.Query, 10, 31)
		q = q.Where("booking_id = ? OR order_id ILIKE ? OR transaction_id ILIKE ?", id, database.Contains(f.Query), database.Contains(f.Query))
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	return page[models.Payment](q, "id DESC", f.Page, f.Limit)
}

func (s *Service) Notifications(ctx context.Context, status string, p, limit int) ([]models.Notification, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Notification{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	return page[models.Notification](q, "id DESC", p, limit)
}

// RetryNotification queues a dead letter again with a fresh set of attempts.
func (s *Service) RetryNotification(ctx context.Context, actorID, id uint) (*models.Notification, error) {
	var n models.Notification
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotificationNotFound
		}
		if err != nil {
			return fmt.Errorf("lock notification: %w", err)
		}
		if n.Status != models.NotificationStatusDeadLetter {
			return ErrNotificationNotDead
		}
		if n.Channel == models.NotificationChannelWhatsApp && !s.outbox.WhatsApp {
			return ErrChannelOff
		}
		if err := tx.Model(&n).Updates(map[string]any{"status": models.NotificationStatusPending, "attempts": 0, "next_attempt_at": s.now(), "locked_at": nil}).Error; err != nil {
			return fmt.Errorf("queue notification: %w", err)
		}
		return audit.Record(tx, actorID, "notification.retry", "notification:"+strconv.FormatUint(uint64(id), 10), n.Type)
	})
	return &n, err
}

// CategoryInput is what an administrator edits. Slug is fixed once created,
// because it is part of shared links.
type CategoryInput struct {
	Slug      string `json:"slug" binding:"max=60"`
	NameID    string `json:"name_id" binding:"required,not_empty,max=80"`
	NameEN    string `json:"name_en" binding:"required,not_empty,max=80"`
	SortOrder int    `json:"sort_order" binding:"min=0,max=10000"`
	IsActive  *bool  `json:"is_active" binding:"required"`
}

// Category is a category with the number of providers in it.
type Category struct {
	models.Category
	Providers int64
}

func (s *Service) Categories(ctx context.Context, p, limit int) ([]Category, int64, error) {
	db := s.db.WithContext(ctx)
	var total int64
	if err := db.Model(&models.Category{}).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count categories: %w", err)
	}
	var out []Category
	err := db.Raw(`SELECT c.*, (SELECT COUNT(*) FROM service_providers p WHERE p.category_id = c.id AND p.deleted_at IS NULL) AS providers
		FROM categories c ORDER BY c.sort_order, c.slug LIMIT ? OFFSET ?`, limit, (p-1)*limit).Scan(&out).Error
	return out, total, err
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (s *Service) CreateCategory(ctx context.Context, actorID uint, in CategoryInput) (*models.Category, error) {
	if !slugPattern.MatchString(in.Slug) {
		return nil, ErrCategorySlug
	}
	c := &models.Category{Slug: in.Slug, NameID: in.NameID, NameEN: in.NameEN, SortOrder: in.SortOrder, IsActive: *in.IsActive}
	return c, s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(c)
		if res.Error != nil {
			return fmt.Errorf("save category: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrCategoryExists
		}
		return audit.Record(tx, actorID, "category.create", "category:"+c.Slug, c.NameID)
	})
}

func (s *Service) UpdateCategory(ctx context.Context, actorID, id uint, in CategoryInput) (*models.Category, error) {
	var c models.Category
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrCategoryNotFound
		}
		if err != nil {
			return fmt.Errorf("lock category: %w", err)
		}
		if err := tx.Model(&c).Updates(map[string]any{"name_id": in.NameID, "name_en": in.NameEN, "sort_order": in.SortOrder, "is_active": *in.IsActive}).Error; err != nil {
			return fmt.Errorf("save category: %w", err)
		}
		return audit.Record(tx, actorID, "category.update", "category:"+c.Slug, fmt.Sprintf("%s, active %t", in.NameID, *in.IsActive))
	})
	return &c, err
}

type AuditFilter struct {
	Query, Action string
	From, To      *time.Time
	Page, Limit   int
}

func (s *Service) Audit(ctx context.Context, f AuditFilter) ([]models.AdminAudit, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.AdminAudit{}).Preload("Actor", models.WithDeleted)
	if f.Query != "" {
		q = q.Where("target ILIKE ? OR details ILIKE ? OR actor_id IN (SELECT id FROM users WHERE email ILIKE ? OR name ILIKE ?)", database.Contains(f.Query), database.Contains(f.Query), database.Contains(f.Query), database.Contains(f.Query))
	}
	if f.Action != "" {
		q = q.Where("action ILIKE ?", database.Contains(f.Action))
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", localtime.Instant(*f.From, time.Time{}, localtime.Jakarta))
	}
	if f.To != nil {
		q = q.Where("created_at < ?", localtime.Instant(f.To.AddDate(0, 0, 1), time.Time{}, localtime.Jakarta))
	}
	return page[models.AdminAudit](q, "id DESC", f.Page, f.Limit)
}
