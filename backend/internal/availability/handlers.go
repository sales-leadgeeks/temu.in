package availability

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/validator"
)

type Handlers struct {
	service   *Service
	providers auth.ProviderLookup
	services  ServiceCatalog
}

type ServiceCatalog interface {
	GetService(id string) (*models.Service, error)
}

func NewHandlers(service *Service, providers auth.ProviderLookup, services ServiceCatalog) *Handlers {
	return &Handlers{service: service, providers: providers, services: services}
}

func (h *Handlers) Register(rg *gin.RouterGroup, authn gin.HandlerFunc) {
	// Public: used by the booking flow.
	rg.GET("/providers/:providerId/availability", h.GetAvailableSlots)
	rg.GET("/providers/:providerId/availability/days", h.GetAvailableDays)

	// Provider owner or admin.
	protected := rg.Group("/providers/:providerId", authn)
	protected.GET("/schedules", h.ListSchedules)
	protected.POST("/schedules", h.CreateSchedule)
	protected.PUT("/schedules/:id", h.UpdateSchedule)
	protected.DELETE("/schedules/:id", h.DeleteSchedule)
	protected.GET("/exceptions", h.ListExceptions)
	protected.POST("/exceptions", h.CreateException)
	protected.PUT("/exceptions/:id", h.UpdateException)
	protected.DELETE("/exceptions/:id", h.DeleteException)
}

// maxCalendarDays bounds one calendar request.
const maxCalendarDays = 62

// bookable resolves the provider and service a customer is looking at.
func (h *Handlers) bookable(c *gin.Context) (*models.ServiceProvider, *models.Service, bool) {
	p, err := h.providers.GetProvider(c.Param("providerId"))
	if err != nil || p == nil || !p.IsActive {
		apierr.Respond(c, ErrProviderUnavailable)
		return nil, nil, false
	}
	serviceID := c.Query("serviceId")
	if serviceID == "" {
		apierr.Respond(c, apierr.Invalid("serviceId is required"))
		return nil, nil, false
	}
	svc, err := h.services.GetService(serviceID)
	if err != nil || svc == nil || !svc.IsActive || svc.ProviderID != p.ID {
		apierr.Respond(c, ErrServiceUnavailable)
		return nil, nil, false
	}
	return p, svc, true
}

var (
	ErrProviderUnavailable = apierr.New(http.StatusNotFound, "provider_not_found", "provider not found")
	ErrServiceUnavailable  = apierr.New(http.StatusNotFound, "service_not_found", "service not found for this provider")
)

func queryDate(c *gin.Context, name string, fallback time.Time) (time.Time, bool) {
	raw := c.Query(name)
	if raw == "" {
		return fallback, true
	}
	date, err := time.Parse(localtime.DateLayout, raw)
	if err != nil {
		apierr.Respond(c, apierr.Invalid(name+" must be YYYY-MM-DD"))
		return time.Time{}, false
	}
	return date, true
}

// GetAvailableSlots lists the free slots of one date, by default today in the
// provider's time zone.
func (h *Handlers) GetAvailableSlots(c *gin.Context) {
	p, svc, ok := h.bookable(c)
	if !ok {
		return
	}
	date, ok := queryDate(c, "date", localtime.Date(h.service.now(), p.Timezone))
	if !ok {
		return
	}
	slots, err := h.service.Slots(c.Request.Context(), p, svc.Duration, date)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"date": date.Format(localtime.DateLayout), "provider_id": p.ID, "service_id": svc.ID,
		"timezone": p.Timezone, "timezone_label": localtime.Label(p.Timezone), "slots": slots})
}

// GetAvailableDays counts the free slots of every date in a range.
func (h *Handlers) GetAvailableDays(c *gin.Context) {
	p, svc, ok := h.bookable(c)
	if !ok {
		return
	}
	from, ok := queryDate(c, "from", localtime.Date(h.service.now(), p.Timezone))
	if !ok {
		return
	}
	to, ok := queryDate(c, "to", from.AddDate(0, 0, 30))
	if !ok {
		return
	}
	if to.Before(from) || to.Sub(from) >= maxCalendarDays*24*time.Hour {
		apierr.Respond(c, apierr.Invalid("the range must cover 1 to 62 days"))
		return
	}
	days, err := h.service.Days(c.Request.Context(), p, svc.Duration, from, to)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"provider_id": p.ID, "service_id": svc.ID, "timezone": p.Timezone,
		"timezone_label": localtime.Label(p.Timezone), "days": days})
}

func (h *Handlers) checkOwnership(c *gin.Context, providerID string) bool {
	return auth.RequireProviderAccess(c, providerID, h.providers)
}

// Schedules

type CreateScheduleRequest struct {
	DayOfWeek   int    `json:"day_of_week" binding:"min=0,max=6"`
	StartTime   string `json:"start_time" binding:"required,len=5"` // HH:MM
	EndTime     string `json:"end_time" binding:"required,len=5"`   // HH:MM
	IsAvailable *bool  `json:"is_available"`                        // omitted means available
}

