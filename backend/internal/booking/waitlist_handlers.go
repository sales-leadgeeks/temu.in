package booking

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

func (h *Handlers) registerWaitlist(rg *gin.RouterGroup) {
	rg.POST("/waitlist", h.JoinWaitlist)
	rg.GET("/waitlist", h.ListWaitlist)
	rg.DELETE("/waitlist/:entryId", h.LeaveWaitlist)
	rg.POST("/bookings/:bookingId/claim", h.Claim)
	rg.GET("/providers/:providerId/waitlist", h.ProviderWaitlist)
}

// waitDTO is what both sides see of a wish.
type waitDTO struct {
	ID          uint      `json:"id"`
	ServiceID   string    `json:"service_id"`
	ServiceName string    `json:"service_name"`
	StaffName   string    `json:"staff_name,omitempty"`
	Date        string    `json:"date"`
	FromTime    string    `json:"from_time"`
	ToTime      string    `json:"to_time"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
}

func newWaitDTO(e *models.WaitlistEntry) waitDTO {
	out := waitDTO{ID: e.ID, ServiceID: e.ServiceID, ServiceName: e.Service.Name, Date: e.Date.Format(localtime.DateLayout),
		FromTime: models.FormatClockHM(e.FromTime), ToTime: models.FormatClockHM(e.ToTime), Status: e.Status, CreatedAt: e.CreatedAt}
	if e.Staff != nil {
		out.StaffName = e.Staff.Name
	}
	return out
}

// WaitlistEntryDTO is a customer's own entry.
type WaitlistEntryDTO struct {
	waitDTO
	ProviderName  string `json:"provider_name"`
	ProviderSlug  string `json:"provider_slug"`
	TimezoneLabel string `json:"timezone_label"`
	// BookingID leads to the time that is offered or was accepted.
	BookingID *uint `json:"booking_id,omitempty"`
}

func newWaitlistEntryDTO(e *models.WaitlistEntry) WaitlistEntryDTO {
	return WaitlistEntryDTO{waitDTO: newWaitDTO(e), ProviderName: e.ServiceProvider.BusinessName, ProviderSlug: e.ServiceProvider.Slug,
		TimezoneLabel: localtime.Label(e.ServiceProvider.Timezone), BookingID: e.BookingID}
}

// ProviderWaitlistEntryDTO is the owner's view.
type ProviderWaitlistEntryDTO struct {
	waitDTO
	CustomerName string `json:"customer_name"`
}

type waitRequest struct {
	ProviderID string `json:"provider_id" binding:"required,uuid"`
	ServiceID  string `json:"service_id" binding:"required,uuid"`
	StaffID    string `json:"staff_id" binding:"omitempty,uuid"`
	Date       string `json:"date" binding:"required"`
	// The part of the day that suits; all of it by default.
	FromTime string `json:"from_time"`
	ToTime   string `json:"to_time"`
}

func (h *Handlers) JoinWaitlist(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req waitRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	bad := apierr.Invalid("date must be YYYY-MM-DD, and from_time before to_time as HH:MM")
	date, err := time.Parse(localtime.DateLayout, req.Date)
	from, to := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC), models.EndOfDayClock
	if err == nil && req.FromTime != "" {
		from, err = models.ParseClock(req.FromTime)
	}
	if err == nil && req.ToTime != "" {
		to, err = models.ParseClock(req.ToTime)
	}
	if err != nil || !from.Before(to) {
		apierr.Respond(c, bad)
		return
	}
	e, err := h.service.JoinWaitlist(c.Request.Context(), WaitInput{UserID: claims.UserID, ProviderID: req.ProviderID, ServiceID: req.ServiceID, StaffID: req.StaffID, Date: date, From: from, To: to})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"entry": newWaitlistEntryDTO(e)})
}

func (h *Handlers) ListWaitlist(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	entries, total, err := h.service.Waitlist(c.Request.Context(), claims.UserID, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]WaitlistEntryDTO, 0, len(entries))
	for i := range entries {
		out = append(out, newWaitlistEntryDTO(&entries[i]))
	}
	c.JSON(http.StatusOK, gin.H{"entries": out, "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) LeaveWaitlist(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	id, err := strconv.ParseUint(c.Param("entryId"), 10, 31)
	if err != nil {
		apierr.Respond(c, ErrWaitlistNotFound)
		return
	}
	if err := h.service.LeaveWaitlist(c.Request.Context(), uint(id), claims.UserID); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "you left the waitlist"})
}

func (h *Handlers) Claim(c *gin.Context) {
	h.customerAction(c, func(id, userID uint) (*models.Booking, error) {
		return h.service.Claim(c.Request.Context(), id, userID)
	})
}

func (h *Handlers) ProviderWaitlist(c *gin.Context) {
	providerID, ok := h.owned(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	entries, total, err := h.service.ProviderWaitlist(c.Request.Context(), providerID, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]ProviderWaitlistEntryDTO, 0, len(entries))
	for i := range entries {
		out = append(out, ProviderWaitlistEntryDTO{waitDTO: newWaitDTO(&entries[i]), CustomerName: entries[i].User.Name})
	}
	c.JSON(http.StatusOK, gin.H{"entries": out, "pagination": paging.Meta(page, limit, total)})
}
