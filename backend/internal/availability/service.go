// Package availability owns opening hours and turns them, together with the
// bookings, into the times a customer can choose.
package availability

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

var (
	ErrWindow            = apierr.New(http.StatusBadRequest, "invalid_hours", "times must be HH:MM and the start must be before the end")
	ErrWindowsOverlap    = apierr.New(http.StatusBadRequest, "overlapping_hours", "opening hours of the same day must not overlap")
	ErrExceptionRange    = apierr.New(http.StatusBadRequest, "date_out_of_range", "choose dates from today up to two years ahead, at most 92 days at once")
	ErrTooManyExceptions = apierr.New(http.StatusConflict, "too_many_exceptions", "remove some of the existing exceptions first")
	ErrExceptionNotFound = apierr.New(http.StatusNotFound, "exception_not_found", "exception not found")
)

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

// Window is one span of weekly opening hours, "HH:MM" in the provider's zone.
// "24:00" is the end of the day.
type Window struct {
	DayOfWeek int    `json:"day_of_week" binding:"min=0,max=6"` // 0 is Sunday
	StartTime string `json:"start_time" binding:"required"`
	EndTime   string `json:"end_time" binding:"required"`
}

// person finds somebody of the business, whether active or not.
func (s *Service) person(db *gorm.DB, providerID, staffID string) error {
	if !ids.Valid(staffID) {
		return ErrStaffNotFound
	}
	var n int64
	if err := db.Model(&models.Staff{}).Where("id = ? AND provider_id = ?", staffID, providerID).Count(&n).Error; err != nil {
		return fmt.Errorf("find staff: %w", err)
	}
	if n == 0 {
		return ErrStaffNotFound
	}
	return nil
}

// Hours lists somebody's weekly hours from Sunday to Saturday.
func (s *Service) Hours(ctx context.Context, providerID, staffID string) ([]Window, error) {
	db := s.db.WithContext(ctx)
	if err := s.person(db, providerID, staffID); err != nil {
		return nil, err
	}
	var rows []models.AvailabilitySchedule
	if err := db.Where("staff_id = ? AND is_available", staffID).Order("day_of_week, start_time").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("load opening hours: %w", err)
	}
	out := make([]Window, 0, len(rows))
	for _, r := range rows {
		out = append(out, Window{DayOfWeek: r.DayOfWeek, StartTime: clockHM(r.StartTime), EndTime: clockHM(r.EndTime)})
	}
	return out, nil
}

// clockHM shortens the "HH:MM:SS" PostgreSQL returns.
func clockHM(s string) string {
	if t, err := models.ParseClock(s); err == nil {
		return models.FormatClockHM(t)
	}
	return s
}

// SetHours replaces somebody's whole week. Existing bookings are not affected.
func (s *Service) SetHours(ctx context.Context, providerID, staffID string, week []Window) ([]Window, error) {
	type parsed struct{ day, start, end int }
	spans := make([]parsed, 0, len(week))
	rows := make([]models.AvailabilitySchedule, 0, len(week))
	for _, w := range week {
		span, ok := parseWindow(w.StartTime, w.EndTime)
		if !ok {
			return nil, ErrWindow
		}
		spans = append(spans, parsed{w.DayOfWeek, span.start, span.end})
		rows = append(rows, models.AvailabilitySchedule{ProviderID: providerID, StaffID: staffID, DayOfWeek: w.DayOfWeek, StartTime: w.StartTime, EndTime: w.EndTime, IsAvailable: true})
	}
	slices.SortFunc(spans, func(a, b parsed) int { return cmp.Or(a.day-b.day, a.start-b.start) })
	for i := 1; i < len(spans); i++ {
		if spans[i].day == spans[i-1].day && spans[i].start < spans[i-1].end {
			return nil, ErrWindowsOverlap
		}
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Two tabs saving at once must not leave a mixture of both weeks.
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).Select("id").First(&models.ServiceProvider{}, "id = ?", providerID).Error; err != nil {
			return err
		}
		if err := s.person(tx, providerID, staffID); err != nil {
			return err
		}
		if err := tx.Delete(&models.AvailabilitySchedule{}, "staff_id = ?", staffID).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		return tx.Omit(clause.Associations).Create(&rows).Error
	})
	if err != nil {
		return nil, fmt.Errorf("save opening hours: %w", err)
	}
	return s.Hours(ctx, providerID, staffID)
}

