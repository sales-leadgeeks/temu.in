package auth

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

const (
	googleCookie = "temu_google"
	googlePath   = cookiePath + "/google"
)

var limitGoogle = ratelimit.Rule{Name: "google-ip", Limit: 60, Window: 15 * time.Minute}

func (h *Handler) registerGoogle(rg *gin.RouterGroup) {
	g := rg.Group("/google")
	g.POST("/start", h.StartGoogle)
	g.POST("/link", h.service.Middleware(), h.LinkGoogle)
	g.GET("/callback", h.GoogleCallback)
	g.POST("/complete", h.CompleteGoogle)
}

// setGoogleCookie keeps the state, and later the ticket. It has to be Lax: Google
// sends the browser here from another site.
func (h *Handler) setGoogleCookie(c *gin.Context, value string, life time.Duration) {
	maxAge := int(life.Seconds())
	if value == "" {
		maxAge = -1
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: googleCookie, Value: value, Path: googlePath, MaxAge: maxAge, HttpOnly: true, Secure: h.secureCookies, SameSite: http.SameSiteLaxMode})
}

type googleStartRequest struct {
	Next   string `json:"next" binding:"max=2000"`
	Locale string `json:"locale" binding:"omitempty,oneof=id en"`
}

func (h *Handler) StartGoogle(c *gin.Context) {
	var req googleStartRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, limitGoogle, ratelimit.Client(c)) {
		return
	}
	if req.Locale == "" {
		req.Locale = "id"
	}
	address, cookie, err := h.service.StartGoogle(ownPath(req.Next), req.Locale)
	h.toGoogle(c, address, cookie, err)
}

type passwordRequest struct {
	Password string `json:"password" binding:"required,max=1000"`
}

// LinkGoogle starts the same visit for an account that is signed in.
func (h *Handler) LinkGoogle(c *gin.Context) {
	claims, ok := RequireClaims(c)
	if !ok {
		return
	}
	var req passwordRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, LimitPassword, codeKey(claims.UserID)) {
		return
	}
	address, cookie, err := h.service.StartLink(c.Request.Context(), claims, req.Password)
	h.toGoogle(c, address, cookie, err)
}

func (h *Handler) toGoogle(c *gin.Context, address, cookie string, err error) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.setGoogleCookie(c, cookie, googleStateLife)
	c.JSON(http.StatusOK, gin.H{"url": address})
}

// ownPath keeps only paths of this site.
func ownPath(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return ""
	}
	return next
}

// GoogleCallback is where Google sends the browser. It always leads back to a
// page of the app, which shows the result.
func (h *Handler) GoogleCallback(c *gin.Context) {
	cookie, _ := c.Cookie(googleCookie)
	back, err := h.service.FinishGoogle(c.Request.Context(), cookie, c.Request.URL.Query())
	h.setGoogleCookie(c, back.Ticket, googleTicketLife)
	page, q := "/login/google", url.Values{}
	if back.Linking {
		page = "/account/security"
	} else if back.Next != "" {
		q.Set("next", back.Next)
	}
	if err != nil {
		var known *apierr.Error
		if !errors.As(err, &known) {
			slog.ErrorContext(c.Request.Context(), "sign-in with Google failed", "error", err)
			known = ErrGoogleFailed
		}
		q.Set("error", known.Code)
	} else if back.Linking {
		q.Set("google", "linked")
	}
	c.Header("Cache-Control", "no-store")
	c.Redirect(http.StatusSeeOther, page+"?"+q.Encode())
}

type googleCompleteRequest struct {
	Code string `json:"code" binding:"max=40"`
}

// CompleteGoogle starts the session. The page asks for a code when the answer is
// two_factor_required.
func (h *Handler) CompleteGoogle(c *gin.Context) {
	var req googleCompleteRequest
	if !validator.BindAndValidate(c, &req) || !h.limits.Check(c, limitGoogle, ratelimit.Client(c)) {
		return
	}
	ticket, _ := c.Cookie(googleCookie)
	tokens, err := h.service.CompleteGoogle(c.Request.Context(), ticket, req.Code, h.mayTryCode(c), device(c))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	h.setGoogleCookie(c, "", 0)
	h.clearCodeLimit(c, tokens.User)
	h.signedIn(c, tokens)
}

func (h *Handler) clearCodeLimit(c *gin.Context, u *models.User) {
	h.limits.Reset(c.Request.Context(), limitCode, codeKey(u.ID))
}
