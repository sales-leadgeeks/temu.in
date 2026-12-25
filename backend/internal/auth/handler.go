package auth

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

const (
	// RefreshCookie carries the refresh token. The name differs from the one
	// used before sessions existed, whose cookie was scoped to the whole site.
	RefreshCookie = "temu_session"
	cookiePath    = "/api/auth"
)

// Limits per address are generous because mobile networks put many customers
// behind one; the limits per account do the real work.
var (
	limitLoginIP      = ratelimit.Rule{Name: "login-ip", Limit: 50, Window: 15 * time.Minute}
	limitLoginAccount = ratelimit.Rule{Name: "login-account", Limit: 10, Window: 15 * time.Minute}
	// Guessing one account from many addresses.
	limitLoginSpread = ratelimit.Rule{Name: "login-spread", Limit: 100, Window: time.Hour}
	// Codes have six digits, so this is what protects them.
	limitCode = ratelimit.Rule{Name: "two-factor", Limit: 10, Window: 15 * time.Minute}
	// LimitPassword counts passwords typed again by somebody who is signed in:
	// whoever holds an unlocked phone must not be able to guess it.
	LimitPassword      = ratelimit.Rule{Name: "account-password", Limit: 10, Window: 15 * time.Minute}
	limitRegisterIP    = ratelimit.Rule{Name: "register-ip", Limit: 20, Window: time.Hour}
	limitForgotIP      = ratelimit.Rule{Name: "forgot-ip", Limit: 20, Window: time.Hour}
	limitForgotAccount = ratelimit.Rule{Name: "forgot-account", Limit: 3, Window: time.Hour}
	limitTokenIP       = ratelimit.Rule{Name: "token-ip", Limit: 30, Window: 15 * time.Minute}
	limitResend        = ratelimit.Rule{Name: "resend", Limit: 3, Window: 15 * time.Minute}
)

type Handler struct {
	service *Service
	limits  *ratelimit.Limiter
	// secureCookies is false only for plain-HTTP development.
	secureCookies bool
}

func NewHandler(service *Service, limits *ratelimit.Limiter, secureCookies bool) *Handler {
	return &Handler{service: service, limits: limits, secureCookies: secureCookies}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.POST("/register", h.Register)
	rg.POST("/login", h.Login)
	rg.POST("/refresh", h.Refresh)
	rg.POST("/logout", h.Logout)
	rg.POST("/forgot-password", h.ForgotPassword)
	rg.POST("/reset-password", h.ResetPassword)
	rg.POST("/verify-email", h.VerifyEmail)
	rg.POST("/resend-verification", h.service.Middleware(), h.ResendVerification)
	h.registerGoogle(rg)
}

