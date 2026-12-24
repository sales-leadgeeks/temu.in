package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/validator"
)

var (
	ErrStaffNotFound    = apierr.New(http.StatusNotFound, "staff_not_found", "this person is not part of the business")
	ErrTooManyStaff     = apierr.New(http.StatusConflict, "too_many_staff", "the business has reached the maximum number of people")
	ErrLastStaff        = apierr.New(http.StatusConflict, "last_staff", "at least one person has to stay active")
	ErrStaffHasBookings = apierr.New(http.StatusConflict, "staff_has_bookings", "this person still has upcoming appointments; hand them to somebody else first")
	ErrStaffName        = apierr.New(http.StatusBadRequest, "staff_name_required", "a business with several people needs a name for each of them")
)

const maxStaff = 30

// Person is what an owner edits about somebody who takes appointments.
type Person struct {
	// Name may be empty only while the business has one person.
	Name       string   `json:"name" binding:"max=80"`
	IsActive   *bool    `json:"is_active"`
	SortOrder  int      `json:"sort_order" binding:"min=0,max=1000"`
	ServiceIDs []string `json:"service_ids" binding:"required,max=200,dive,uuid"`
}

// lockProvider serialises changes to the people of a business with each other
// and with bookings.
func lockProvider(tx *gorm.DB, id string) error {
	return tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id").First(&models.ServiceProvider{}, "id = ?", id).Error
}

func staffList(db *gorm.DB) *gorm.DB { return db.Order("sort_order, created_at, id") }

func (s *Service) ListStaff(ctx context.Context, providerID string, page, limit int) ([]models.Staff, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Staff{}).Where("provider_id = ?", providerID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count staff: %w", err)
	}
	var out []models.Staff
	err := staffList(q).Preload("Services").Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	return out, total, err
}

func findStaff(db *gorm.DB, id, providerID string) (*models.Staff, error) {
	if !ids.Valid(id) {
		return nil, ErrStaffNotFound
	}
	var out models.Staff
	err := db.Preload("Services").First(&out, "id = ? AND provider_id = ?", id, providerID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrStaffNotFound
	}
	return &out, err
}

// setSkills replaces what somebody does. Services of another business are
// refused.
func setSkills(tx *gorm.DB, staffID, providerID string, serviceIDs []string) error {
	wanted := slices.Compact(slices.Sorted(slices.Values(serviceIDs)))
	var known int64
	if err := tx.Model(&models.Service{}).Where("provider_id = ? AND id IN ?", providerID, wanted).Count(&known).Error; err != nil {
		return err
	}
	if int(known) != len(wanted) {
		return ErrServiceNotFound
	}
	if err := tx.Delete(&models.StaffService{}, "staff_id = ?", staffID).Error; err != nil {
		return err
	}
	if len(wanted) == 0 {
		return nil
	}
	rows := make([]models.StaffService, 0, len(wanted))
	for _, id := range wanted {
		rows = append(rows, models.StaffService{StaffID: staffID, ServiceID: id, ProviderID: providerID})
	}
	return tx.Create(&rows).Error
}

func (s *Service) CreateStaff(ctx context.Context, providerID string, in Person) (*models.Staff, error) {
	person := &models.Staff{ProviderID: providerID, Name: strings.TrimSpace(in.Name), IsActive: in.IsActive == nil || *in.IsActive, SortOrder: in.SortOrder}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProvider(tx, providerID); err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		var others []models.Staff
		if err := tx.Find(&others, "provider_id = ?", providerID).Error; err != nil {
			return err
		}
		if len(others) >= maxStaff {
			return ErrTooManyStaff
		}
		// Customers choose by name, so the first person needs one now as well.
		if person.Name == "" || slices.ContainsFunc(others, func(o models.Staff) bool { return o.Name == "" }) {
			return ErrStaffName
		}
		if err := tx.Omit(clause.Associations).Create(person).Error; err != nil {
			return fmt.Errorf("save staff: %w", err)
		}
		return setSkills(tx, person.ID, providerID, in.ServiceIDs)
	})
	if err != nil {
		return nil, err
	}
	return findStaff(s.db.WithContext(ctx), person.ID, providerID)
}

