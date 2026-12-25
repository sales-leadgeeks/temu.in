package booking

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/promo"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

type Handlers struct {
	service   *Service
	providers auth.ProviderLookup
	limits    *ratelimit.Limiter
}

func NewHandlers(service *Service, providers auth.ProviderLookup, limits *ratelimit.Limiter) *Handlers {
	return &Handlers{service: service, providers: providers, limits: limits}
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

	rg.GET("/providers/:providerId/bookings", h.ListForProvider)
	rg.POST("/providers/:providerId/bookings", h.CreateManual)
	rg.GET("/providers/:providerId/bookings/:bookingId", h.GetForProvider)
	rg.PUT("/providers/:providerId/bookings/:bookingId", h.MoveManual)
	rg.PUT("/providers/:providerId/bookings/:bookingId/staff", h.Assign)
	rg.POST("/bookings/series/preview", h.PreviewSeries)
	rg.GET("/bookings/:bookingId/series", h.Series)
	rg.GET("/bookings/:bookingId/slots", h.whereTo(h.service.availability.RespondSlots))
	rg.GET("/bookings/:bookingId/days", h.whereTo(h.service.availability.RespondDays))
	h.registerWaitlist(rg)
}

func bookingID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("bookingId"), 10, 31)
	if err != nil {
		apierr.Respond(c, ErrNotFound)
		return 0, false
	}
	return uint(id), true
}

func (h *Handlers) extras(ctx context.Context, ids ...uint) (x extras, err error) {
	if x.refunds, err = h.service.refunds(ctx, ids); err != nil {
		return x, err
	}
	x.reviews, err = h.service.reviews(ctx, ids)
	return x, err
}

// respond writes one booking the way its customer sees it.
func (h *Handlers) respond(c *gin.Context, status int, b *models.Booking) {
	x, err := h.extras(c.Request.Context(), b.ID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(status, gin.H{"booking": newCustomerBookingDTO(b, x, h.service.now())})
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
	h.respondList(c, bookings, total, page, limit)
}

func (h *Handlers) respondList(c *gin.Context, bookings []models.Booking, total int64, page, limit int) {
	ids := make([]uint, 0, len(bookings))
	for _, b := range bookings {
		ids = append(ids, b.ID)
	}
	x, err := h.extras(c.Request.Context(), ids...)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]CustomerBookingDTO, 0, len(bookings))
	for i := range bookings {
		out = append(out, newCustomerBookingDTO(&bookings[i], x, h.service.now()))
	}
	c.JSON(http.StatusOK, gin.H{"bookings": out, "pagination": paging.Meta(page, limit, total)})
}

type createBookingRequest struct {
	ProviderID   string          `json:"provider_id" binding:"required,uuid"`
	ServiceID    string          `json:"service_id" binding:"required,uuid"`
	StaffID      string          `json:"staff_id" binding:"omitempty,uuid"`
	CustomerName string          `json:"customer_name" binding:"required,not_empty,max=255"`
	Phone        string          `json:"phone" binding:"omitempty,phone"`
	Notes        string          `json:"notes" binding:"max=1000"`
	Slot         models.TimeSlot `json:"slot" binding:"required"`
	Repeat       *repeatRequest  `json:"repeat"`
	PromoCode    string          `json:"promo_code" binding:"max=40"`
}

// repeatRequest lists the later dates of a series.
type repeatRequest struct {
	EveryWeeks int      `json:"every_weeks" binding:"required,oneof=1 2"`
	Dates      []string `json:"dates" binding:"required,min=1,max=11"`
}

