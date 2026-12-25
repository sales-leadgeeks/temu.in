// Package catalog owns what customers can find: provider profiles, their
// services and photos, categories and search.
package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/regions"
)

var (
	ErrAlreadyProvider  = apierr.New(http.StatusConflict, "already_provider", "this account already has a provider profile")
	ErrEmailNotVerified = apierr.New(http.StatusForbidden, "email_not_verified", "verify your email before applying")
	ErrCategory         = apierr.New(http.StatusBadRequest, "unknown_category", "choose one of the listed categories")
	ErrCity             = apierr.New(http.StatusBadRequest, "unknown_city", "choose one of the listed cities")
	ErrTimezoneLocked   = apierr.New(http.StatusConflict, "timezone_locked", "the time zone cannot change while there are upcoming bookings")
	ErrNotRejected      = apierr.New(http.StatusConflict, "not_rejected", "only a rejected application can be submitted again")
	ErrServiceNotFound  = apierr.New(http.StatusNotFound, "service_not_found", "service not found")
	ErrTooManyServices  = apierr.New(http.StatusConflict, "too_many_services", "a provider can have at most 100 services")
)

const maxServices = 100

type Service struct {
	db     *gorm.DB
	outbox *notification.Outbox
}

func NewService(db *gorm.DB, outbox *notification.Outbox) *Service {
	return &Service{db: db, outbox: outbox}
}

// GetProvider loads a provider by ID whatever its status.
func (s *Service) GetProvider(id string) (*models.ServiceProvider, error) {
	if !ids.Valid(id) {
		return nil, auth.ErrProviderNotFound
	}
	return s.first(s.db.Where("id = ?", id))
}

// GetProviderByUserID loads the profile an account owns.
func (s *Service) GetProviderByUserID(userID uint) (*models.ServiceProvider, error) {
	// Older accounts may own two profiles; the one in use comes first.
	return s.first(s.db.Where("user_id = ?", userID).Order("is_active DESC, created_at"))
}

func (s *Service) first(q *gorm.DB) (*models.ServiceProvider, error) {
	var p models.ServiceProvider
	err := q.Preload("Category").Preload("Photos", ordered).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, auth.ErrProviderNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load provider: %w", err)
	}
	return &p, nil
}

func ordered(db *gorm.DB) *gorm.DB { return db.Order("sort_order, created_at, id") }

// GetPublic loads a visible provider by slug or ID, with everything its page
// shows.
func (s *Service) GetPublic(ctx context.Context, slugOrID string) (*models.ServiceProvider, error) {
	column := "slug"
	if ids.Valid(slugOrID) {
		column = "id"
	}
	return s.first(s.db.WithContext(ctx).Where(column+" = ? AND status = ? AND is_active", slugOrID, models.ProviderApproved).
		Preload("Services", func(db *gorm.DB) *gorm.DB { return ordered(db.Where("is_active")) }).
		Preload("Staff", func(db *gorm.DB) *gorm.DB { return staffList(db.Where("is_active")) }).Preload("Staff.Services").
		Preload("Schedules", func(db *gorm.DB) *gorm.DB {
			return db.Where("is_available AND staff_id IN (SELECT id FROM staff WHERE is_active AND deleted_at IS NULL)").Order("day_of_week, start_time")
		}))
}

// Profile is what an owner edits about a provider.
type Profile struct {
	BusinessName string `json:"business_name" binding:"required,not_empty,max=255"`
	Category     string `json:"category" binding:"required"`
	Description  string `json:"description" binding:"max=2000"`
	Address      string `json:"address" binding:"required,not_empty,max=500"`
	City         string `json:"city" binding:"required"`
	Phone        string `json:"phone" binding:"required,phone"`
	// Timezone defaults to the city's.
	Timezone string `json:"timezone" binding:"omitempty,oneof=Asia/Jakarta Asia/Makassar Asia/Jayapura"`
	IsActive *bool  `json:"is_active"`
}

