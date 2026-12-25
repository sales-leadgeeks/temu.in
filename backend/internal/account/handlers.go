package account

import (
	"bytes"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

// Somebody holding an unlocked phone must not be able to guess the password.
var limitPassword = ratelimit.Rule{Name: "account-password", Limit: 10, Window: 15 * time.Minute}
var limitExport = ratelimit.Rule{Name: "account-export", Limit: 5, Window: time.Hour}

type Handlers struct {
	service *Service
	limits  *ratelimit.Limiter
}

func NewHandlers(service *Service, limits *ratelimit.Limiter) *Handlers {
	return &Handlers{service: service, limits: limits}
}

func (h *Handlers) Register(private *gin.RouterGroup) {
	private.GET("/me", h.Get)
	private.PUT("/me", h.Update)
	private.DELETE("/me", h.Delete)
	private.PUT("/me/password", h.ChangePassword)
	private.GET("/me/export", h.Export)
	h.registerSecurity(private)
}

func (h *Handlers) limited(c *gin.Context, rule ratelimit.Rule, claims *auth.Claims) bool {
	return !h.limits.Check(c, rule, strconv.FormatUint(uint64(claims.UserID), 10))
}

func (h *Handlers) Get(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	u, err := h.service.Get(c.Request.Context(), claims.UserID)
	h.respond(c, u, err)
}

func (h *Handlers) respond(c *gin.Context, u *models.User, err error) {
	var owns bool
	if err == nil {
		owns, err = auth.HasProvider(h.service.db.WithContext(c.Request.Context()), u.ID)
	}
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"user": auth.NewUserDTO(u, owns)})
}

func (h *Handlers) Update(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req Settings
	if !validator.BindAndValidate(c, &req) {
		return
	}
	u, err := h.service.Update(c.Request.Context(), claims.UserID, req)
	h.respond(c, u, err)
}

type changePasswordRequest struct {
	Current string `json:"current_password" binding:"required,max=1000"`
	New     string `json:"new_password" binding:"required"`
}

func (h *Handlers) ChangePassword(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req changePasswordRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, limitPassword, claims) {
		return
	}
	if err := h.service.ChangePassword(c.Request.Context(), claims.UserID, claims.SessionID, req.Current, req.New); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "password updated"})
}

type deleteRequest struct {
	Password string `json:"password" binding:"required,max=1000"`
}

func (h *Handlers) Delete(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req deleteRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, limitPassword, claims) {
		return
	}
	if err := h.service.Delete(c.Request.Context(), claims.UserID, req.Password); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "account deleted"})
}

func (h *Handlers) Export(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok || h.limited(c, limitExport, claims) {
		return
	}
	// Built completely first, so a failure is an error and not half a file.
	var buf bytes.Buffer
	if err := h.service.Export(c.Request.Context(), claims.UserID, &buf); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="temu-in-data.json"`)
	c.Data(http.StatusOK, "application/json; charset=utf-8", buf.Bytes())
}
