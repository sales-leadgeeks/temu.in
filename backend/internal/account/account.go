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

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/ledger"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
)

var (
	ErrOpenBookings = apierr.New(http.StatusConflict, "open_bookings", "cancel or finish all upcoming bookings first")
	ErrOpenRefunds  = apierr.New(http.StatusConflict, "open_refunds", "a refund is still on its way")
	ErrOpenBalance  = apierr.New(http.StatusConflict, "open_balance", "the business still has money to come; it is paid out first")
	// ErrWhatsAppNumber: reminders need a mobile number.
	ErrWhatsAppNumber = apierr.New(http.StatusConflict, "whatsapp_number", "WhatsApp reminders need a mobile number")
	ErrAdminAccount   = apierr.New(http.StatusConflict, "admin_account", "an administrator account cannot be deleted; remove the role first")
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
	// WhatsAppReminders is the consent to messages on the number above. Left out,
	// it stays as it is unless the number changes.
	WhatsAppReminders *bool `json:"whatsapp_reminders"`
}

func (s *Service) Update(ctx context.Context, id uint, in Settings) (*models.User, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var u models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&u, id).Error; err != nil {
			return fmt.Errorf("load account: %w", err)
		}
		// Somebody agreed for one number, not for every number to come.
		consent, moved := u.WhatsAppConsentAt, u.Phone != in.Phone
		switch wanted := in.WhatsAppReminders; {
		case wanted != nil && *wanted:
			if notification.WhatsAppNumber(in.Phone) == "" {
				return ErrWhatsAppNumber
			}
			if consent == nil || moved {
				consent = new(s.now())
			}
		case wanted != nil || moved:
			consent = nil
		}
		if err := tx.Model(&u).Updates(map[string]any{"name": strings.TrimSpace(in.Name), "phone": in.Phone, "locale": in.Locale, "email_reminders": *in.EmailReminders,
			"email_review_requests": *in.EmailReviewRequests, "whatsapp_consent_at": consent}).Error; err != nil {
			return fmt.Errorf("save settings: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// ChangePassword replaces the password and signs every other device out.
func (s *Service) ChangePassword(ctx context.Context, id uint, sessionID, current, next string) error {
	u, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := auth.VerifyPassword(u, current); err != nil {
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
	if err := auth.VerifyPassword(u, password); err != nil {
		return err
	}
	var providers []string
	for attempt := 1; ; attempt++ {
		providers, err = s.erase(ctx, id)
		// Changing the address needs a lock that anything mentioning the account
		// may hold for a moment. PostgreSQL then stops one side.
		if attempt == 3 || !database.IsDeadlock(err) {
			break
		}
	}
	if err != nil {
		return err
	}
	for _, provider := range providers {
		// The account is gone already; leftover files are for the operators.
		if err := s.photos.DeleteAll(context.WithoutCancel(ctx), provider); err != nil {
			slog.ErrorContext(ctx, "delete photos of a removed provider failed", "provider_id", provider, "error", err)
		}
	}
	return nil
}

// erase does the work of Delete in one transaction and returns the businesses
// that went with the account.
func (s *Service) erase(ctx context.Context, id uint) (providers []string, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The lock booking.Create and catalog.Apply take first: neither a booking
		// nor a business can appear while the account is being removed.
		var u models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&u, id).Error; err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		if u.Role == models.RoleAdmin {
			return ErrAdminAccount
		}
		// Archived businesses hold data too.
		var owned []models.ServiceProvider
		if err := tx.Unscoped().Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Order("id").Find(&owned, "user_id = ?", id).Error; err != nil {
			return fmt.Errorf("lock providers: %w", err)
		}
		providers = nil
		for _, p := range owned {
			providers = append(providers, p.ID)
		}
		mine := tx.Model(&models.Booking{}).Select("id").Where("user_id = ? OR provider_id IN ?", id, append([]string{uuid.Nil.String()}, providers...))

		var open int64
		if err := tx.Model(&models.Booking{}).Where("id IN (?)", mine).Where("status IN ? AND ends_at > ?",
			[]string{models.BookingStatusPending, models.BookingStatusConfirmed}, s.now()).Count(&open).Error; err != nil {
			return fmt.Errorf("count open bookings: %w", err)
		}
		if open > 0 {
			return ErrOpenBookings
		}
		// Money owed to this person, also for a payment without a booking, or to
		// customers of their business.
		if err := tx.Model(&models.Refund{}).Where("status IN ?", openRefundStatuses).Where("booking_id IN (?) OR payment_id IN (?)", mine,
			tx.Model(&models.Payment{}).Select("id").Where("user_id = ?", id)).Count(&open).Error; err != nil {
			return fmt.Errorf("count open refunds: %w", err)
		}
		if open > 0 {
			return ErrOpenRefunds
		}

		if len(providers) > 0 {
			owed, err := ledger.Owed(tx, providers)
			if err != nil {
				return err
			}
			if owed {
				return ErrOpenBalance
			}
		}

		for _, row := range []any{&models.Favorite{}, &models.Session{}, &models.UserToken{}, &models.CalendarFeed{}, &models.TwoFactorSecret{}, &models.RecoveryCode{}, &models.IdempotencyKey{}, &models.WaitlistEntry{}, &models.Notification{}} {
			if err := tx.Delete(row, "user_id = ?", id).Error; err != nil {
				return fmt.Errorf("delete personal data: %w", err)
			}
		}
		if err := s.outbox.AccountDeleted(tx, &u); err != nil {
			return err
		}
		// Messages other people received about this person stay, without the
		// name and without anything they wrote.
		if err := tx.Model(&models.Notification{}).Where("booking_id IN (?)", tx.Model(&models.Booking{}).Select("id").Where("user_id = ?", id)).
			UpdateColumn("payload", gorm.Expr("payload - ARRAY['customer_name', 'notes', 'reason', 'comment']")).Error; err != nil {
			return fmt.Errorf("anonymise notifications: %w", err)
		}
		if err := tx.Model(&models.Booking{}).Where("user_id = ?", id).
			Updates(map[string]any{"customer_name": "", "customer_phone": "", "customer_notes": "", "cancellation_reason": ""}).Error; err != nil {
			return fmt.Errorf("anonymise bookings: %w", err)
		}
		for i := range owned {
			if err := removeProvider(tx, &owned[i]); err != nil {
				return err
			}
		}
		// Older audit entries name people by address.
		if err := tx.Model(&models.AdminAudit{}).Where("LOWER(target) = ?", "user:"+u.Email).Update("target", "user:"+strconv.FormatUint(uint64(id), 10)).Error; err != nil {
			return fmt.Errorf("anonymise audit log: %w", err)
		}
		if err := tx.Model(&u).Updates(map[string]any{"email": "deleted-" + uuid.NewString() + "@deleted.invalid", "name": "", "phone": "", "password": "",
			"is_verified": false, "suspension_reason": "", "two_factor_at": nil, "google_sub": nil, "whatsapp_consent_at": nil}).Error; err != nil {
			return fmt.Errorf("anonymise account: %w", err)
		}
		return tx.Delete(&u).Error
	})
	return providers, err
}