// Exception changes the opening hours of single dates: a closure of the whole
// day (no times), of a part of it, or extra opening hours.
type Exception struct {
	Date string `json:"date" binding:"required"`
	// EndDate repeats the exception on every date up to and including it.
	EndDate     string `json:"end_date"`
	StartTime   string `json:"start_time"`
	EndTime     string `json:"end_time"`
	IsAvailable bool   `json:"is_available"`
	Reason      string `json:"reason" binding:"max=200"`
	// StaffID limits the exception to one person. Without it the whole
	// business is meant.
	StaffID *string `json:"staff_id" binding:"omitempty,uuid"`
}

const (
	maxExceptionDays = 92
	// maxExceptions bounds the upcoming exceptions of a provider: every visitor
	// of its calendar pays for them.
	maxExceptions = 500
)

func (s *Service) AddExceptions(ctx context.Context, p *models.ServiceProvider, in Exception) ([]models.AvailabilityException, error) {
	if in.StartTime != "" || in.EndTime != "" || in.IsAvailable {
		if _, ok := parseWindow(in.StartTime, in.EndTime); !ok {
			return nil, ErrWindow
		}
	}
	first, err := time.Parse(localtime.DateLayout, in.Date)
	if err != nil {
		return nil, apierr.Invalid("date must be YYYY-MM-DD")
	}
	last := first
	if in.EndDate != "" {
		if last, err = time.Parse(localtime.DateLayout, in.EndDate); err != nil {
			return nil, apierr.Invalid("end_date must be YYYY-MM-DD")
		}
	}
	today := localtime.Date(s.now(), p.Timezone)
	if first.Before(today) || last.Before(first) || last.After(today.AddDate(2, 0, 0)) || last.Sub(first) >= maxExceptionDays*24*time.Hour {
		return nil, ErrExceptionRange
	}
	if in.StaffID != nil {
		if err := s.person(s.db.WithContext(ctx), p.ID, *in.StaffID); err != nil {
			return nil, err
		}
	}
	var rows []models.AvailabilityException
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		rows = append(rows, models.AvailabilityException{ProviderID: p.ID, StaffID: in.StaffID, Date: d, StartTime: in.StartTime, EndTime: in.EndTime, IsAvailable: in.IsAvailable, Reason: in.Reason})
	}
	q := s.db.WithContext(ctx).Omit(clause.Associations)
	if in.StartTime == "" {
		q = q.Omit(clause.Associations, "start_time", "end_time") // NULL means the whole day
	}
	var existing int64
	if err := s.db.WithContext(ctx).Model(&models.AvailabilityException{}).Where("provider_id = ? AND date >= ?", p.ID, today.Format(localtime.DateLayout)).Count(&existing).Error; err != nil {
		return nil, fmt.Errorf("count exceptions: %w", err)
	}
	if int(existing)+len(rows) > maxExceptions {
		return nil, ErrTooManyExceptions
	}
	if err := q.Create(&rows).Error; err != nil {
		return nil, fmt.Errorf("save exceptions: %w", err)
	}
	return rows, nil
}

func (s *Service) Exceptions(ctx context.Context, providerID string, from time.Time, page, limit int) ([]models.AvailabilityException, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.AvailabilityException{}).Where("provider_id = ? AND date >= ?", providerID, from.Format(localtime.DateLayout))
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count exceptions: %w", err)
	}
	var out []models.AvailabilityException
	err := q.Order("date, start_time, id").Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	return out, total, err
}

func (s *Service) DeleteException(ctx context.Context, providerID, id string) error {
	if !ids.Valid(id) {
		return ErrExceptionNotFound
	}
	res := s.db.WithContext(ctx).Delete(&models.AvailabilityException{}, "id = ? AND provider_id = ?", id, providerID)
	if res.Error != nil {
		return fmt.Errorf("delete exception: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrExceptionNotFound
	}
	return nil
}
