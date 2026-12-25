// Package promo owns discount codes: who may use one, how often, and what it is
// worth.
package promo

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

var (
	// ErrInvalid does not say whether a code exists, has ended or is meant for
	// somebody else.
	ErrInvalid     = apierr.New(http.StatusConflict, "promo_invalid", "this code is not valid here")
	ErrUsedUp      = apierr.New(http.StatusConflict, "promo_used_up", "this code has been used up")
	ErrAlreadyUsed = apierr.New(http.StatusConflict, "promo_already_used", "you have already used this code")
	// ErrSeries: later appointments are only held because the first is paid.
	ErrSeries = apierr.New(http.StatusConflict, "promo_not_for_series", "a code that makes the first appointment free cannot be used for repeating appointments")
	// ErrOpenEnded: Temu.in pays for its own codes, and businesses set the prices.
	ErrOpenEnded = apierr.New(http.StatusBadRequest, "promo_open_ended", "a code of Temu.in needs a total number of uses and a highest discount")
	ErrMinPrice  = apierr.New(http.StatusConflict, "promo_min_price", "this code needs a higher price")
	ErrExists    = apierr.New(http.StatusConflict, "promo_exists", "this code exists already")
	ErrNotFound  = apierr.New(http.StatusNotFound, "promo_not_found", "code not found")
	ErrTooMany   = apierr.New(http.StatusConflict, "too_many_promos", "switch off one of the existing codes first")
	ErrDates     = apierr.New(http.StatusBadRequest, "invalid_promo_dates", "the last day must not be before the first")
	ErrValue     = apierr.New(http.StatusBadRequest, "invalid_promo_value", "a percentage is between 1 and 100")
)

// maxActive codes can be in use at once, per business and for Temu.in.
const maxActive = 100

// Normalize accepts a code the way people type it.
func Normalize(code string) string { return strings.ToUpper(strings.Join(strings.Fields(code), "")) }

// spent selects the bookings that count against a limit. One that was cancelled
// in time, or never paid, gives its use back. One cancelled too late does not:
// the business keeps the price, and the discount with it.
const spent = "(status IN ('pending', 'confirmed', 'completed', 'no_show') OR (status = 'cancelled' AND payment_status = 'paid'))"

func used(db *gorm.DB, id uint) *gorm.DB {
	return db.Model(&models.Booking{}).Where("promo_code_id = ? AND "+spent, id)
}

// limits checks how often a code was used, ignoring one booking (0 for none).
func limits(db *gorm.DB, p *models.PromoCode, userID, ignore uint) error {
	if p.MaxUsesPerCustomer != nil {
		var n int64
		if err := used(db, p.ID).Where("user_id = ? AND id <> ?", userID, ignore).Count(&n).Error; err != nil {
			return fmt.Errorf("count uses by customer: %w", err)
		}
		if n >= int64(*p.MaxUsesPerCustomer) {
			return ErrAlreadyUsed
		}
	}
	if p.MaxUses != nil {
		var n int64
		if err := used(db, p.ID).Where("id <> ?", ignore).Count(&n).Error; err != nil {
			return fmt.Errorf("count uses: %w", err)
		}
		if n >= int64(*p.MaxUses) {
			return ErrUsedUp
		}
	}
	return nil
}

// valid reports whether a code is switched on and within its dates.
func valid(p *models.PromoCode, provider *models.ServiceProvider, now time.Time) bool {
	today := localtime.Date(now, provider.Timezone)
	return p.IsActive && (p.StartsOn == nil || !today.Before(*p.StartsOn)) && (p.EndsOn == nil || !today.After(*p.EndsOn))
}

func check(db *gorm.DB, p *models.PromoCode, provider *models.ServiceProvider, userID uint, price int64, now time.Time) error {
	if !valid(p, provider, now) {
		return ErrInvalid
	}
	if p.ProviderID == nil && provider.UserID == userID {
		return ErrInvalid // Temu.in would pay the owner for booking themselves
	}
	if price < p.MinPrice {
		return ErrMinPrice.WithDetails(map[string]int64{"min_price": p.MinPrice})
	}
	return limits(db, p, userID, 0)
}