// UserDTO is the signed-in user's own account.
type UserDTO struct {
	ID         uint   `json:"id"`
	Email      string `json:"email"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Locale     string `json:"locale"`
	IsVerified bool   `json:"is_verified"`
	// HasProvider: the account owns a business, whatever its status.
	HasProvider bool   `json:"has_provider"`
	Phone       string `json:"phone"`
	// Optional emails.
	EmailReminders      bool `json:"email_reminders"`
	EmailReviewRequests bool `json:"email_review_requests"`
	// TwoFactor: signing in needs a second factor.
	TwoFactor         bool `json:"two_factor"`
	WhatsAppReminders bool `json:"whatsapp_reminders"`
	// Ways to sign in.
	HasPassword  bool `json:"has_password"`
	GoogleLinked bool `json:"google_linked"`
}

func NewUserDTO(u *models.User, hasProvider bool) UserDTO {
	return UserDTO{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, Locale: u.Locale, IsVerified: u.IsVerified,
		HasProvider: hasProvider, Phone: u.Phone, EmailReminders: u.EmailReminders, EmailReviewRequests: u.EmailReviewRequests, TwoFactor: u.TwoFactorAt != nil,
		HasPassword: u.Password != "", GoogleLinked: u.GoogleSub != nil, WhatsAppReminders: u.WhatsAppConsentAt != nil}
}

func device(c *gin.Context) Device { return Device{IP: c.ClientIP(), UserAgent: c.Request.UserAgent()} }

func (h *Handler) setCookie(c *gin.Context, value string, expires time.Time) {
	maxAge := -1
	if value != "" {
		maxAge = int(time.Until(expires).Seconds())
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: RefreshCookie, Value: value, Path: cookiePath, Expires: expires, MaxAge: maxAge,
		HttpOnly: true, Secure: h.secureCookies, SameSite: http.SameSiteStrictMode})
}

func (h *Handler) signedIn(c *gin.Context, t *Tokens) {
	h.setCookie(c, t.Refresh, t.RefreshExpires)
	c.JSON(http.StatusOK, gin.H{"token": t.Access, "user": NewUserDTO(t.User, t.HasProvider)})
}

type registerRequest struct {
	Email    string `json:"email" binding:"required,email,max=255"`
	Password string `json:"password" binding:"required"`
	Name     string `json:"name" binding:"required,not_empty,max=255"`
	Locale   string `json:"locale" binding:"omitempty,oneof=id en"`
}

func (h *Handler) Register(c *gin.Context) {
	var req registerRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, limitRegisterIP, ratelimit.Client(c)) {
		return
	}
	tokens, err := h.service.Register(c.Request.Context(), Registration{Email: req.Email, Password: req.Password, Name: strings.TrimSpace(req.Name), Locale: req.Locale}, device(c))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.signedIn(c, tokens)
}

type loginRequest struct {
	Email    string `json:"email" binding:"required,email,max=255"`
	Password string `json:"password" binding:"required,max=1000"`
	Code     string `json:"code" binding:"max=40"`
}

func codeKey(userID uint) string { return strconv.FormatUint(uint64(userID), 10) }

// mayTryCode limits guesses of a second factor.
func (h *Handler) mayTryCode(c *gin.Context) func(uint) bool {
	return func(userID uint) bool {
		return h.limits.Hit(c.Request.Context(), limitCode, codeKey(userID)).Allowed
	}
}

func (h *Handler) Login(c *gin.Context) {
	var req loginRequest
	if !validator.BindAndValidate(c, &req) {
		return
	}
	// Counted before the password is checked, so parallel guesses cannot slip
	// through, and cleared by a successful login. The address is part of the
	// key: guessing from elsewhere does not lock the owner out.
	email := models.NormalizeEmail(req.Email)
	account := email + "|" + ratelimit.Client(c)
	if !h.limits.Check(c, limitLoginIP, ratelimit.Client(c)) || !h.limits.Check(c, limitLoginSpread, email) || !h.limits.Check(c, limitLoginAccount, account) {
		return
	}
	tokens, err := h.service.Login(c.Request.Context(), Credentials{Email: req.Email, Password: req.Password, Code: req.Code, MayTryCode: h.mayTryCode(c)}, device(c))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.limits.Reset(c.Request.Context(), limitLoginAccount, account)
	h.limits.Reset(c.Request.Context(), limitLoginSpread, email)
	h.clearCodeLimit(c, tokens.User)
	h.signedIn(c, tokens)
}

func (h *Handler) Refresh(c *gin.Context) {
	raw, err := c.Cookie(RefreshCookie)
	if err != nil || raw == "" {
		apierr.Respond(c, ErrSessionInvalid)
		return
	}
	tokens, err := h.service.Refresh(c.Request.Context(), raw, device(c))
	if err != nil {
		if errors.Is(err, ErrSessionInvalid) {
			h.setCookie(c, "", time.Unix(0, 0))
		}
		apierr.Respond(c, err)
		return
	}
	h.signedIn(c, tokens)
}

func (h *Handler) Logout(c *gin.Context) {
	if raw, err := c.Cookie(RefreshCookie); err == nil && raw != "" {
		if err := h.service.Logout(c.Request.Context(), raw); err != nil {
			apierr.Respond(c, err)
			return
		}
	}
	h.setCookie(c, "", time.Unix(0, 0))
	c.JSON(http.StatusOK, gin.H{"message": "signed out"})
}

type forgotPasswordRequest struct {
	Email string `json:"email" binding:"required,email,max=255"`
}

// ForgotPassword always answers the same, whether or not the account exists.
func (h *Handler) ForgotPassword(c *gin.Context) {
	var req forgotPasswordRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, limitForgotIP, ratelimit.Client(c)) {
		return
	}
	if h.limits.Hit(c.Request.Context(), limitForgotAccount, models.NormalizeEmail(req.Email)).Allowed {
		if err := h.service.ForgotPassword(c.Request.Context(), req.Email); err != nil {
			apierr.Respond(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"message": "if the email is registered, a reset link has been sent"})
}

type resetPasswordRequest struct {
	Token    string `json:"token" binding:"required,max=200"`
	Password string `json:"password" binding:"required"`
}

func (h *Handler) ResetPassword(c *gin.Context) {
	var req resetPasswordRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, limitTokenIP, ratelimit.Client(c)) {
		return
	}
	if err := h.service.ResetPassword(c.Request.Context(), req.Token, req.Password); err != nil {
		apierr.Respond(c, err)
		return
	}
	h.setCookie(c, "", time.Unix(0, 0))
	c.JSON(http.StatusOK, gin.H{"message": "password updated"})
}

type verifyEmailRequest struct {
	Token string `json:"token" binding:"required,max=200"`
}

func (h *Handler) VerifyEmail(c *gin.Context) {
	var req verifyEmailRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, limitTokenIP, ratelimit.Client(c)) {
		return
	}
	if err := h.service.VerifyEmail(c.Request.Context(), req.Token); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "email verified"})
}

func (h *Handler) ResendVerification(c *gin.Context) {
	claims, ok := RequireClaims(c)
	if !ok || !h.limits.Check(c, limitResend, strconv.FormatUint(uint64(claims.UserID), 10)) {
		return
	}
	if err := h.service.ResendVerification(c.Request.Context(), claims.UserID); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "verification email sent"})
}
