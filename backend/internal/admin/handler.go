package admin

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/audit"
	auth "temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/user"
	"temu.in/backend/internal/validator"
)

// ErrUserNotFound: no account matches.
var ErrUserNotFound = apierr.New(http.StatusNotFound, "user_not_found", "user not found")

type Handler struct {
	repo  *user.Repository
	audit *audit.Repository
}

func NewHandler(repo *user.Repository, auditRepo *audit.Repository) *Handler {
	return &Handler{repo: repo, audit: auditRepo}
}

func (h *Handler) RegisterRoutes(rg *gin.RouterGroup, authn gin.HandlerFunc) {
	grp := rg.Group("/admin")
	grp.Use(authn, auth.RequireRole("admin"))
	grp.POST("/promote", h.Promote)
	grp.GET("/users", h.ListUsers)
	grp.GET("/audit", h.ListAudit)
}

// UserDTO is an account as an administrator sees it.
type UserDTO struct {
	ID          uint       `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Role        string     `json:"role"`
	IsVerified  bool       `json:"is_verified"`
	SuspendedAt *time.Time `json:"suspended_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
}

func newUserDTO(u *models.User) UserDTO {
	return UserDTO{ID: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, IsVerified: u.IsVerified, SuspendedAt: u.SuspendedAt, CreatedAt: u.CreatedAt}
}

func (h *Handler) ListUsers(c *gin.Context) {
	users, err := h.repo.ListAll()
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]UserDTO, 0, len(users))
	for i := range users {
		out = append(out, newUserDTO(&users[i]))
	}
	c.JSON(http.StatusOK, gin.H{"users": out})
}

func (h *Handler) ListAudit(c *gin.Context) {
	audits, err := h.audit.ListAll()
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"audit": audits})
}

type promoteReq struct {
	Email string `json:"email" binding:"required,email"`
}

func (h *Handler) Promote(c *gin.Context) {
	var req promoteReq
	if !validator.BindAndValidate(c, &req) {
		return
	}

	u, err := h.repo.FindByEmail(req.Email)
	if err != nil || u == nil {
		apierr.Respond(c, ErrUserNotFound)
		return
	}

	if err := h.repo.SetRole(u.ID, "admin"); err != nil {
		apierr.Respond(c, err)
		return
	}

	// record audit (actor from JWT claims if present)
	actorID := uint(0)
	if v, ok := c.Get(auth.UserContextKey); ok {
		if claims, ok := v.(*auth.Claims); ok {
			actorID = claims.UserID
		}
	}
	_ = h.audit.Create(&models.AdminAudit{ActorID: actorID, Action: "promote_user", Target: "user:" + u.Email, Details: "promoted to admin"})

	c.JSON(http.StatusOK, gin.H{"status": "promoted"})
}
