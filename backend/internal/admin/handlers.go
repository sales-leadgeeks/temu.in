package admin

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/catalog"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/validator"
)

type Handlers struct {
	service *Service
	catalog *catalog.Service
}

func NewHandlers(service *Service, providers *catalog.Service) *Handlers {
	return &Handlers{service: service, catalog: providers}
}

// Register mounts the routes on a group that already requires an
// administrator.
func (h *Handlers) Register(admin *gin.RouterGroup) {
	admin.GET("/users", h.ListUsers)
	admin.GET("/users/:userId", h.GetUser)
	admin.PUT("/users/:userId/role", h.SetRole)
	admin.POST("/users/:userId/suspend", h.Suspend)
	admin.POST("/users/:userId/restore", h.Restore)
	admin.POST("/users/:userId/reset-two-factor", h.ResetTwoFactor)
	admin.GET("/providers", h.ListProviders)
	admin.GET("/providers/:providerId", h.GetProvider)
	admin.POST("/providers/:providerId/decision", h.Decide)
	admin.GET("/bookings", h.ListBookings)
	admin.GET("/payments", h.ListPayments)
	admin.GET("/notifications", h.ListNotifications)
	admin.POST("/notifications/:notificationId/retry", h.RetryNotification)
	admin.GET("/categories", h.ListCategories)
	admin.POST("/categories", h.CreateCategory)
	admin.PUT("/categories/:categoryId", h.UpdateCategory)
	admin.GET("/audit", h.ListAudit)
}

func number(c *gin.Context, name string, missing *apierr.Error) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 31)
	if err != nil {
		apierr.Respond(c, missing)
		return 0, false
	}
	return uint(id), true
}

// actor is the administrator behind the request; the route group guarantees
// there is one.
func actor(c *gin.Context) uint {
	claims, _ := auth.ClaimsFromContext(c)
	return claims.UserID
}

// oneOf reads an optional query parameter with a fixed set of values.
func oneOf(c *gin.Context, name string, allowed ...string) (string, bool) {
	v := c.Query(name)
	if v != "" && !slices.Contains(allowed, v) {
		apierr.Respond(c, apierr.Invalid(name+" must be one of "+strings.Join(allowed, ", ")))
		return "", false
	}
	return v, true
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

func respondList[M, D any](c *gin.Context, key string, rows []M, total int64, err error, p, limit int, dto func(*M) D) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]D, 0, len(rows))
	for i := range rows {
		out = append(out, dto(&rows[i]))
	}
	c.JSON(http.StatusOK, gin.H{key: out, "pagination": paging.Meta(p, limit, total)})
}

