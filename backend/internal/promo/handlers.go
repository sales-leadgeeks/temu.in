package promo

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
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

// Catalog finds what a customer wants to book.
type Catalog interface {
	auth.ProviderLookup
	GetService(id string) (*models.Service, error)
}

// LimitCheck stops guessing codes, here and by trying to book.
var LimitCheck = ratelimit.Rule{Name: "promo-check", Limit: 20, Window: 10 * time.Minute}

type Handlers struct {
	service *Service
	catalog Catalog
	limits  *ratelimit.Limiter
}

func NewHandlers(service *Service, catalog Catalog, limits *ratelimit.Limiter) *Handlers {
	return &Handlers{service: service, catalog: catalog, limits: limits}
}

func (h *Handlers) Register(private, admin *gin.RouterGroup) {
	private.POST("/promo-codes/check", h.Check)
	mine := private.Group("/providers/:providerId/promo-codes")
	mine.GET("", h.scoped(h.list))
	mine.POST("", h.scoped(h.create))
	mine.PUT("/:promoId", h.scoped(h.update))
	everywhere := func(next func(*gin.Context, *string)) gin.HandlerFunc {
		return func(c *gin.Context) { next(c, nil) }
	}
	admin.GET("/promo-codes", everywhere(h.list))
	admin.POST("/promo-codes", everywhere(h.create))
	admin.PUT("/promo-codes/:promoId", everywhere(h.update))
}

// scoped limits a handler to the business in the path.
func (h *Handlers) scoped(next func(*gin.Context, *string)) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("providerId")
		if auth.RequireProviderAccess(c, id, h.catalog) {
			next(c, &id)
		}
	}
}

type DTO struct {
	ID                 uint   `json:"id"`
	Code               string `json:"code"`
	Kind               string `json:"kind"`
	Value              int64  `json:"value"`
	MaxDiscount        *int64 `json:"max_discount,omitempty"`
	MinPrice           int64  `json:"min_price"`
	StartsOn           string `json:"starts_on,omitempty"`
	EndsOn             string `json:"ends_on,omitempty"`
	MaxUses            *int   `json:"max_uses,omitempty"`
	MaxUsesPerCustomer *int   `json:"max_uses_per_customer,omitempty"`
	IsActive           bool   `json:"is_active"`
	Uses               int    `json:"uses"`
	Discounted         int64  `json:"discounted"`
}

func newDTO(u *Usage) DTO {
	day := func(d *time.Time) string {
		if d == nil {
			return ""
		}
		return d.Format(localtime.DateLayout)
	}
	return DTO{ID: u.ID, Code: u.Code, Kind: u.Kind, Value: u.Value, MaxDiscount: u.MaxDiscount, MinPrice: u.MinPrice, StartsOn: day(u.StartsOn), EndsOn: day(u.EndsOn),
		MaxUses: u.MaxUses, MaxUsesPerCustomer: u.MaxUsesPerCustomer, IsActive: u.IsActive, Uses: u.Uses, Discounted: u.Discounted}
}

type limitsRequest struct {
	StartsOn           string `json:"starts_on"`
	EndsOn             string `json:"ends_on"`
	MaxUses            *int   `json:"max_uses" binding:"omitempty,min=1,max=1000000"`
	MaxUsesPerCustomer *int   `json:"max_uses_per_customer" binding:"omitempty,min=1,max=1000"`
	IsActive           *bool  `json:"is_active"`
}

func (r limitsRequest) parse() (Limits, error) {
	out := Limits{MaxUses: r.MaxUses, MaxUsesPerCustomer: r.MaxUsesPerCustomer, IsActive: r.IsActive == nil || *r.IsActive}
	for raw, into := range map[*string]**time.Time{&r.StartsOn: &out.StartsOn, &r.EndsOn: &out.EndsOn} {
		if *raw == "" {
			continue
		}
		d, err := time.Parse(localtime.DateLayout, *raw)
		if err != nil {
			return out, apierr.Invalid("dates must be YYYY-MM-DD")
		}
		*into = &d
	}
	return out, nil
}

type createRequest struct {
	Code        string `json:"code" binding:"required,max=40"`
	Kind        string `json:"kind" binding:"required,oneof=percent fixed"`
	Value       int64  `json:"value" binding:"required,min=1,max=99999999"`
	MaxDiscount *int64 `json:"max_discount" binding:"omitempty,min=1,max=99999999"`
	MinPrice    int64  `json:"min_price" binding:"min=0,max=99999999"`
	limitsRequest
}

func validCode(code string) bool {
	if len(code) < 3 || len(code) > 30 {
		return false
	}
	for _, r := range code {
		if (r < 'A' || r > 'Z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func (h *Handlers) list(c *gin.Context, providerID *string) {
	page, limit := paging.Params(c)
	found, total, err := h.service.List(c.Request.Context(), providerID, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]DTO, 0, len(found))
	for i := range found {
		out = append(out, newDTO(&found[i]))
	}
	c.JSON(http.StatusOK, gin.H{"promo_codes": out, "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) create(c *gin.Context, providerID *string) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req createRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	if !validCode(Normalize(req.Code)) {
		apierr.Respond(c, apierr.Invalid("a code has 3 to 30 letters and digits"))
		return
	}
	l, err := req.parse()
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	p, err := h.service.Create(c.Request.Context(), claims.UserID, models.PromoCode{ProviderID: providerID, Code: req.Code, Kind: req.Kind, Value: req.Value, MaxDiscount: req.MaxDiscount,
		MinPrice: req.MinPrice, StartsOn: l.StartsOn, EndsOn: l.EndsOn, MaxUses: l.MaxUses, MaxUsesPerCustomer: l.MaxUsesPerCustomer, IsActive: l.IsActive})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"promo_code": newDTO(p)})
}

func (h *Handlers) update(c *gin.Context, providerID *string) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	id, err := strconv.ParseUint(c.Param("promoId"), 10, 31)
	if err != nil {
		apierr.Respond(c, ErrNotFound)
		return
	}
	var req limitsRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	l, err := req.parse()
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	p, err := h.service.Update(c.Request.Context(), claims.UserID, providerID, uint(id), l)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"promo_code": newDTO(p)})
}

type checkRequest struct {
	ProviderID string `json:"provider_id" binding:"required,uuid"`
	ServiceID  string `json:"service_id" binding:"required,uuid"`
	Code       string `json:"code" binding:"required,max=40"`
}

// Check tells a customer what a code is worth for a service. The booking checks
// it again.
func (h *Handlers) Check(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req checkRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, LimitCheck, strconv.FormatUint(uint64(claims.UserID), 10)) {
		return
	}
	provider, err := h.catalog.GetProvider(req.ProviderID)
	if err != nil || !provider.Bookable() {
		apierr.Respond(c, auth.ErrProviderNotFound)
		return
	}
	service, err := h.catalog.GetService(req.ServiceID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	if service.ProviderID != provider.ID {
		apierr.Respond(c, ErrInvalid)
		return
	}
	p, discount, err := h.service.Preview(c.Request.Context(), provider, service, req.Code, claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": p.Code, "discount": discount, "price": service.Price - discount})
}
