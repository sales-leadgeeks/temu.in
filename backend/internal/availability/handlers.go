package availability

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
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

func (h *Handlers) Register(rg, private *gin.RouterGroup) {
	// Public: used by the booking flow.
	rg.GET("/providers/:providerId/availability", h.GetAvailableSlots)
	rg.GET("/providers/:providerId/availability/days", h.GetAvailableDays)

	private.GET("/providers/:providerId/hours", h.GetHours)
	private.PUT("/providers/:providerId/hours", h.SetHours)
	private.GET("/providers/:providerId/exceptions", h.ListExceptions)
	private.POST("/providers/:providerId/exceptions", h.AddExceptions)
	private.DELETE("/providers/:providerId/exceptions/:exceptionId", h.DeleteException)
}

// maxCalendarDays bounds one calendar request.
const maxCalendarDays = 62

// bookable resolves the provider and the length of the appointment a customer
// is looking for: that of a service, or of the booking they want to move, which
// keeps its length even when the service has changed or is gone.
func (h *Handlers) bookable(c *gin.Context) (*models.ServiceProvider, int, bool) {
	p, err := h.providers.GetProvider(c.Param("providerId"))
	if err != nil || p == nil || !p.Bookable() {
		apierr.Respond(c, ErrProviderUnavailable)
		return nil, 0, false
	}
	if raw := c.Query("duration"); raw != "" {
		minutes, err := strconv.Atoi(raw)
		if err != nil || minutes < 5 || minutes > 24*60 {
			apierr.Respond(c, apierr.Invalid("duration must be a number of minutes"))
			return nil, 0, false
		}
		return p, minutes, true
	}
	serviceID := c.Query("service_id")
	if serviceID == "" {
		apierr.Respond(c, apierr.Invalid("service_id or duration is required"))
		return nil, 0, false
	}
	svc, err := h.services.GetService(serviceID)
	if err != nil || svc == nil || !svc.IsActive || svc.ProviderID != p.ID {
		apierr.Respond(c, ErrServiceUnavailable)
		return nil, 0, false
	}
	return p, svc.Duration, true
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
	p, minutes, ok := h.bookable(c)
	if !ok {
		return
	}
	date, ok := queryDate(c, "date", localtime.Date(h.service.now(), p.Timezone))
	if !ok {
		return
	}
	slots, err := h.service.Slots(c.Request.Context(), p, minutes, date)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"date": date.Format(localtime.DateLayout), "provider_id": p.ID,
		"timezone": p.Timezone, "timezone_label": localtime.Label(p.Timezone), "slots": slots})
}

// GetAvailableDays counts the free slots of every date in a range.
func (h *Handlers) GetAvailableDays(c *gin.Context) {
	p, minutes, ok := h.bookable(c)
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
	days, err := h.service.Days(c.Request.Context(), p, minutes, from, to)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"provider_id": p.ID, "timezone": p.Timezone,
		"timezone_label": localtime.Label(p.Timezone), "days": days})
}

// owned checks that the caller may manage the provider in the path.
func (h *Handlers) owned(c *gin.Context) (string, bool) {
	id := c.Param("providerId")
	return id, auth.RequireProviderAccess(c, id, h.providers)
}

func (h *Handlers) GetHours(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	hours, err := h.service.Hours(c.Request.Context(), id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"hours": hours})
}

type hoursRequest struct {
	Hours []Window `json:"hours" binding:"required,max=70,dive"`
}

func (h *Handlers) SetHours(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req hoursRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	hours, err := h.service.SetHours(c.Request.Context(), id, req.Hours)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"hours": hours})
}

// ListExceptions lists exceptions from a date on, by default today.
func (h *Handlers) ListExceptions(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	p, err := h.providers.GetProvider(id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	from, ok := queryDate(c, "from", localtime.Date(h.service.now(), p.Timezone))
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	exceptions, total, err := h.service.Exceptions(c.Request.Context(), id, from, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"exceptions": newExceptions(exceptions), "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) AddExceptions(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req Exception
	if !validator.BindAndValidate(c, &req) {
		return
	}
	p, err := h.providers.GetProvider(id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	exceptions, err := h.service.AddExceptions(c.Request.Context(), p, req)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"exceptions": newExceptions(exceptions)})
}

func (h *Handlers) DeleteException(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	if err := h.service.DeleteException(c.Request.Context(), id, c.Param("exceptionId")); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "exception deleted"})
}