// isAvailable returns the requested availability, defaulting to true when omitted.
func (r CreateScheduleRequest) isAvailable() bool {
	return r.IsAvailable == nil || *r.IsAvailable
}

func (h *Handlers) ListSchedules(c *gin.Context) {
	providerID := c.Param("providerId")
	if !h.checkOwnership(c, providerID) {
		return
	}

	schedules, err := h.service.GetSchedulesByProvider(providerID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"schedules": toScheduleDTOs(schedules)})
}

func (h *Handlers) CreateSchedule(c *gin.Context) {
	providerID := c.Param("providerId")
	if !h.checkOwnership(c, providerID) {
		return
	}

	var req CreateScheduleRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}

	schedule := &models.AvailabilitySchedule{
		ProviderID:  providerID,
		DayOfWeek:   req.DayOfWeek,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
		IsAvailable: req.isAvailable(),
	}

	if err := h.service.CreateSchedule(schedule); err != nil {
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"schedule": toScheduleDTO(*schedule)})
}

func (h *Handlers) UpdateSchedule(c *gin.Context) {
	providerID := c.Param("providerId")
	id := c.Param("id")
	if !h.checkOwnership(c, providerID) {
		return
	}

	var req CreateScheduleRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}

	schedule := &models.AvailabilitySchedule{
		ID:          id,
		ProviderID:  providerID,
		DayOfWeek:   req.DayOfWeek,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
		IsAvailable: req.isAvailable(),
	}

	if err := h.service.UpdateSchedule(id, providerID, schedule); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apierr.Respond(c, apierr.NotFound)
			return
		}
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"schedule": toScheduleDTO(*schedule)})
}

func (h *Handlers) DeleteSchedule(c *gin.Context) {
	providerID := c.Param("providerId")
	id := c.Param("id")
	if !h.checkOwnership(c, providerID) {
		return
	}

	if err := h.service.DeleteSchedule(id, providerID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apierr.Respond(c, apierr.NotFound)
			return
		}
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "schedule deleted"})
}

// Exceptions

type CreateExceptionRequest struct {
	Date        string `json:"date" binding:"required"` // YYYY-MM-DD
	StartTime   string `json:"start_time"`              // Optional
	EndTime     string `json:"end_time"`                // Optional
	IsAvailable bool   `json:"is_available"`
	Reason      string `json:"reason"`
}

func (h *Handlers) ListExceptions(c *gin.Context) {
	providerID := c.Param("providerId")
	if !h.checkOwnership(c, providerID) {
		return
	}
	p, err := h.providers.GetProvider(providerID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	startDate, ok := queryDate(c, "start_date", localtime.Date(h.service.now(), p.Timezone))
	if !ok {
		return
	}
	endDate, ok := queryDate(c, "end_date", startDate.AddDate(0, 3, 0))
	if !ok {
		return
	}

	exceptions, err := h.service.GetExceptionsByProviderAndDateRange(providerID, startDate, endDate)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"exceptions": toExceptionDTOs(exceptions)})
}

func (h *Handlers) CreateException(c *gin.Context) {
	providerID := c.Param("providerId")
	if !h.checkOwnership(c, providerID) {
		return
	}

	var req CreateExceptionRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}

	date, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		apierr.Respond(c, apierr.Invalid("date must be YYYY-MM-DD"))
		return
	}

	exception := &models.AvailabilityException{
		ProviderID:  providerID,
		Date:        date,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
		IsAvailable: req.IsAvailable,
		Reason:      req.Reason,
	}

	if err := h.service.CreateException(exception); err != nil {
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"exception": toExceptionDTO(*exception)})
}

func (h *Handlers) UpdateException(c *gin.Context) {
	providerID := c.Param("providerId")
	id := c.Param("id")
	if !h.checkOwnership(c, providerID) {
		return
	}

	var req CreateExceptionRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}

	date, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		apierr.Respond(c, apierr.Invalid("date must be YYYY-MM-DD"))
		return
	}

	exception := &models.AvailabilityException{
		ID:          id,
		ProviderID:  providerID,
		Date:        date,
		StartTime:   req.StartTime,
		EndTime:     req.EndTime,
		IsAvailable: req.IsAvailable,
		Reason:      req.Reason,
	}

	if err := h.service.UpdateException(id, providerID, exception); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apierr.Respond(c, apierr.NotFound)
			return
		}
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"exception": toExceptionDTO(*exception)})
}

func (h *Handlers) DeleteException(c *gin.Context) {
	providerID := c.Param("providerId")
	id := c.Param("id")
	if !h.checkOwnership(c, providerID) {
		return
	}

	if err := h.service.DeleteException(id, providerID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			apierr.Respond(c, apierr.NotFound)
			return
		}
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "exception deleted"})
}
