package booking

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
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
}

func NewHandlers(service *Service, providers auth.ProviderLookup) *Handlers {
	return &Handlers{service: service, providers: providers}
}

// Register mounts the routes on an authenticated group.
func (h *Handlers) Register(rg *gin.RouterGroup) {
	rg.GET("/bookings", h.List)
	rg.POST("/bookings", h.Create)
	rg.GET("/bookings/:bookingId", h.GetByID)
	rg.PUT("/bookings/:bookingId", h.Reschedule)
	rg.POST("/bookings/:bookingId/pay", h.Pay)
	rg.POST("/bookings/:bookingId/payment/refresh", h.RefreshPayment)
	rg.POST("/bookings/:bookingId/cancel", h.Cancel)
	rg.POST("/bookings/:bookingId/complete", h.close(models.BookingStatusCompleted))
	rg.POST("/bookings/:bookingId/no-show", h.close(models.BookingStatusNoShow))

	rg.GET("/providers/:providerId/stats", h.GetProviderStats)
	rg.GET("/providers/:providerId/bookings", h.ListProviderBookings)
}

func bookingID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("bookingId"), 10, 31)
	if err != nil {
		apierr.Respond(c, ErrNotFound)
		return 0, false
	}
	return uint(id), true
}

// respond writes one booking the way its customer sees it.
func (h *Handlers) respond(c *gin.Context, status int, b *models.Booking) {
	refunds, err := h.service.refunds(c.Request.Context(), []uint{b.ID})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	var refund *models.Refund
	if r, ok := refunds[b.ID]; ok {
		refund = &r
	}
	c.JSON(status, gin.H{"booking": newCustomerBookingDTO(b, refund, h.service.now())})
}

func (h *Handlers) List(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	scope := c.Query("scope")
	if scope != "" && scope != ScopeUpcoming && scope != ScopePast {
		apierr.Respond(c, apierr.Invalid("scope must be upcoming or past"))
		return
	}
	page, limit := paging.Params(c)
	ctx := c.Request.Context()
	bookings, total, err := h.service.ListForCustomer(ctx, claims.UserID, scope, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	ids := make([]uint, 0, len(bookings))
	for _, b := range bookings {
		ids = append(ids, b.ID)
	}
	refunds, err := h.service.refunds(ctx, ids)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]CustomerBookingDTO, 0, len(bookings))
	for i := range bookings {
		var refund *models.Refund
		if r, ok := refunds[bookings[i].ID]; ok {
			refund = &r
		}
		out = append(out, newCustomerBookingDTO(&bookings[i], refund, h.service.now()))
	}
	c.JSON(http.StatusOK, gin.H{"bookings": out, "pagination": paging.Meta(page, limit, total)})
}

type createBookingRequest struct {
	ProviderID   string          `json:"providerId" binding:"required,uuid"`
	ServiceID    string          `json:"serviceId" binding:"required,uuid"`
	CustomerName string          `json:"customerName" binding:"required,not_empty,max=255"`
	Notes        string          `json:"notes" binding:"max=1000"`
	Slot         models.TimeSlot `json:"slot" binding:"required"`
}

func parseSlot(slot models.TimeSlot) (date, start, end time.Time, err error) {
	bad := apierr.Invalid("slot needs date (YYYY-MM-DD), start_time and end_time (HH:MM)")
	if date, err = time.Parse(localtime.DateLayout, slot.Date); err != nil {
		return date, start, end, bad
	}
	if start, err = time.Parse("15:04", slot.StartTime); err != nil {
		return date, start, end, bad
	}
	if end, err = models.ParseClock(slot.EndTime); err != nil || !start.Before(end) {
		return date, start, end, bad
	}
	return date, start, end, nil
}

const maxIdempotencyKey = 200

func (h *Handlers) Create(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req createBookingRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	date, start, end, err := parseSlot(req.Slot)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if len(key) > maxIdempotencyKey {
		apierr.Respond(c, apierr.Invalid("Idempotency-Key is too long"))
		return
	}
	b, err := h.service.Create(c.Request.Context(), CreateInput{
		UserID: claims.UserID, ProviderID: req.ProviderID, ServiceID: req.ServiceID, CustomerName: strings.TrimSpace(req.CustomerName),
		Notes: strings.TrimSpace(req.Notes), Date: date, Start: start, End: end, IdempotencyKey: key,
	})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.respond(c, http.StatusCreated, b)
}

