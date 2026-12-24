package availability

import (
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// ExceptionDTO is one date with different hours. Missing times mean the whole
// day.
type ExceptionDTO struct {
	ID          string `json:"id"`
	Date        string `json:"date"`
	StartTime   string `json:"start_time,omitempty"`
	EndTime     string `json:"end_time,omitempty"`
	IsAvailable bool   `json:"is_available"`
	Reason      string `json:"reason"`
	// StaffID is missing when the exception applies to the whole business.
	StaffID *string `json:"staff_id,omitempty"`
}

func newExceptions(in []models.AvailabilityException) []ExceptionDTO {
	out := make([]ExceptionDTO, 0, len(in))
	for _, e := range in {
		dto := ExceptionDTO{ID: e.ID, Date: e.Date.Format(localtime.DateLayout), IsAvailable: e.IsAvailable, Reason: e.Reason, StaffID: e.StaffID}
		if e.StartTime != "" {
			dto.StartTime, dto.EndTime = clockHM(e.StartTime), clockHM(e.EndTime)
		}
		out = append(out, dto)
	}
	return out
}