func (s *Service) resolve(tx *gorm.DB, in Profile) (categoryID uint, timezone string, err error) {
	city, ok := regions.Find(in.City)
	if !ok {
		return 0, "", ErrCity
	}
	timezone = in.Timezone
	if timezone == "" {
		timezone = city.Timezone
	}
	var c models.Category
	err = tx.First(&c, "slug = ? AND is_active", in.Category).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, "", ErrCategory
	}
	return c.ID, timezone, err
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(name string) string {
	slug := strings.Trim(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(slug) > 100 {
		slug = strings.Trim(slug[:100], "-")
	}
	if slug == "" {
		slug = "penyedia"
	}
	return slug
}

// Apply creates a provider profile that waits for approval.
func (s *Service) Apply(ctx context.Context, userID uint, in Profile) (*models.ServiceProvider, error) {
	id := uuid.NewString()
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// One application per account at a time, and none while the account is
		// being deleted.
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&user, userID).Error; err != nil {
			return fmt.Errorf("lock account: %w", err)
		}
		if !user.IsVerified {
			return ErrEmailNotVerified
		}
		owns, err := auth.HasProvider(tx, userID)
		if err != nil {
			return err
		}
		if owns {
			return ErrAlreadyProvider
		}
		categoryID, timezone, err := s.resolve(tx, in)
		if err != nil {
			return err
		}
		p := &models.ServiceProvider{
			ID: id, UserID: userID, CategoryID: categoryID, Slug: slugify(in.BusinessName), BusinessName: strings.TrimSpace(in.BusinessName), Description: strings.TrimSpace(in.Description),
			Address: strings.TrimSpace(in.Address), City: in.City, Phone: in.Phone, IsActive: true, Status: models.ProviderPending, Timezone: timezone,
			MinNoticeMinutes: models.DefaultMinNoticeMinutes, MaxAdvanceDays: models.DefaultMaxAdvanceDays, CancellationCutoffHours: models.DefaultCancellationCutoffHours,
		}
		create := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "slug"}}, DoNothing: true}).Omit(clause.Associations).Session(&gorm.Session{})
		res := create.Create(p)
		if res.Error == nil && res.RowsAffected == 0 {
			p.Slug += "-" + id[:8] // the plain name is taken
			res = create.Create(p)
		}
		if res.Error != nil || res.RowsAffected == 0 {
			return fmt.Errorf("save provider: %w", errors.Join(res.Error, errNoSlug))
		}
		// The applicant takes the appointments until others join.
		if err := tx.Omit(clause.Associations).Create(&models.Staff{ProviderID: id, IsActive: true}).Error; err != nil {
			return fmt.Errorf("save staff: %w", err)
		}
		return s.outbox.ProviderApplied(tx, id)
	})
	if err != nil {
		return nil, err
	}
	return s.GetProvider(id)
}

var errNoSlug = errors.New("no free address for the profile")

// UpdateProfile replaces the editable part of a profile.
func (s *Service) UpdateProfile(ctx context.Context, id string, in Profile) (*models.ServiceProvider, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var p models.ServiceProvider
		// The same lock bookings take, so no booking can start under the old
		// time zone while it changes.
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&p, "id = ?", id).Error; err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		categoryID, timezone, err := s.resolve(tx, in)
		if err != nil {
			return err
		}
		if in.Timezone == "" && in.City == p.City {
			timezone = p.Timezone
		}
		if timezone != p.Timezone {
			var upcoming int64
			if err := tx.Model(&models.Booking{}).Where("provider_id = ? AND status IN ? AND ends_at > ?", id,
				[]string{models.BookingStatusPending, models.BookingStatusConfirmed}, time.Now()).Count(&upcoming).Error; err != nil {
				return err
			}
			if upcoming > 0 {
				return ErrTimezoneLocked
			}
		}
		updates := map[string]any{"category_id": categoryID, "business_name": strings.TrimSpace(in.BusinessName), "description": strings.TrimSpace(in.Description),
			"address": strings.TrimSpace(in.Address), "city": in.City, "phone": in.Phone, "timezone": timezone}
		if in.IsActive != nil {
			updates["is_active"] = *in.IsActive
		}
		return tx.Model(&models.ServiceProvider{}).Where("id = ?", id).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	return s.GetProvider(id)
}

// Rules are a provider's booking rules.
type Rules struct {
	MinNoticeMinutes        *int `json:"min_notice_minutes" binding:"required,min=0,max=43200"`
	MaxAdvanceDays          *int `json:"max_advance_days" binding:"required,min=1,max=365"`
	BufferMinutes           *int `json:"buffer_minutes" binding:"required,min=0,max=240"`
	CancellationCutoffHours *int `json:"cancellation_cutoff_hours" binding:"required,min=0,max=720"`
	// AllowSeries stays as it is when it is missing.
	AllowSeries *bool `json:"allow_series"`
}