func (r *repeatRequest) parse() (*Repeat, error) {
	if r == nil {
		return nil, nil
	}
	out := &Repeat{EveryWeeks: r.EveryWeeks}
	for _, raw := range r.Dates {
		d, err := time.Parse(localtime.DateLayout, raw)
		if err != nil {
			return nil, apierr.Invalid("repeat.dates must be YYYY-MM-DD")
		}
		out.Dates = append(out.Dates, d)
	}
	return out, nil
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
	repeat, err := req.Repeat.parse()
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if len(key) > maxIdempotencyKey {
		apierr.Respond(c, apierr.Invalid("Idempotency-Key is too long"))
		return
	}
	// A refused code says as much here as on its own.
	if req.PromoCode != "" && !h.limits.Check(c, promo.LimitCheck, strconv.FormatUint(uint64(claims.UserID), 10)) {
		return
	}
	b, err := h.service.Create(c.Request.Context(), CreateInput{
		UserID: claims.UserID, ProviderID: req.ProviderID, ServiceID: req.ServiceID, StaffID: req.StaffID, CustomerName: strings.TrimSpace(req.CustomerName),
		Phone: req.Phone, Notes: strings.TrimSpace(req.Notes), Date: date, Start: start, End: end, Repeat: repeat, PromoCode: promo.Normalize(req.PromoCode), IdempotencyKey: key,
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

// Scopes of a change to an appointment of a series.
const (
	scopeOne       = "one"
	scopeFollowing = "following"
)

// whereTo answers with the times a booking can move to.
func (h *Handlers) whereTo(respond func(*gin.Context, *models.ServiceProvider, availability.Query)) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := auth.RequireClaims(c)
		if !ok {
			return
		}
		id, ok := bookingID(c)
		if !ok {
			return
		}
		p, q, err := h.service.WhereTo(c.Request.Context(), id, claims.UserID, c.Query("scope") == scopeFollowing)
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		respond(c, p, q)
	}
}

type rescheduleRequest struct {
	Slot  models.TimeSlot `json:"slot" binding:"required"`
	Scope string          `json:"scope" binding:"omitempty,oneof=one following"`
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
		move := h.service.Reschedule
		if req.Scope == scopeFollowing {
			move = h.service.RescheduleFollowing
		}
		if err := move(c.Request.Context(), id, userID, date, start, end); err != nil {
			return nil, err
		}
		return h.service.GetForCustomer(c.Request.Context(), id, userID)
	})
}

type cancelRequest struct {
	Reason string `json:"reason" binding:"required,not_empty,max=500"`
	Scope  string `json:"scope" binding:"omitempty,oneof=one following"`
	// CloseTime is for the provider: nobody else can have the time.
	CloseTime bool `json:"close_time"`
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
	case claims.Role == models.RoleAdmin:
		by = models.CancelledByAdmin
		if !auth.RecordAsAdmin(c, "booking:"+strconv.FormatUint(uint64(id), 10)) {
			return
		}
	default:
		// Do not reveal that somebody else's booking exists.
		apierr.Respond(c, ErrNotFound)
		return
	}
	options := CancelOptions{Following: req.Scope == scopeFollowing, CloseTime: req.CloseTime && by != models.CancelledByCustomer}
	if err := h.service.Cancel(ctx, id, by, strings.TrimSpace(req.Reason), options); err != nil {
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
		claims, ok := auth.RequireClaims(c)
		if !ok {
			return
		}
		if claims.Role != models.RoleAdmin && b.ServiceProvider.UserID != claims.UserID && (b.UserID == nil || *b.UserID != claims.UserID) {
			apierr.Respond(c, ErrNotFound) // do not reveal that it exists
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

// owned checks that the caller may manage the provider in the path.
func (h *Handlers) owned(c *gin.Context) (string, bool) {
	id := c.Param("providerId")
	return id, auth.RequireProviderAccess(c, id, h.providers)
}

func queryDate(c *gin.Context, name string) (*time.Time, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	v, err := time.Parse(localtime.DateLayout, raw)
	if err != nil {
		apierr.Respond(c, apierr.Invalid(name+" must be YYYY-MM-DD"))
		return nil, false
	}
	return &v, true
}

func (h *Handlers) ListForProvider(c *gin.Context) {
	providerID, ok := h.owned(c)
	if !ok {
		return
	}
	f := ProviderFilter{Status: c.Query("status"), StaffID: c.Query("staff_id"), Query: c.Query("q")}
	if f.StaffID != "" && !ids.Valid(f.StaffID) {
		apierr.Respond(c, availability.ErrStaffNotFound)
		return
	}
	if f.Status != "" && !slices.Contains(models.BookingStatuses, f.Status) {
		apierr.Respond(c, apierr.Invalid("unknown booking status"))
		return
	}
	if f.From, ok = queryDate(c, "from"); !ok {
		return
	}
	if f.To, ok = queryDate(c, "to"); !ok {
		return
	}
	f.Page, f.Limit = paging.Params(c)
	bookings, total, err := h.service.ListForProvider(c.Request.Context(), providerID, f)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]ProviderBookingDTO, 0, len(bookings))
	for i := range bookings {
		out = append(out, newProviderBookingDTO(&bookings[i]))
	}
	c.JSON(http.StatusOK, gin.H{"bookings": out, "pagination": paging.Meta(f.Page, f.Limit, total)})
}

// ofProvider loads a booking of the provider in the path.
func (h *Handlers) ofProvider(c *gin.Context) (*models.Booking, bool) {
	providerID, ok := h.owned(c)
	if !ok {
		return nil, false
	}
	id, ok := bookingID(c)
	if !ok {
		return nil, false
	}
	b, err := h.service.Get(c.Request.Context(), id)
	if err == nil && b.ProviderID != providerID {
		err = ErrNotFound
	}
	if err != nil {
		apierr.Respond(c, err)
		return nil, false
	}
	return b, true
}

