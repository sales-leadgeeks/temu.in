package review

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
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

func (h *Handlers) Register(rg, private, admin *gin.RouterGroup) {
	rg.GET("/providers/:providerId/reviews", h.List)
	private.GET("/providers/:providerId/own-reviews", h.ListOwn)
	private.POST("/bookings/:bookingId/review", h.Create)
	private.PUT("/reviews/:reviewId/reply", h.Reply)
	admin.GET("/reviews", h.ListAll)
	admin.POST("/reviews/:reviewId/moderate", h.Moderate)
}

// DTO is a review as everybody sees it. The author is a first name with an
// initial, never an address.
type DTO struct {
	ID         string     `json:"id"`
	Rating     int        `json:"rating"`
	Comment    string     `json:"comment"`
	AuthorName string     `json:"author_name"`
	Reply      string     `json:"reply,omitempty"`
	RepliedAt  *time.Time `json:"replied_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

func publicName(name string) string {
	parts := strings.Fields(name)
	if len(parts) < 2 {
		return strings.Join(parts, "") // "" for a deleted account
	}
	return parts[0] + " " + string([]rune(parts[len(parts)-1])[:1]) + "."
}

func NewDTO(r *models.Review) DTO {
	return DTO{ID: r.ID, Rating: r.Rating, Comment: r.Comment, AuthorName: publicName(r.User.Name), Reply: r.Reply, RepliedAt: r.RepliedAt, CreatedAt: r.CreatedAt}
}

// AdminDTO adds what a moderator needs.
type AdminDTO struct {
	DTO
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	BookingID    uint   `json:"booking_id"`
	Status       string `json:"status"`
	HiddenReason string `json:"hidden_reason,omitempty"`
}

func newAdminDTO(r *models.Review) AdminDTO {
	return AdminDTO{DTO: NewDTO(r), ProviderID: r.ProviderID, ProviderName: r.Provider.BusinessName, BookingID: r.BookingID, Status: r.Status, HiddenReason: r.HiddenReason}
}

func queryRating(c *gin.Context) (int, bool) {
	raw := c.Query("rating")
	if raw == "" {
		return 0, true
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < 1 || v > 5 {
		apierr.Respond(c, apierr.Invalid("rating must be between 1 and 5"))
		return 0, false
	}
	return v, true
}

// List serves the public page of a provider.
func (h *Handlers) List(c *gin.Context) {
	p, err := h.providers.GetProvider(c.Param("providerId"))
	if err != nil || !p.Bookable() {
		apierr.Respond(c, auth.ErrProviderNotFound)
		return
	}
	h.list(c, p)
}

// ListOwn serves the owner, also while the business is not public.
func (h *Handlers) ListOwn(c *gin.Context) {
	if !auth.RequireProviderAccess(c, c.Param("providerId"), h.providers) {
		return
	}
	p, err := h.providers.GetProvider(c.Param("providerId"))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.list(c, p)
}

func (h *Handlers) list(c *gin.Context, p *models.ServiceProvider) {
	ctx := c.Request.Context()
	rating, ok := queryRating(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	reviews, total, err := h.service.List(ctx, Filter{ProviderID: p.ID, Status: models.ReviewPublished, Rating: rating, Page: page, Limit: limit})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	distribution, err := h.service.Distribution(ctx, p.ID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]DTO, 0, len(reviews))
	for i := range reviews {
		out = append(out, NewDTO(&reviews[i]))
	}
	c.JSON(http.StatusOK, gin.H{"reviews": out, "distribution": distribution, "rating_avg": p.RatingAvg, "rating_count": p.RatingCount,
		"pagination": paging.Meta(page, limit, total)})
}

type createRequest struct {
	Rating  int    `json:"rating" binding:"required,min=1,max=5"`
	Comment string `json:"comment" binding:"max=2000"`
}

func (h *Handlers) Create(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	bookingID, err := strconv.ParseUint(c.Param("bookingId"), 10, 31)
	if err != nil {
		apierr.Respond(c, ErrBookingNotFound)
		return
	}
	var req createRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	r, err := h.service.Create(c.Request.Context(), claims.UserID, uint(bookingID), req.Rating, strings.TrimSpace(req.Comment))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"review": NewDTO(r)})
}

type replyRequest struct {
	Reply string `json:"reply" binding:"max=1000"`
}

func (h *Handlers) Reply(c *gin.Context) {
	r, err := h.service.Get(c.Request.Context(), c.Param("reviewId"))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	if !auth.RequireProviderAccess(c, r.ProviderID, h.providers) {
		return
	}
	var req replyRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	if r, err = h.service.Reply(c.Request.Context(), r.ID, strings.TrimSpace(req.Reply)); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"review": NewDTO(r)})
}

func (h *Handlers) ListAll(c *gin.Context) {
	status := c.Query("status")
	if status != "" && status != models.ReviewPublished && status != models.ReviewHidden {
		apierr.Respond(c, apierr.Invalid("status must be published or hidden"))
		return
	}
	rating, ok := queryRating(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	reviews, total, err := h.service.List(c.Request.Context(), Filter{Status: status, Rating: rating, Page: page, Limit: limit})
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]AdminDTO, 0, len(reviews))
	for i := range reviews {
		out = append(out, newAdminDTO(&reviews[i]))
	}
	c.JSON(http.StatusOK, gin.H{"reviews": out, "pagination": paging.Meta(page, limit, total)})
}

type moderateRequest struct {
	Hide   *bool  `json:"hide" binding:"required"`
	Reason string `json:"reason" binding:"max=500"`
}

func (h *Handlers) Moderate(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req moderateRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	r, err := h.service.Moderate(c.Request.Context(), claims.UserID, c.Param("reviewId"), *req.Hide, req.Reason)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"review": newAdminDTO(r)})
}