// find looks for a valid code. One of the business wins over one of Temu.in with
// the same name.
func find(db *gorm.DB, provider *models.ServiceProvider, code string, now time.Time) (*models.PromoCode, error) {
	var both []models.PromoCode
	if err := db.Where("code = ? AND (provider_id = ? OR provider_id IS NULL)", Normalize(code), provider.ID).Order("provider_id NULLS LAST").Find(&both).Error; err != nil {
		return nil, fmt.Errorf("find promo code: %w", err)
	}
	for i := range both {
		if valid(&both[i], provider, now) {
			return &both[i], nil
		}
	}
	return nil, ErrInvalid
}

// Redeem finds a code for a booking that is being written in tx and locks it, so
// limits hold when many customers use it at once. The lock comes after the
// customer's and the provider's.
func Redeem(tx *gorm.DB, provider *models.ServiceProvider, code string, userID uint, price int64, now time.Time) (*models.PromoCode, int64, error) {
	found, err := find(tx, provider, code, now)
	if err != nil {
		return nil, 0, err
	}
	var p models.PromoCode
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, found.ID).Error; err != nil {
		return nil, 0, fmt.Errorf("lock promo code: %w", err)
	}
	if err := check(tx, &p, provider, userID, price, now); err != nil {
		return nil, 0, err
	}
	return &p, p.Discount(price), nil
}

// StillFits reports whether an expired booking may come back to life with its
// discount: others may have used the code up since.
func StillFits(tx *gorm.DB, b *models.Booking) (bool, error) {
	if b.PromoCodeID == nil || b.UserID == nil {
		return true, nil
	}
	var p models.PromoCode
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, *b.PromoCodeID).Error; err != nil {
		return false, fmt.Errorf("lock promo code: %w", err)
	}
	err := limits(tx, &p, *b.UserID, b.ID)
	if errors.Is(err, ErrUsedUp) || errors.Is(err, ErrAlreadyUsed) {
		return false, nil
	}
	return err == nil, err
}

type Service struct {
	db  *gorm.DB
	now func() time.Time
}

func NewService(db *gorm.DB) *Service { return &Service{db: db, now: time.Now} }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Preview tells a customer what a code is worth, without using it.
func (s *Service) Preview(ctx context.Context, provider *models.ServiceProvider, service *models.Service, code string, userID uint) (*models.PromoCode, int64, error) {
	db := s.db.WithContext(ctx)
	p, err := find(db, provider, code, s.now())
	if err != nil {
		return nil, 0, err
	}
	if err := check(db, p, provider, userID, service.Price, s.now()); err != nil {
		return nil, 0, err
	}
	return p, p.Discount(service.Price), nil
}

// Limits are the parts of a code that can change later. What it is worth cannot:
// customers may have it in their hands.
type Limits struct {
	StartsOn           *time.Time
	EndsOn             *time.Time
	MaxUses            *int
	MaxUsesPerCustomer *int
	IsActive           bool
}

func (l Limits) valid() error {
	if l.StartsOn != nil && l.EndsOn != nil && l.EndsOn.Before(*l.StartsOn) {
		return ErrDates
	}
	return nil
}

// scope selects the codes of a business, or those of Temu.in.
func scope(db *gorm.DB, providerID *string) *gorm.DB {
	if providerID == nil {
		return db.Where("provider_id IS NULL")
	}
	return db.Where("provider_id = ?", *providerID)
}

// Usage is a code with how often it was used and what that cost.
type Usage struct {
	models.PromoCode
	Uses       int
	Discounted int64
}

