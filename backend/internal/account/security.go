package account

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/validator"
)

func (h *Handlers) registerSecurity(private *gin.RouterGroup) {
	private.GET("/me/sessions", h.Sessions)
	private.DELETE("/me/sessions", h.EndOtherSessions)
	private.DELETE("/me/sessions/:sessionId", h.EndSession)
	private.GET("/me/two-factor", h.TwoFactor)
	private.POST("/me/two-factor", h.BeginTwoFactor)
	private.POST("/me/two-factor/confirm", h.ConfirmTwoFactor)
	private.POST("/me/two-factor/recovery-codes", h.RenewRecoveryCodes)
	private.DELETE("/me/two-factor", h.DisableTwoFactor)
	private.DELETE("/me/google", h.UnlinkGoogle)
}

func (h *Handlers) Sessions(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	found, err := h.service.auth.Sessions(c.Request.Context(), claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]auth.SessionDTO, 0, len(found))
	for _, s := range found {
		out = append(out, auth.SessionDTO{ID: s.ID, CreatedAt: s.CreatedAt, LastUsedAt: s.LastUsedAt, IP: s.IP, UserAgent: s.UserAgent, Current: s.ID == claims.SessionID})
	}
	c.JSON(http.StatusOK, gin.H{"sessions": out})
}

func (h *Handlers) EndSession(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	id := c.Param("sessionId")
	if !ids.Valid(id) {
		apierr.Respond(c, auth.ErrSessionNotFound)
		return
	}
	if err := h.service.auth.EndSession(c.Request.Context(), claims.UserID, id); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) EndOtherSessions(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	if err := h.service.auth.EndOtherSessions(c.Request.Context(), claims.UserID, claims.SessionID); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) TwoFactor(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	u, err := h.service.Get(c.Request.Context(), claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	left, err := h.service.auth.RecoveryCodesLeft(c.Request.Context(), claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": u.TwoFactorAt != nil, "recovery_codes_left": left, "required": claims.NeedsTwoFactor})
}

type passwordRequest struct {
	Password string `json:"password" binding:"required,max=1000"`
}

func (h *Handlers) BeginTwoFactor(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req passwordRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, auth.LimitPassword, claims) {
		return
	}
	setup, err := h.service.auth.BeginTwoFactor(c.Request.Context(), claims.UserID, req.Password)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, setup)
}

type codeRequest struct {
	Code string `json:"code" binding:"required,max=40"`
}

func (h *Handlers) ConfirmTwoFactor(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req codeRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, auth.LimitPassword, claims) {
		return
	}
	codes, err := h.service.auth.ConfirmTwoFactor(c.Request.Context(), claims.UserID, claims.SessionID, req.Code)
	h.showCodes(c, claims, codes, err)
}

// showCodes hands out recovery codes. This is the only time they can be seen.
func (h *Handlers) showCodes(c *gin.Context, claims *auth.Claims, codes []string, err error) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.limits.Reset(c.Request.Context(), auth.LimitPassword, strconv.FormatUint(uint64(claims.UserID), 10))
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"recovery_codes": codes})
}

type secondFactorRequest struct {
	Password string `json:"password" binding:"required,max=1000"`
	Code     string `json:"code" binding:"required,max=40"`
}

func (h *Handlers) RenewRecoveryCodes(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req secondFactorRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, auth.LimitPassword, claims) {
		return
	}
	codes, err := h.service.auth.RenewRecoveryCodes(c.Request.Context(), claims.UserID, req.Password, req.Code)
	h.showCodes(c, claims, codes, err)
}

func (h *Handlers) DisableTwoFactor(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req secondFactorRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, auth.LimitPassword, claims) {
		return
	}
	if err := h.service.auth.DisableTwoFactor(c.Request.Context(), claims.UserID, req.Password, req.Code); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handlers) UnlinkGoogle(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req passwordRequest
	if !validator.BindAndValidate(c, &req) || h.limited(c, auth.LimitPassword, claims) {
		return
	}
	if err := h.service.auth.UnlinkGoogle(c.Request.Context(), claims.UserID, req.Password); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
