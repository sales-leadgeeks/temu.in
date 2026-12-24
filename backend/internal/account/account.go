// Package account lets people manage and leave their own account.
package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

var (
	ErrWrongPassword = apierr.New(http.StatusForbidden, "wrong_password", "the current password is wrong")
	ErrOpenBookings  = apierr.New(http.StatusConflict, "open_bookings", "cancel or finish all upcoming bookings first")
	ErrOpenRefunds   = apierr.New(http.StatusConflict, "open_refunds", "a refund is still on its way")
	ErrAdminAccount  = apierr.New(http.StatusConflict, "admin_account", "an administrator account cannot be deleted; remove the role first")
)

// PhotoRemover deletes the stored pictures of a provider.
type PhotoRemover interface {
	DeleteAll(ctx context.Context, providerID string) error
}

type Service struct {
	db     *gorm.DB
	auth   *auth.Service
	outbox *notification.Outbox
	photos PhotoRemover
	now    func() time.Time
}

func NewService(db *gorm.DB, accounts *auth.Service, outbox *notification.Outbox, photos PhotoRemover) *Service {
	return &Service{db: db, auth: accounts, outbox: outbox, photos: photos, now: time.Now}
}

func (s *Service) Get(ctx context.Context, id uint) (*models.User, error) {
	var u models.User
	if err := s.db.WithContext(ctx).First(&u, id).Error; err != nil {
		return nil, fmt.Errorf("load account: %w", err)
	}
	return &u, nil
}

// Settings are what people change about themselves.
type Settings struct {
	Name                string `json:"name" binding:"required,not_empty,max=255"`
	Phone               string `json:"phone" binding:"omitempty,phone"`
	Locale              string `json:"locale" binding:"required,oneof=id en"`
	EmailReminders      *bool  `json:"email_reminders" binding:"required"`
	EmailReviewRequests *bool  `json:"email_review_requests" binding:"required"`
}

func (s *Service) Update(ctx context.Context, id uint, in Settings) (*models.User, error) {
	if err := s.db.WithContext(ctx).Model(&models.User{}).Where("id = ?", id).Updates(map[string]any{
		"name": strings.TrimSpace(in.Name), "phone": in.Phone, "locale": in.Locale, "email_reminders": *in.EmailReminders, "email_review_requests": *in.EmailReviewRequests,
	}).Error; err != nil {
		return nil, fmt.Errorf("save settings: %w", err)
	}
	return s.Get(ctx, id)
}

func checkPassword(u *models.User, password string) error {
	if bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(password)) != nil {
		return ErrWrongPassword
	}
	return nil
}

// ChangePassword replaces the password and signs every other device out.
func (s *Service) ChangePassword(ctx context.Context, id uint, sessionID, current, next string) error {
	u, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := checkPassword(u, current); err != nil {
		return err
	}
	if err := auth.CheckPassword(next, u.Email); err != nil {
		return err
	}
	hash, err := auth.HashPassword(next)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.User{}).Where("id = ?", id).Update("password", hash).Error; err != nil {
			return fmt.Errorf("save password: %w", err)
		}
		if err := s.auth.RevokeAll(tx, id, auth.RevokedPassword, sessionID); err != nil {
			return err
		}
		return s.outbox.PasswordChanged(tx, u, s.now())
	})
}

var openRefundStatuses = []string{models.RefundStatusPending, models.RefundStatusProcessing, models.RefundStatusManualRequired}

// Delete erases an account. Bookings and payments stay, without the person:
// the business has to keep its books.
func (s *Service) Delete(ctx context.Context, id uint, password string) error {
	u, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := checkPassword(u, password); err != nil {
		return err
	}
	var providerID string
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock booking.Create takes first: no booking can appear while the
		// account is being removed.
		var u models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, id).Error; err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		if u.Role == models.RoleAdmin {
			return ErrAdminAccount
		}
		var p models.ServiceProvider
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "user_id = ?", id).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("lock provider: %w", err)
		}
		providerID = p.ID
		mine := tx.Where("user_id = ?", id)
		if p.ID != "" {
			mine = tx.Where("user_id = ? OR provider_id = ?", id, p.ID)
		}

		var open int64
		if err := tx.Model(&models.Booking{}).Where(mine).Where("status IN ? AND ends_at > ?",
			[]string{models.BookingStatusPending, models.BookingStatusConfirmed}, s.now()).Count(&open).Error; err != nil {
			return fmt.Errorf("count open bookings: %w", err)
		}
		if open > 0 {
			return ErrOpenBookings
		}
		if err := tx.Model(&models.Refund{}).Where("status IN ? AND booking_id IN (?)", openRefundStatuses,
			tx.Model(&models.Booking{}).Select("id").Where("user_id = ?", id)).Count(&open).Error; err != nil {
			return fmt.Errorf("count open refunds: %w", err)
		}
		if open > 0 {
			return ErrOpenRefunds
		}

		for _, row := range []any{&models.Favorite{}, &models.Session{}, &models.UserToken{}, &models.IdempotencyKey{}, &models.Notification{}} {
			if err := tx.Delete(row, "user_id = ?", id).Error; err != nil {
				return fmt.Errorf("delete personal data: %w", err)
			}
		}
		if err := s.outbox.AccountDeleted(tx, &u); err != nil {
			return err
		}
		if err := tx.Model(&models.Booking{}).Where("user_id = ?", id).
			Updates(map[string]any{"customer_name": "", "customer_phone": "", "customer_notes": ""}).Error; err != nil {
			return fmt.Errorf("anonymise bookings: %w", err)
		}
		// Messages other people received about this person stay, without the name.
		about := tx.Model(&models.Notification{}).Where("booking_id IN (?)", tx.Model(&models.Booking{}).Select("id").Where("user_id = ?", id))
		if p.ID != "" {
			about = about.Or("type = ? AND provider_id = ?", models.NotificationTypeProviderApplied, p.ID)
		}
		if err := about.UpdateColumn("payload", gorm.Expr("payload - 'customer_name' - 'notes' - 'owner'")).Error; err != nil {
			return fmt.Errorf("anonymise notifications: %w", err)
		}
		if p.ID != "" {
			if err := removeProvider(tx, &p); err != nil {
				return err
			}
		}
		// Older audit entries name people by address.
		if err := tx.Model(&models.AdminAudit{}).Where("target = ?", "user:"+u.Email).Update("target", "user:"+strconv.FormatUint(uint64(id), 10)).Error; err != nil {
			return fmt.Errorf("anonymise audit log: %w", err)
		}
		if err := tx.Model(&u).Updates(map[string]any{"email": fmt.Sprintf("deleted-%d@deleted.invalid", id), "name": "", "phone": "", "password": "",
			"is_verified": false, "suspension_reason": ""}).Error; err != nil {
			return fmt.Errorf("anonymise account: %w", err)
		}
		return tx.Delete(&u).Error
	})
	if err != nil {
		return err
	}
	if providerID != "" {
		// The account is gone already; leftover files are for the operators.
		if err := s.photos.DeleteAll(context.WithoutCancel(ctx), providerID); err != nil {
			slog.ErrorContext(ctx, "delete photos of a removed provider failed", "provider_id", providerID, "error", err)
		}
	}
	return nil
}

