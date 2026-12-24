package availability

import (
	"time"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

// Service owns a provider's weekly schedule, its exceptions and the slots that
// follow from them.
type Service struct {
	repo *Repository
	now  func() time.Time
}

func NewService(repo *Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func validateSchedule(schedule *models.AvailabilitySchedule) error {
	if schedule.DayOfWeek < 0 || schedule.DayOfWeek > 6 {
		return apierr.Invalid("day_of_week must be between 0 (Sunday) and 6")
	}
	if _, ok := parseWindow(schedule.StartTime, schedule.EndTime); !ok {
		return apierr.Invalid("start_time and end_time must be HH:MM and start_time must be earlier")
	}
	return nil
}

func (s *Service) CreateSchedule(schedule *models.AvailabilitySchedule) error {
	if err := validateSchedule(schedule); err != nil {
		return err
	}
	return s.repo.CreateSchedule(schedule)
}

func (s *Service) GetSchedulesByProvider(providerID string) ([]models.AvailabilitySchedule, error) {
	return s.repo.GetSchedulesByProvider(providerID)
}

func (s *Service) UpdateSchedule(id, providerID string, schedule *models.AvailabilitySchedule) error {
	if err := validateSchedule(schedule); err != nil {
		return err
	}
	return s.repo.UpdateSchedule(id, providerID, schedule)
}

func (s *Service) DeleteSchedule(id, providerID string) error {
	return s.repo.DeleteSchedule(id, providerID)
}

// validateException accepts a full-day closure (no times), a timed closure or
// extra opening hours (times required). An available full-day exception would
// be a silent no-op, so it is rejected.
func validateException(e *models.AvailabilityException) error {
	if (e.StartTime == "") != (e.EndTime == "") {
		return apierr.Invalid("start_time and end_time must both be set or both be empty")
	}
	if e.StartTime == "" {
		if e.IsAvailable {
			return apierr.Invalid("start_time and end_time are required when is_available is true")
		}
		return nil
	}
	if _, ok := parseWindow(e.StartTime, e.EndTime); !ok {
		return apierr.Invalid("start_time and end_time must be HH:MM and start_time must be earlier")
	}
	return nil
}

func (s *Service) CreateException(exception *models.AvailabilityException) error {
	if err := validateException(exception); err != nil {
		return err
	}
	return s.repo.CreateException(exception)
}

func (s *Service) GetExceptionsByProviderAndDateRange(providerID string, startDate, endDate time.Time) ([]models.AvailabilityException, error) {
	return s.repo.GetExceptionsByProviderAndDateRange(providerID, startDate, endDate)
}

func (s *Service) UpdateException(id, providerID string, exception *models.AvailabilityException) error {
	if err := validateException(exception); err != nil {
		return err
	}
	return s.repo.UpdateException(id, providerID, exception)
}

func (s *Service) DeleteException(id, providerID string) error {
	return s.repo.DeleteException(id, providerID)
}