// removeProvider takes a business offline for good. Its name stays for the
// receipts of former customers; walk-in customers' data has no purpose left.
func removeProvider(tx *gorm.DB, p *models.ServiceProvider) error {
	return errors.Join(
		tx.Delete(&models.Service{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.AvailabilitySchedule{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.AvailabilityException{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.Favorite{}, "provider_id = ?", p.ID).Error,
		tx.Delete(&models.PayoutAccount{}, "provider_id = ?", p.ID).Error,
		tx.Model(&models.Payout{}).Where("provider_id = ?", p.ID).Updates(map[string]any{"account_holder": "", "account_number": nil}).Error,
		tx.Unscoped().Model(&models.Staff{}).Where("provider_id = ?", p.ID).
			Updates(map[string]any{"name": "", "is_active": false, "deleted_at": gorm.Expr("COALESCE(deleted_at, NOW())")}).Error,
		tx.Model(&models.Notification{}).Where("provider_id = ?", p.ID).UpdateColumn("payload", gorm.Expr("payload - ARRAY['address', 'owner', 'staff_name']")).Error,
		tx.Model(&models.Booking{}).Where("provider_id = ? AND user_id IS NULL", p.ID).
			Updates(map[string]any{"customer_name": "", "customer_phone": "", "customer_notes": "", "cancellation_reason": ""}).Error,
		tx.Unscoped().Model(p).Updates(map[string]any{"is_active": false, "description": "", "phone": "", "address": "", "deleted_at": gorm.Expr("COALESCE(deleted_at, NOW())")}).Error,
	)
}

// Export writes everything stored about a person as one JSON document.
func (s *Service) Export(ctx context.Context, id uint, w io.Writer) error {
	db := s.db.WithContext(ctx)
	out := map[string]any{"exported_at": s.now().UTC(), "format": "temu.in account export, version 1"}
	for _, part := range []struct{ name, query string }{
		{"account", `SELECT id, email, name, phone, role, locale, is_verified, email_reminders, email_review_requests, two_factor_at, google_sub, whatsapp_consent_at, created_at FROM users WHERE id = ?`},
		{"sessions", `SELECT created_at, last_used_at, ip, user_agent FROM sessions WHERE user_id = ? ORDER BY created_at`},
		{"bookings", `SELECT b.id, p.business_name AS provider, b.service_name, b.price, b.starts_at, b.ends_at, b.status, b.payment_status, b.customer_name, b.customer_phone,
			b.customer_notes, b.cancellation_reason, b.created_at FROM bookings b JOIN service_providers p ON p.id = b.provider_id WHERE b.user_id = ? ORDER BY b.id`},
		{"payments", `SELECT order_id, booking_id, amount, received_amount, currency, payment_type, status, paid_at, created_at FROM payments WHERE user_id = ? ORDER BY id`},
		{"refunds", `SELECT r.booking_id, r.amount, r.reason, r.status, r.reference, r.completed_at, r.created_at FROM refunds r JOIN payments p ON p.id = r.payment_id WHERE p.user_id = ? ORDER BY r.id`},
		{"reviews", `SELECT booking_id, rating, comment, reply, status, created_at FROM reviews WHERE user_id = ? AND deleted_at IS NULL ORDER BY created_at`},
		{"favorites", `SELECT p.business_name, f.created_at FROM favorites f JOIN service_providers p ON p.id = f.provider_id WHERE f.user_id = ? ORDER BY f.created_at`},
		{"waitlist", `SELECT p.business_name AS provider, s.name AS service, w.date, w.from_time::text, w.to_time::text, w.status, w.created_at FROM waitlist_entries w
			JOIN service_providers p ON p.id = w.provider_id JOIN services s ON s.id = w.service_id WHERE w.user_id = ? ORDER BY w.id`},
		{"notifications", `SELECT type, channel, status, created_at, sent_at, read_at FROM notifications WHERE user_id = ? ORDER BY id`},
		{"provider", `SELECT id, slug, business_name, description, address, city, phone, timezone, status, created_at FROM service_providers WHERE user_id = ? AND deleted_at IS NULL`},
		{"payout_account", `SELECT a.bank_name, a.account_holder, a.last4, a.updated_at FROM payout_accounts a JOIN service_providers p ON p.id = a.provider_id WHERE p.user_id = ?`},
		{"payouts", `SELECT o.amount, o.status, o.bank_name, o.last4, o.note, o.created_at, o.closed_at FROM payouts o JOIN service_providers p ON p.id = o.provider_id WHERE p.user_id = ? ORDER BY o.id`},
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