// removeProvider takes a business offline for good. Its name stays for the
// receipts of former customers; walk-in customers' data has no purpose left.
func removeProvider(tx *gorm.DB, p *models.ServiceProvider) error {
	return errors.Join(
		tx.Delete(&models.Service{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.AvailabilitySchedule{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.AvailabilityException{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.Favorite{}, "provider_id = ?", p.ID).Error,
		tx.Model(&models.Booking{}).Where("provider_id = ? AND user_id IS NULL", p.ID).
			Updates(map[string]any{"customer_name": "", "customer_phone": "", "customer_notes": ""}).Error,
		tx.Model(p).Updates(map[string]any{"is_active": false, "description": "", "phone": "", "address": ""}).Error,
		tx.Delete(p).Error,
	)
}

// Export writes everything stored about a person as one JSON document.
func (s *Service) Export(ctx context.Context, id uint, w io.Writer) error {
	db := s.db.WithContext(ctx)
	out := map[string]any{"exported_at": s.now().UTC(), "format": "temu.in account export, version 1"}
	for _, part := range []struct{ name, query string }{
		{"account", `SELECT id, email, name, phone, role, locale, is_verified, email_reminders, email_review_requests, created_at FROM users WHERE id = ?`},
		{"sessions", `SELECT created_at, last_used_at, ip, user_agent FROM sessions WHERE user_id = ? ORDER BY created_at`},
		{"bookings", `SELECT b.id, p.business_name AS provider, b.service_name, b.price, b.starts_at, b.ends_at, b.status, b.payment_status, b.customer_name, b.customer_phone,
			b.customer_notes, b.cancellation_reason, b.created_at FROM bookings b JOIN service_providers p ON p.id = b.provider_id WHERE b.user_id = ? ORDER BY b.id`},
		{"payments", `SELECT order_id, booking_id, amount, received_amount, currency, payment_type, status, paid_at, created_at FROM payments WHERE user_id = ? ORDER BY id`},
		{"refunds", `SELECT r.booking_id, r.amount, r.reason, r.status, r.reference, r.completed_at, r.created_at FROM refunds r JOIN bookings b ON b.id = r.booking_id WHERE b.user_id = ? ORDER BY r.id`},
		{"reviews", `SELECT booking_id, rating, comment, reply, status, created_at FROM reviews WHERE user_id = ? AND deleted_at IS NULL ORDER BY created_at`},
		{"favorites", `SELECT p.business_name, f.created_at FROM favorites f JOIN service_providers p ON p.id = f.provider_id WHERE f.user_id = ? ORDER BY f.created_at`},
		{"notifications", `SELECT type, status, created_at, sent_at, read_at FROM notifications WHERE user_id = ? ORDER BY id`},
		{"provider", `SELECT id, slug, business_name, description, address, city, phone, timezone, status, created_at FROM service_providers WHERE user_id = ? AND deleted_at IS NULL`},
		{"services", `SELECT s.name, s.description, s.duration, s.price, s.is_active, s.created_at FROM services s JOIN service_providers p ON p.id = s.provider_id
			WHERE p.user_id = ? AND p.deleted_at IS NULL AND s.deleted_at IS NULL ORDER BY s.created_at`},
	} {
		rows := []map[string]any{}
		if err := db.Raw(part.query, id).Scan(&rows).Error; err != nil {
			return fmt.Errorf("export %s: %w", part.name, err)
		}
		out[part.name] = rows
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