// UpdateStaff changes somebody. A person who is no longer active keeps the
// appointments they have and gets no new ones.
func (s *Service) UpdateStaff(ctx context.Context, id, providerID string, in Person) (*models.Staff, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProvider(tx, providerID); err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		person, err := findStaff(tx, id, providerID)
		if err != nil {
			return err
		}
		var others int64
		if err := tx.Model(&models.Staff{}).Where("provider_id = ? AND id <> ?", providerID, id).Count(&others).Error; err != nil {
			return err
		}
		name, active := strings.TrimSpace(in.Name), person.IsActive
		if in.IsActive != nil {
			active = *in.IsActive
		}
		if name == "" && others > 0 {
			return ErrStaffName
		}
		if !active {
			if err := othersActive(tx, id, providerID); err != nil {
				return err
			}
		}
		if err := tx.Model(&models.Staff{}).Where("id = ?", id).Updates(map[string]any{"name": name, "is_active": active, "sort_order": in.SortOrder}).Error; err != nil {
			return fmt.Errorf("save staff: %w", err)
		}
		return setSkills(tx, id, providerID, in.ServiceIDs)
	})
	if err != nil {
		return nil, err
	}
	return findStaff(s.db.WithContext(ctx), id, providerID)
}

func othersActive(tx *gorm.DB, id, providerID string) error {
	var n int64
	if err := tx.Model(&models.Staff{}).Where("provider_id = ? AND id <> ? AND is_active", providerID, id).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrLastStaff
	}
	return nil
}

// DeleteStaff removes somebody without upcoming appointments. Past ones keep
// the name.
func (s *Service) DeleteStaff(ctx context.Context, id, providerID string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockProvider(tx, providerID); err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		person, err := findStaff(tx, id, providerID)
		if err != nil {
			return err
		}
		if err := othersActive(tx, id, providerID); err != nil {
			return err
		}
		var upcoming int64
		if err := tx.Model(&models.Booking{}).Where("staff_id = ? AND status IN ? AND ends_at > ?", id,
			[]string{models.BookingStatusPending, models.BookingStatusConfirmed}, time.Now()).Count(&upcoming).Error; err != nil {
			return err
		}
		if upcoming > 0 {
			return ErrStaffHasBookings
		}
		// Their hours and days off mean nothing to the owner any more.
		for _, row := range []any{&models.AvailabilitySchedule{}, &models.AvailabilityException{}} {
			if err := tx.Delete(row, "staff_id = ?", id).Error; err != nil {
				return err
			}
		}
		return tx.Select("id").Delete(person).Error
	})
}

// PersonDTO is somebody customers can choose.
type PersonDTO struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ServiceIDs []string `json:"service_ids"`
}

func newPerson(m *models.Staff) PersonDTO {
	out := PersonDTO{ID: m.ID, Name: m.Name, ServiceIDs: make([]string, 0, len(m.Services))}
	for _, s := range m.Services {
		out.ServiceIDs = append(out.ServiceIDs, s.ServiceID)
	}
	return out
}

// StaffDTO is the owner's view.
type StaffDTO struct {
	PersonDTO
	IsActive  bool `json:"is_active"`
	SortOrder int  `json:"sort_order"`
}

func newStaff(m *models.Staff) StaffDTO {
	return StaffDTO{PersonDTO: newPerson(m), IsActive: m.IsActive, SortOrder: m.SortOrder}
}

func (h *Handlers) ListStaff(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	people, total, err := h.service.ListStaff(c.Request.Context(), id, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]StaffDTO, 0, len(people))
	for i := range people {
		out = append(out, newStaff(&people[i]))
	}
	c.JSON(http.StatusOK, gin.H{"staff": out, "pagination": paging.Meta(page, limit, total)})
}

// saveStaff serves both creating (without an ID) and updating.
func (h *Handlers) saveStaff(status int) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := h.owned(c)
		if !ok {
			return
		}
		var req Person
		if !validator.BindAndValidate(c, &req) {
			return
		}
		var person *models.Staff
		var err error
		if staffID := c.Param("staffId"); staffID != "" {
			person, err = h.service.UpdateStaff(c.Request.Context(), staffID, id, req)
		} else {
			person, err = h.service.CreateStaff(c.Request.Context(), id, req)
		}
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		c.JSON(status, gin.H{"staff": newStaff(person)})
	}
}

func (h *Handlers) DeleteStaff(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	if err := h.service.DeleteStaff(c.Request.Context(), c.Param("staffId"), id); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "staff removed"})
}