// UserDTO is an account as an administrator sees it.
type UserDTO struct {
	ID               uint       `json:"id"`
	Email            string     `json:"email"`
	Name             string     `json:"name"`
	Phone            string     `json:"phone"`
	Role             string     `json:"role"`
	IsVerified       bool       `json:"is_verified"`
	TwoFactor        bool       `json:"two_factor"`
	SuspendedAt      *time.Time `json:"suspended_at,omitempty"`
	SuspensionReason string     `json:"suspension_reason,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

func newUserDTO(u *models.User) UserDTO {
	return UserDTO{ID: u.ID, Email: u.Email, Name: u.Name, Phone: u.Phone, Role: u.Role, IsVerified: u.IsVerified, TwoFactor: u.TwoFactorAt != nil, SuspendedAt: u.SuspendedAt,
		SuspensionReason: u.SuspensionReason, CreatedAt: u.CreatedAt}
}

func respondUser(c *gin.Context, u *models.User, err error) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": newUserDTO(u)})
}

func (h *Handlers) ListUsers(c *gin.Context) {
	role, ok := oneOf(c, "role", models.RoleUser, models.RoleAdmin)
	if !ok {
		return
	}
	status, ok := oneOf(c, "status", "active", "suspended")
	if !ok {
		return
	}
	f := UserFilter{Query: c.Query("q"), Role: role}
	if status != "" {
		f.Suspended = new(status == "suspended")
	}
	f.Page, f.Limit = paging.Params(c)
	users, total, err := h.service.Users(c.Request.Context(), f)
	respondList(c, "users", users, total, err, f.Page, f.Limit, newUserDTO)
}

func (h *Handlers) GetUser(c *gin.Context) {
	id, ok := number(c, "userId", ErrUserNotFound)
	if !ok {
		return
	}
	u, err := h.service.User(c.Request.Context(), id)
	respondUser(c, u, err)
}

type roleRequest struct {
	Role string `json:"role" binding:"required,oneof=user admin"`
}

func (h *Handlers) SetRole(c *gin.Context) {
	id, ok := number(c, "userId", ErrUserNotFound)
	if !ok {
		return
	}
	var req roleRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	u, err := h.service.SetRole(c.Request.Context(), actor(c), id, req.Role)
	respondUser(c, u, err)
}

type reasonRequest struct {
	Reason string `json:"reason" binding:"required,not_empty,max=500"`
}

func (h *Handlers) Suspend(c *gin.Context) {
	id, ok := number(c, "userId", ErrUserNotFound)
	if !ok {
		return
	}
	var req reasonRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	u, err := h.service.Suspend(c.Request.Context(), actor(c), id, strings.TrimSpace(req.Reason))
	respondUser(c, u, err)
}

func (h *Handlers) Restore(c *gin.Context) {
	id, ok := number(c, "userId", ErrUserNotFound)
	if !ok {
		return
	}
	u, err := h.service.Restore(c.Request.Context(), actor(c), id)
	respondUser(c, u, err)
}

// ResetTwoFactor switches the second factor of an account off.
func (h *Handlers) ResetTwoFactor(c *gin.Context) {
	id, ok := number(c, "userId", ErrUserNotFound)
	if !ok {
		return
	}
	u, err := h.service.ResetTwoFactor(c.Request.Context(), actor(c), id)
	respondUser(c, u, err)
}

// ProviderDTO is a business in the administrator's list.
type ProviderDTO struct {
	catalog.Summary
	Status       string    `json:"status"`
	StatusReason string    `json:"status_reason,omitempty"`
	IsActive     bool      `json:"is_active"`
	OwnerID      uint      `json:"owner_id"`
	OwnerName    string    `json:"owner_name"`
	OwnerEmail   string    `json:"owner_email"`
	CreatedAt    time.Time `json:"created_at"`
}

func newProviderDTO(p *models.ServiceProvider) ProviderDTO {
	return ProviderDTO{Summary: catalog.NewSummary(p), Status: p.Status, StatusReason: p.StatusReason, IsActive: p.IsActive,
		OwnerID: p.UserID, OwnerName: p.User.Name, OwnerEmail: p.User.Email, CreatedAt: p.CreatedAt}
}

func (h *Handlers) ListProviders(c *gin.Context) {
	status, ok := oneOf(c, "status", models.ProviderStatuses...)
	if !ok {
		return
	}
	f := ProviderFilter{Query: c.Query("q"), Status: status}
	f.Page, f.Limit = paging.Params(c)
	providers, total, err := h.service.Providers(c.Request.Context(), f)
	respondList(c, "providers", providers, total, err, f.Page, f.Limit, newProviderDTO)
}

func (h *Handlers) respondProvider(c *gin.Context, p *models.ServiceProvider) {
	owner, err := h.service.User(c.Request.Context(), p.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"provider": catalog.NewProfile(p), "owner": newUserDTO(owner)})
}

func (h *Handlers) GetProvider(c *gin.Context) {
	p, err := h.catalog.GetProvider(c.Param("providerId"))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.respondProvider(c, p)
}

type decisionRequest struct {
	Decision string `json:"decision" binding:"required,oneof=approve reject suspend restore"`
	Reason   string `json:"reason" binding:"max=500"`
}

func (h *Handlers) Decide(c *gin.Context) {
	var req decisionRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	p, err := h.catalog.Decide(c.Request.Context(), actor(c), c.Param("providerId"), req.Decision, strings.TrimSpace(req.Reason))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.respondProvider(c, p)
}

// BookingDTO is a booking as an administrator sees it.
type BookingDTO struct {
	ID            uint      `json:"id"`
	ProviderID    string    `json:"provider_id"`
	ProviderName  string    `json:"provider_name"`
	CustomerName  string    `json:"customer_name"`
	CustomerEmail string    `json:"customer_email"`
	CustomerPhone string    `json:"customer_phone"`
	ServiceName   string    `json:"service_name"`
	BookingDate   string    `json:"booking_date"`
	StartTime     string    `json:"start_time"`
	TimezoneLabel string    `json:"timezone_label"`
	StartsAt      time.Time `json:"starts_at"`
	Price         int64     `json:"price"`
	Status        string    `json:"status"`
	PaymentStatus string    `json:"payment_status"`
	Source        string    `json:"source"`
	OrderID       string    `json:"order_id,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

func newBookingDTO(b *models.Booking) BookingDTO {
	dto := BookingDTO{ID: b.ID, ProviderID: b.ProviderID, ProviderName: b.ServiceProvider.BusinessName, CustomerName: b.CustomerName, CustomerPhone: b.CustomerPhone,
		ServiceName: b.ServiceName, BookingDate: b.BookingDate.Format(localtime.DateLayout), StartTime: models.FormatClockHM(b.StartTime),
		TimezoneLabel: localtime.Label(b.ServiceProvider.Timezone), StartsAt: b.StartsAt.UTC(), Price: b.Price, Status: b.Status, PaymentStatus: b.PaymentStatus,
		Source: b.Source, CreatedAt: b.CreatedAt}
	if b.User != nil {
		dto.CustomerEmail = b.User.Email
	}
	if b.Payment != nil {
		dto.OrderID = b.Payment.OrderID
	}
	return dto
}

func (h *Handlers) ListBookings(c *gin.Context) {
	status, ok := oneOf(c, "status", models.BookingStatuses...)
	if !ok {
		return
	}
	f := BookingFilter{Query: strings.TrimSpace(c.Query("q")), Status: status}
	if id := c.Query("provider_id"); id != "" {
		p, err := h.catalog.GetProvider(id)
		if err != nil {
			apierr.Respond(c, err)
			return
		}
		f.ProviderID = p.ID
	}
	if f.From, ok = queryDate(c, "from"); !ok {
		return
	}
	if f.To, ok = queryDate(c, "to"); !ok {
		return
	}
	f.Page, f.Limit = paging.Params(c)
	bookings, total, err := h.service.Bookings(c.Request.Context(), f)
	respondList(c, "bookings", bookings, total, err, f.Page, f.Limit, newBookingDTO)
}

// PaymentDTO is a payment as an administrator sees it.
type PaymentDTO struct {
	ID             uint       `json:"id"`
	OrderID        string     `json:"order_id"`
	TransactionID  string     `json:"transaction_id,omitempty"`
	BookingID      *uint      `json:"booking_id,omitempty"`
	PaymentType    string     `json:"payment_type,omitempty"`
	Amount         int64      `json:"amount"`
	ReceivedAmount int64      `json:"received_amount"`
	Status         string     `json:"status"`
	PaidAt         *time.Time `json:"paid_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

func newPaymentDTO(p *models.Payment) PaymentDTO {
	return PaymentDTO{ID: p.ID, OrderID: p.OrderID, TransactionID: p.TransactionID, BookingID: p.BookingID, PaymentType: p.PaymentType, Amount: p.Amount,
		ReceivedAmount: p.ReceivedAmount, Status: p.Status, PaidAt: p.PaidAt, CreatedAt: p.CreatedAt}
}

func (h *Handlers) ListPayments(c *gin.Context) {
	status, ok := oneOf(c, "status", append(slices.Clone(models.OpenPaymentStatuses), models.PaymentStatusExpired, models.PaymentStatusCancelled,
		models.PaymentStatusSucceeded, models.PaymentStatusRefunded)...)
	if !ok {
		return
	}
	f := PaymentFilter{Query: strings.TrimSpace(c.Query("q")), Status: status}
	f.Page, f.Limit = paging.Params(c)
	payments, total, err := h.service.Payments(c.Request.Context(), f)
	respondList(c, "payments", payments, total, err, f.Page, f.Limit, newPaymentDTO)
}

// NotificationDTO describes a delivery, never the content of a message.
type NotificationDTO struct {
	ID             uint       `json:"id"`
	Type           string     `json:"type"`
	Channel        string     `json:"channel"`
	RecipientEmail string     `json:"recipient_email"`
	Status         string     `json:"status"`
	Attempts       int        `json:"attempts"`
	LastError      string     `json:"last_error,omitempty"`
	BookingID      *uint      `json:"booking_id,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	SentAt         *time.Time `json:"sent_at,omitempty"`
}

func newNotificationDTO(n *models.Notification) NotificationDTO {
	return NotificationDTO{ID: n.ID, Type: n.Type, Channel: n.Channel, RecipientEmail: n.RecipientEmail, Status: n.Status, Attempts: n.Attempts, LastError: n.LastError,
		BookingID: n.BookingID, CreatedAt: n.CreatedAt, SentAt: n.SentAt}
}

func (h *Handlers) ListNotifications(c *gin.Context) {
	status, ok := oneOf(c, "status", models.NotificationStatusPending, models.NotificationStatusProcessing, models.NotificationStatusRetry, models.NotificationStatusSent,
		models.NotificationStatusDeadLetter, models.NotificationStatusSkipped, models.NotificationStatusSuppressed)
	if !ok {
		return
	}
	p, limit := paging.Params(c)
	notifications, total, err := h.service.Notifications(c.Request.Context(), status, p, limit)
	respondList(c, "notifications", notifications, total, err, p, limit, newNotificationDTO)
}

func (h *Handlers) RetryNotification(c *gin.Context) {
	id, ok := number(c, "notificationId", ErrNotificationNotFound)
	if !ok {
		return
	}
	n, err := h.service.RetryNotification(c.Request.Context(), actor(c), id)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"notification": newNotificationDTO(n)})
}

