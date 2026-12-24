package availability

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"temu.in/backend/internal/models"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) CreateSchedule(schedule *models.AvailabilitySchedule) error {
	return r.db.Create(schedule).Error
}

func (r *Repository) GetSchedulesByProvider(providerID string) ([]models.AvailabilitySchedule, error) {
	var schedules []models.AvailabilitySchedule
	err := r.db.Where("provider_id = ?", providerID).Find(&schedules).Error
	return schedules, err
}

func (r *Repository) UpdateSchedule(id, providerID string, schedule *models.AvailabilitySchedule) error {
	result := r.db.Model(&models.AvailabilitySchedule{}).Where("id = ? AND provider_id = ?", id, providerID).Updates(map[string]interface{}{
		"day_of_week":  schedule.DayOfWeek,
		"start_time":   schedule.StartTime,
		"end_time":     schedule.EndTime,
		"is_available": schedule.IsAvailable,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) DeleteSchedule(id, providerID string) error {
	result := r.db.Where("id = ? AND provider_id = ?", id, providerID).Delete(&models.AvailabilitySchedule{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// nullableClock maps an empty clock string to SQL NULL. Full-day exceptions
// have no times, and Postgres rejects an empty string for a `time` column.
func nullableClock(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

func (r *Repository) CreateException(exception *models.AvailabilityException) error {
	tx := r.db.Omit(clause.Associations)
	if exception.StartTime == "" && exception.EndTime == "" {
		// Leave start_time/end_time NULL for a full-day exception.
		tx = tx.Omit(clause.Associations, "start_time", "end_time")
	}
	return tx.Create(exception).Error
}

func (r *Repository) GetExceptionsByProviderAndDateRange(providerID string, startDate, endDate time.Time) ([]models.AvailabilityException, error) {
	var exceptions []models.AvailabilityException
	err := r.db.Where("provider_id = ? AND date >= ? AND date <= ?", providerID, startDate, endDate).Find(&exceptions).Error
	return exceptions, err
}

func (r *Repository) UpdateException(id, providerID string, exception *models.AvailabilityException) error {
	result := r.db.Model(&models.AvailabilityException{}).Where("id = ? AND provider_id = ?", id, providerID).Updates(map[string]interface{}{
		"date":         exception.Date,
		"start_time":   nullableClock(exception.StartTime),
		"end_time":     nullableClock(exception.EndTime),
		"is_available": exception.IsAvailable,
		"reason":       exception.Reason,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *Repository) DeleteException(id, providerID string) error {
	result := r.db.Where("id = ? AND provider_id = ?", id, providerID).Delete(&models.AvailabilityException{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