// UpdateRules changes the rules for new bookings. Existing bookings keep the
// terms they were made under.
func (s *Service) UpdateRules(ctx context.Context, id string, in Rules) (*models.ServiceProvider, error) {
	updates := map[string]any{"min_notice_minutes": *in.MinNoticeMinutes, "max_advance_days": *in.MaxAdvanceDays, "buffer_minutes": *in.BufferMinutes,
		"cancellation_cutoff_hours": *in.CancellationCutoffHours}
	if in.AllowSeries != nil {
		updates["allow_series"] = *in.AllowSeries
	}
	if err := s.db.WithContext(ctx).Model(&models.ServiceProvider{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return nil, fmt.Errorf("save booking rules: %w", err)
	}
	return s.GetProvider(id)
}

// Resubmit sends a rejected application back to the queue.
func (s *Service) Resubmit(ctx context.Context, id string) (*models.ServiceProvider, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.ServiceProvider{}).Where("id = ? AND status = ?", id, models.ProviderRejected).
			Updates(map[string]any{"status": models.ProviderPending, "status_reason": ""})
		if res.Error != nil {
			return fmt.Errorf("resubmit provider: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrNotRejected
		}
		return s.outbox.ProviderApplied(tx, id)
	})
	if err != nil {
		return nil, err
	}
	return s.GetProvider(id)
}

// Decisions an administrator can take, and the status each one may start from.
const (
	DecisionApprove = "approve"
	DecisionReject  = "reject"
	DecisionSuspend = "suspend"
	DecisionRestore = "restore"
)

var decisions = map[string]struct{ from, to string }{
	DecisionApprove: {models.ProviderPending, models.ProviderApproved},
	DecisionReject:  {models.ProviderPending, models.ProviderRejected},
	DecisionSuspend: {models.ProviderApproved, models.ProviderSuspended},
	DecisionRestore: {models.ProviderSuspended, models.ProviderApproved},
}

var (
	ErrOwnerSuspended = apierr.New(http.StatusConflict, "owner_suspended", "the owner's account is suspended; restore it first")
	ErrDecision       = apierr.New(http.StatusConflict, "decision_not_possible", "this decision does not fit the provider's current status")
	ErrReasonRequired = apierr.New(http.StatusBadRequest, "reason_required", "give the provider a reason")
)

// Decide applies an administrator's decision about a provider. Existing
// bookings of a suspended provider stay as they are: cancelling them is a
// separate decision, because it refunds customers.
func (s *Service) Decide(ctx context.Context, actorID uint, id, decision, reason string) (*models.ServiceProvider, error) {
	step, ok := decisions[decision]
	if !ok {
		return nil, apierr.Invalid("decision must be approve, reject, suspend or restore")
	}
	if step.to != models.ProviderApproved && reason == "" {
		return nil, ErrReasonRequired
	}
	p, err := s.GetProvider(id)
	if err != nil {
		return nil, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The account comes before the provider, as everywhere. It also keeps a
		// suspension from slipping in between.
		var owner models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&owner, p.UserID).Error; err != nil {
			return fmt.Errorf("lock owner: %w", err)
		}
		if step.to == models.ProviderApproved && owner.SuspendedAt != nil {
			return ErrOwnerSuspended
		}
		res := tx.Model(&models.ServiceProvider{}).Where("id = ? AND status = ?", id, step.from).
			Updates(map[string]any{"status": step.to, "status_reason": reason, "reviewed_by": actorID, "reviewed_at": time.Now()})
		if res.Error != nil {
			return fmt.Errorf("save decision: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrDecision
		}
		if err := audit.Record(tx, actorID, "provider."+decision, "provider:"+id, strings.TrimSuffix(p.BusinessName+": "+strings.TrimSpace(reason), ": ")); err != nil {
			return err
		}
		return s.outbox.ProviderDecided(tx, id)
	})
	if err != nil {
		return nil, err
	}
	return s.GetProvider(id)
}