func (h *Handlers) GetForProvider(c *gin.Context) {
	if b, ok := h.ofProvider(c); ok {
		c.JSON(http.StatusOK, gin.H{"booking": newProviderBookingDTO(b)})
	}
}

type manualRequest struct {
	ServiceID     string `json:"service_id" binding:"required,uuid"`
	StaffID       string `json:"staff_id" binding:"omitempty,uuid"`
	Date          string `json:"date" binding:"required"`
	StartTime     string `json:"start_time" binding:"required"`
	Duration      int    `json:"duration" binding:"omitempty,min=5,max=720"`
	Price         *int64 `json:"price" binding:"omitempty,min=0,max=99999999"`
	CustomerName  string `json:"customer_name" binding:"required,not_empty,max=255"`
	CustomerPhone string `json:"customer_phone" binding:"omitempty,phone"`
	Notes         string `json:"notes" binding:"max=1000"`
}

func parseStart(day, clock string) (date, start time.Time, err error) {
	bad := apierr.Invalid("date must be YYYY-MM-DD and start_time HH:MM")
	if date, err = time.Parse(localtime.DateLayout, day); err != nil {
		return date, start, bad
	}
	if start, err = time.Parse("15:04", clock); err != nil {
		return date, start, bad
	}
	return date, start, nil
}

func (h *Handlers) CreateManual(c *gin.Context) {
	providerID, ok := h.owned(c)
	if !ok {
		return
	}
	var req manualRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	date, start, err := parseStart(req.Date, req.StartTime)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	b, err := h.service.CreateManual(c.Request.Context(), ManualInput{ProviderID: providerID, ServiceID: req.ServiceID, StaffID: req.StaffID, CustomerName: strings.TrimSpace(req.CustomerName),
		CustomerPhone: req.CustomerPhone, Notes: strings.TrimSpace(req.Notes), Date: date, Start: start, Minutes: req.Duration, Price: req.Price})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"booking": newProviderBookingDTO(b)})
}

type moveRequest struct {
	Date      string `json:"date" binding:"required"`
	StartTime string `json:"start_time" binding:"required"`
}

func (h *Handlers) MoveManual(c *gin.Context) {
	b, ok := h.ofProvider(c)
	if !ok {
		return
	}
	var req moveRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	date, start, err := parseStart(req.Date, req.StartTime)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	if b, err = h.service.MoveManual(c.Request.Context(), b.ID, date, start); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": newProviderBookingDTO(b)})
}

type assignRequest struct {
	StaffID string `json:"staff_id" binding:"required,uuid"`
}

// Assign hands an appointment to somebody else of the business.
func (h *Handlers) Assign(c *gin.Context) {
	b, ok := h.ofProvider(c)
	if !ok {
		return
	}
	var req assignRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	b, err := h.service.Assign(c.Request.Context(), b.ID, req.StaffID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"booking": newProviderBookingDTO(b)})
}

type previewRequest struct {
	ProviderID string          `json:"provider_id" binding:"required,uuid"`
	ServiceID  string          `json:"service_id" binding:"required,uuid"`
	StaffID    string          `json:"staff_id" binding:"omitempty,uuid"`
	Slot       models.TimeSlot `json:"slot" binding:"required"`
	EveryWeeks int             `json:"every_weeks" binding:"required,oneof=1 2"`
	// Count includes the first appointment.
	Count int `json:"count" binding:"required,min=2,max=12"`
}

// OccurrenceDTO is one date of a possible series.
type OccurrenceDTO struct {
	models.TimeSlot
	Available bool   `json:"available"`
	Code      string `json:"code,omitempty"`
	StaffName string `json:"staff_name,omitempty"`
}

// PreviewSeries shows which dates of a series are free before anything is
// booked.
func (h *Handlers) PreviewSeries(c *gin.Context) {
	var req previewRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	date, start, end, err := parseSlot(req.Slot)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	found, err := h.service.PreviewSeries(c.Request.Context(), CreateInput{ProviderID: req.ProviderID, ServiceID: req.ServiceID, StaffID: req.StaffID, Date: date, Start: start, End: end}, req.EveryWeeks, req.Count)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]OccurrenceDTO, 0, len(found))
	for _, o := range found {
		out = append(out, OccurrenceDTO{TimeSlot: o.TimeSlot, Available: o.Code == "", Code: o.Code, StaffName: o.StaffName})
	}
	c.JSON(http.StatusOK, gin.H{"occurrences": out})
}

// Series lists the appointments a booking repeats with.
func (h *Handlers) Series(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	id, ok := bookingID(c)
	if !ok {
		return
	}
	found, err := h.service.SeriesOf(c.Request.Context(), id, claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.respondList(c, found, int64(len(found)), 1, maxOccurrences)
}
