package favorite

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/validator"
)

type Handlers struct {
	service Service
}

func NewHandlers(service Service) *Handlers {
	return &Handlers{service: service}
}

func (h *Handlers) Register(rg *gin.RouterGroup) {
	rg.GET("/", h.List)
	rg.POST("/toggle", h.Toggle)
}

func (h *Handlers) List(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}

	favs, err := h.service.ListFavorites(claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"favorites": favs})
}

type toggleRequest struct {
	ServiceID  *string `json:"serviceId"`
	ProviderID *string `json:"providerId"`
}

func (h *Handlers) Toggle(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}

	var req toggleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		apierr.Respond(c, validator.ErrInvalidJSON)
		return
	}

	added, err := h.service.ToggleFavorite(claims.UserID, req.ServiceID, req.ProviderID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}

	message := "removed from favorites"
	if added {
		message = "added to favorites"
	}
	c.JSON(http.StatusOK, gin.H{"message": message, "added": added})
}