// CategoryDTO is a category as administrators manage it.
type CategoryDTO struct {
	ID            uint   `json:"id"`
	Slug          string `json:"slug"`
	NameID        string `json:"name_id"`
	NameEN        string `json:"name_en"`
	SortOrder     int    `json:"sort_order"`
	IsActive      bool   `json:"is_active"`
	ProviderCount int64  `json:"provider_count"`
}

func newCategoryDTO(k *Category) CategoryDTO {
	return CategoryDTO{ID: k.ID, Slug: k.Slug, NameID: k.NameID, NameEN: k.NameEN, SortOrder: k.SortOrder, IsActive: k.IsActive, ProviderCount: k.Providers}
}

func (h *Handlers) ListCategories(c *gin.Context) {
	p, limit := paging.Params(c)
	categories, total, err := h.service.Categories(c.Request.Context(), p, limit)
	respondList(c, "categories", categories, total, err, p, limit, newCategoryDTO)
}

func (h *Handlers) CreateCategory(c *gin.Context) {
	var req CategoryInput
	if !validator.BindAndValidate(c, &req) {
		return
	}
	k, err := h.service.CreateCategory(c.Request.Context(), actor(c), req)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"category": newCategoryDTO(&Category{Category: *k})})
}

func (h *Handlers) UpdateCategory(c *gin.Context) {
	id, ok := number(c, "categoryId", ErrCategoryNotFound)
	if !ok {
		return
	}
	var req CategoryInput
	if !validator.BindAndValidate(c, &req) {
		return
	}
	k, err := h.service.UpdateCategory(c.Request.Context(), actor(c), id, req)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"category": newCategoryDTO(&Category{Category: *k})})
}

// AuditDTO is one recorded action.
type AuditDTO struct {
	ID         uint      `json:"id"`
	ActorID    uint      `json:"actor_id"`
	ActorEmail string    `json:"actor_email"`
	Action     string    `json:"action"`
	Target     string    `json:"target"`
	Details    string    `json:"details"`
	CreatedAt  time.Time `json:"created_at"`
}

func newAuditDTO(a *models.AdminAudit) AuditDTO {
	return AuditDTO{ID: a.ID, ActorID: a.ActorID, ActorEmail: a.Actor.Email, Action: a.Action, Target: a.Target, Details: a.Details, CreatedAt: a.CreatedAt}
}

func (h *Handlers) ListAudit(c *gin.Context) {
	f := AuditFilter{Query: strings.TrimSpace(c.Query("q")), Action: strings.TrimSpace(c.Query("action"))}
	var ok bool
	if f.From, ok = queryDate(c, "from"); !ok {
		return
	}
	if f.To, ok = queryDate(c, "to"); !ok {
		return
	}
	f.Page, f.Limit = paging.Params(c)
	entries, total, err := h.service.Audit(c.Request.Context(), f)
	respondList(c, "audit", entries, total, err, f.Page, f.Limit, newAuditDTO)
}