// customerAction runs an operation on one of the caller's own bookings.
func (h *Handlers) customerAction(c *gin.Context, action func(id, userID uint) (*models.Booking, error)) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	id, ok := bookingID(c)
	if !ok {
		return
	}
	b, err := action(id, claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.respond(c, http.StatusOK, b)
}

func (h *Handlers) GetByID(c *gin.Context) {
	h.customerAction(c, func(id, userID uint) (*models.Booking, error) {
		return h.service.GetForCustomer(c.Request.Context(), id, userID)
	})
}

func (h *Handlers) Pay(c *gin.Context) {
	h.customerAction(c, func(id, userID uint) (*models.Booking, error) { return h.service.Pay(c.Request.Context(), id, userID) })
}

func (h *Handlers) RefreshPayment(c *gin.Context) {
	h.customerAction(c, func(id, userID uint) (*models.Booking, error) {
		return h.service.RefreshPayment(c.Request.Context(), id, userID)
	})
}

type rescheduleRequest struct {
	Slot models.TimeSlot `json:"slot" binding:"required"`
}

func (h *Handlers) Reschedule(c *gin.Context) {
	var req rescheduleRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	date, start, end, err := parseSlot(req.Slot)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.customerAction(c, func(id, userID uint) (*models.Booking, error) {
		if err := h.service.Reschedule(c.Request.Context(), id, userID, date, start, end); err != nil {
			return nil, err
		}
		return h.service.GetForCustomer(c.Request.Context(), id, userID)
	})
}

type cancelRequest struct {
	Reason string `json:"reason" binding:"required,not_empty,max=500"`
}

// Cancel serves the customer, the provider and administrators. Who is asking
// decides the refund.
func (h *Handlers) Cancel(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	id, ok := bookingID(c)
	if !ok {
		return
	}
	var req cancelRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	ctx := c.Request.Context()
	b, err := h.service.Get(ctx, id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	var by string
	switch {
	case b.UserID != nil && *b.UserID == claims.UserID:
		by = models.CancelledByCustomer
	case b.ServiceProvider.UserID == claims.UserID:
		by = models.CancelledByProvider
	case claims.Role == "admin":
		by = models.CancelledByAdmin
	default:
		// Do not reveal that somebody else's booking exists.
		apierr.Respond(c, ErrNotFound)
		return
	}
	if err := h.service.Cancel(ctx, id, by, strings.TrimSpace(req.Reason)); err != nil {
		apierr.Respond(c, err)
		return
	}
	if by == models.CancelledByCustomer {
		if b, err = h.service.GetForCustomer(ctx, id, claims.UserID); err != nil {
			apierr.Respond(c, err)
			return
		}
		h.respond(c, http.StatusOK, b)
		return
	}
	h.respondProvider(c, id)
}

func (h *Handlers) respondProvider(c *gin.Context, id uint) {
	b, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": newProviderBookingDTO(b)})
}

// close lets the provider or an admin record how an appointment ended.
func (h *Handlers) close(status string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id, ok := bookingID(c)
		if !ok {
			return
		}
		b, err := h.service.Get(c.Request.Context(), id)
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		if !auth.RequireProviderAccess(c, b.ProviderID, h.providers) {
			return
		}
		if err := h.service.Close(c.Request.Context(), id, status); err != nil {
			apierr.Respond(c, err)
			return
		}
		h.respondProvider(c, id)
	}
}

func (h *Handlers) GetProviderStats(c *gin.Context) {
	providerID := c.Param("providerId")
	if !auth.RequireProviderAccess(c, providerID, h.providers) {
		return
	}
	stats, err := h.service.Stats(c.Request.Context(), providerID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"stats": stats})
}

func (h *Handlers) ListProviderBookings(c *gin.Context) {
	providerID := c.Param("providerId")
	if !auth.RequireProviderAccess(c, providerID, h.providers) {
		return
	}
	status := c.Query("status")
	if status != "" && !slices.Contains(models.BookingStatuses, status) {
		apierr.Respond(c, apierr.Invalid("unknown booking status"))
		return
	}
	page, limit := paging.Params(c)
	bookings, total, err := h.service.ListForProvider(c.Request.Context(), providerID, status, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]ProviderBookingDTO, 0, len(bookings))
	for i := range bookings {
		out = append(out, newProviderBookingDTO(&bookings[i]))
	}
	c.JSON(http.StatusOK, gin.H{"bookings": out, "pagination": paging.Meta(page, limit, total)})
}