// Offer is what an owner edits about a service.
type Offer struct {
	Name        string `json:"name" binding:"required,not_empty,max=255"`
	Description string `json:"description" binding:"max=1000"`
	Duration    int    `json:"duration" binding:"required,min=5,max=720"`
	// Price is a pointer because 0, a free service, is a valid price.
	Price     *int64 `json:"price" binding:"required,min=0,max=99999999"`
	IsActive  *bool  `json:"is_active"`
	SortOrder int    `json:"sort_order" binding:"min=0,max=1000"`
}

func (s *Service) ListServices(ctx context.Context, providerID string, page, limit int) ([]models.Service, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Service{}).Where("provider_id = ?", providerID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count services: %w", err)
	}
	var out []models.Service
	err := ordered(q).Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	return out, total, err
}

// GetService loads a service by ID whatever its state.
func (s *Service) GetService(id string) (*models.Service, error) {
	if !ids.Valid(id) {
		return nil, ErrServiceNotFound
	}
	var out models.Service
	err := s.db.First(&out, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrServiceNotFound
	}
	return &out, err
}

func (s *Service) CreateService(ctx context.Context, providerID string, in Offer) (*models.Service, error) {
	out := &models.Service{ProviderID: providerID, Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description), Duration: in.Duration, Price: *in.Price,
		IsActive: in.IsActive == nil || *in.IsActive, SortOrder: in.SortOrder}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProvider(tx, providerID); err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		var count int64
		if err := tx.Model(&models.Service{}).Where("provider_id = ?", providerID).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxServices {
			return ErrTooManyServices
		}
		if err := tx.Omit(clause.Associations).Create(out).Error; err != nil {
			return fmt.Errorf("save service: %w", err)
		}
		// Everybody does it until the owner says otherwise.
		return tx.Exec("INSERT INTO staff_services (staff_id, service_id, provider_id) SELECT id, ?, provider_id FROM staff WHERE provider_id = ? AND deleted_at IS NULL", out.ID, providerID).Error
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateService changes a service for new bookings; existing ones keep their
// name, price and length.
func (s *Service) UpdateService(ctx context.Context, id, providerID string, in Offer) (*models.Service, error) {
	if !ids.Valid(id) {
		return nil, ErrServiceNotFound
	}
	updates := map[string]any{"name": strings.TrimSpace(in.Name), "description": strings.TrimSpace(in.Description), "duration": in.Duration, "price": *in.Price, "sort_order": in.SortOrder}
	if in.IsActive != nil {
		updates["is_active"] = *in.IsActive
	}
	res := s.db.WithContext(ctx).Model(&models.Service{}).Where("id = ? AND provider_id = ?", id, providerID).Updates(updates)
	if res.Error != nil {
		return nil, fmt.Errorf("save service: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrServiceNotFound
	}
	return s.GetService(id)
}

// DeleteService archives a service. Its bookings stay valid.
func (s *Service) DeleteService(ctx context.Context, id, providerID string) error {
	if !ids.Valid(id) {
		return ErrServiceNotFound
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Delete(&models.Service{}, "id = ? AND provider_id = ?", id, providerID)
		if res.Error != nil {
			return fmt.Errorf("delete service: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrServiceNotFound
		}
		return tx.Delete(&models.StaffService{}, "service_id = ?", id).Error
	})
}

// Categories lists the categories customers and providers can choose.
func (s *Service) Categories(ctx context.Context) ([]models.Category, error) {
	var out []models.Category
	return out, s.db.WithContext(ctx).Where("is_active").Order("sort_order, slug").Find(&out).Error
}

// CityCount is a city with the number of providers customers can find there.
type CityCount struct {
	regions.City
	Providers int `json:"provider_count"`
}

func (s *Service) Cities(ctx context.Context) ([]CityCount, error) {
	var rows []struct {
		City string
		N    int
	}
	if err := s.db.WithContext(ctx).Model(&models.ServiceProvider{}).Select("city, COUNT(*) AS n").
		Where("status = ? AND is_active", models.ProviderApproved).Group("city").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("count providers per city: %w", err)
	}
	counts := map[string]int{}
	for _, r := range rows {
		counts[r.City] = r.N
	}
	out := make([]CityCount, 0, len(regions.Cities))
	for _, c := range regions.Cities {
		out = append(out, CityCount{City: c, Providers: counts[c.Name]})
	}
	return out, nil
}