func (s *Service) List(ctx context.Context, providerID *string, page, limit int) ([]Usage, int64, error) {
	db := s.db.WithContext(ctx)
	var total int64
	if err := scope(db.Model(&models.PromoCode{}), providerID).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count promo codes: %w", err)
	}
	var out []Usage
	err := scope(s.usage(db), providerID).Order("promo_codes.is_active DESC, promo_codes.id DESC").Offset((page - 1) * limit).Limit(limit).Scan(&out).Error
	return out, total, err
}

func (s *Service) usage(db *gorm.DB) *gorm.DB {
	return db.Model(&models.PromoCode{}).Select(`promo_codes.*,
		(SELECT COUNT(*) FROM bookings WHERE promo_code_id = promo_codes.id AND ` + spent + `) AS uses,
		(SELECT COALESCE(SUM(discount), 0) FROM bookings WHERE promo_code_id = promo_codes.id AND ` + spent + `) AS discounted`)
}

func (s *Service) one(ctx context.Context, providerID *string, id uint) (*Usage, error) {
	var out Usage
	res := scope(s.usage(s.db.WithContext(ctx)), providerID).Where("promo_codes.id = ?", id).Scan(&out)
	if res.Error == nil && res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &out, res.Error
}

// room makes sure that not too many codes are in use besides one.
func (s *Service) room(tx *gorm.DB, providerID *string, besides uint) error {
	var n int64
	if err := scope(tx.Model(&models.PromoCode{}), providerID).Where("is_active AND (ends_on IS NULL OR ends_on >= ?) AND id <> ?", s.now().AddDate(0, 0, -1).Format(localtime.DateLayout), besides).
		Count(&n).Error; err != nil {
		return fmt.Errorf("count promo codes: %w", err)
	}
	if n >= maxActive {
		return ErrTooMany
	}
	return nil
}

// Create adds a code. actor is recorded; for a code of Temu.in it is an
// administrator.
func (s *Service) Create(ctx context.Context, actor uint, p models.PromoCode) (*Usage, error) {
	p.Code = Normalize(p.Code)
	if err := (Limits{StartsOn: p.StartsOn, EndsOn: p.EndsOn}).valid(); err != nil {
		return nil, err
	}
	if p.Kind == models.PromoPercent && p.Value > 100 {
		return nil, ErrValue
	}
	if p.ProviderID == nil && (p.MaxUses == nil || (p.Kind == models.PromoPercent && p.MaxDiscount == nil)) {
		return nil, ErrOpenEnded
	}
	p.CreatedBy = &actor
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if p.IsActive {
			if err := s.room(tx, p.ProviderID, 0); err != nil {
				return err
			}
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&p)
		if res.Error != nil {
			return fmt.Errorf("save promo code: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrExists
		}
		if p.ProviderID == nil {
			return audit.Record(tx, actor, "promo.create", "promo:"+p.Code, "")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.one(ctx, p.ProviderID, p.ID)
}

// Update changes the limits of a code. Bookings that used it are not affected.
func (s *Service) Update(ctx context.Context, actor uint, providerID *string, id uint, in Limits) (*Usage, error) {
	if err := in.valid(); err != nil {
		return nil, err
	}
	if providerID == nil && in.MaxUses == nil {
		return nil, ErrOpenEnded
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p models.PromoCode
		err := scope(tx.Clauses(clause.Locking{Strength: "UPDATE"}), providerID).First(&p, "id = ?", id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if in.IsActive {
			if err := s.room(tx, providerID, id); err != nil {
				return err
			}
		}
		if err := tx.Model(&p).Updates(map[string]any{"starts_on": in.StartsOn, "ends_on": in.EndsOn, "max_uses": in.MaxUses,
			"max_uses_per_customer": in.MaxUsesPerCustomer, "is_active": in.IsActive}).Error; err != nil {
			return fmt.Errorf("save promo code: %w", err)
		}
		if providerID == nil {
			return audit.Record(tx, actor, "promo.update", "promo:"+p.Code, "")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.one(ctx, providerID, id)
}
