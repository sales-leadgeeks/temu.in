package catalog

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/paging"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/validator"
)

type Handlers struct {
	service *Service
	photos  *Photos
	limits  *ratelimit.Limiter
}

func NewHandlers(service *Service, photos *Photos, limits *ratelimit.Limiter) *Handlers {
	return &Handlers{service: service, photos: photos, limits: limits}
}

var limitPhotos = ratelimit.Rule{Name: "photos", Limit: 40, Window: time.Hour}

// MaxPhotoBytes bounds an upload; PhotoPath is exempt from the general limit.
const (
	MaxPhotoBytes = 10 << 20
	PhotoPath     = "/api/providers/:providerId/photos"
)

// Register mounts public routes on rg and the rest on private.
func (h *Handlers) Register(rg, private *gin.RouterGroup) {
	rg.GET("/categories", h.ListCategories)
	rg.GET("/cities", h.ListCities)
	rg.GET("/providers", h.Search)
	rg.GET("/providers/:providerId", h.GetPage)
	rg.GET("/photos/:photoId/:width", h.ServePhoto)

	private.GET("/providers/me", h.Me)
	private.POST("/providers", h.Apply)
	private.PUT("/providers/:providerId", h.UpdateProfile)
	private.PUT("/providers/:providerId/rules", h.UpdateRules)
	private.POST("/providers/:providerId/resubmit", h.Resubmit)

	private.GET("/providers/:providerId/services", h.ListServices)
	private.POST("/providers/:providerId/services", h.CreateService)
	private.PUT("/providers/:providerId/services/:serviceId", h.UpdateService)
	private.DELETE("/providers/:providerId/services/:serviceId", h.DeleteService)

	private.GET("/providers/:providerId/staff", h.ListStaff)
	private.POST("/providers/:providerId/staff", h.saveStaff(http.StatusCreated))
	private.PUT("/providers/:providerId/staff/:staffId", h.saveStaff(http.StatusOK))
	private.DELETE("/providers/:providerId/staff/:staffId", h.DeleteStaff)

	private.POST("/providers/:providerId/photos", h.AddPhoto)
	private.PUT("/providers/:providerId/photos", h.ReorderPhotos)
	private.DELETE("/providers/:providerId/photos/:photoId", h.DeletePhoto)

	private.GET("/favorites", h.ListFavorites)
	private.GET("/favorites/:providerId", h.GetFavorite)
	private.PUT("/favorites/:providerId", h.setFavorite(true))
	private.DELETE("/favorites/:providerId", h.setFavorite(false))
}

// owned checks that the caller may manage the provider in the path.
func (h *Handlers) owned(c *gin.Context) (string, bool) {
	id := c.Param("providerId")
	return id, auth.RequireProviderAccess(c, id, h.service)
}

func respond[T any](c *gin.Context, status int, key string, value T, err error) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(status, gin.H{key: value})
}

func (h *Handlers) ListCategories(c *gin.Context) {
	categories, err := h.service.Categories(c.Request.Context())
	out := make([]CategoryDTO, 0, len(categories))
	for _, k := range categories {
		out = append(out, CategoryDTO{Slug: k.Slug, NameID: k.NameID, NameEN: k.NameEN})
	}
	respond(c, http.StatusOK, "categories", out, err)
}

func (h *Handlers) ListCities(c *gin.Context) {
	cities, err := h.service.Cities(c.Request.Context())
	respond(c, http.StatusOK, "cities", cities, err)
}

func queryPrice(c *gin.Context, name string) (*int64, bool) {
	raw := c.Query(name)
	if raw == "" {
		return nil, true
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		apierr.Respond(c, apierr.Invalid(name+" must be a whole number of rupiah"))
		return nil, false
	}
	return &v, true
}

func (h *Handlers) Search(c *gin.Context) {
	f := Filter{Query: c.Query("q"), Category: c.Query("category"), City: c.Query("city"), Sort: c.DefaultQuery("sort", SortRelevance)}
	if len(f.Query) > 100 {
		apierr.Respond(c, apierr.Invalid("q is too long"))
		return
	}
	if !slices.Contains([]string{SortRelevance, SortRating, SortPrice, SortNewest}, f.Sort) {
		apierr.Respond(c, apierr.Invalid("sort must be relevance, rating, price or newest"))
		return
	}
	var ok bool
	if f.MinPrice, ok = queryPrice(c, "min_price"); !ok {
		return
	}
	if f.MaxPrice, ok = queryPrice(c, "max_price"); !ok {
		return
	}
	if raw := c.Query("min_rating"); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 || v > 5 {
			apierr.Respond(c, apierr.Invalid("min_rating must be between 0 and 5"))
			return
		}
		f.MinRating = v
	}
	f.Page, f.Limit = paging.Params(c)
	found, total, err := h.service.Search(c.Request.Context(), f)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"providers": newCards(found), "pagination": paging.Meta(f.Page, f.Limit, total)})
}

func (h *Handlers) GetPage(c *gin.Context) {
	p, err := h.service.GetPublic(c.Request.Context(), c.Param("providerId"))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"provider": newPage(p)})
}

func respondProfile(c *gin.Context, status int, p *models.ServiceProvider, err error) {
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(status, gin.H{"provider": NewProfile(p)})
}

// Me returns the profile the caller owns.
func (h *Handlers) Me(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	p, err := h.service.GetProviderByUserID(claims.UserID)
	respondProfile(c, http.StatusOK, p, err)
}

func (h *Handlers) Apply(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	var req Profile
	if !validator.BindAndValidate(c, &req) {
		return
	}
	p, err := h.service.Apply(c.Request.Context(), claims.UserID, req)
	respondProfile(c, http.StatusCreated, p, err)
}

func (h *Handlers) UpdateProfile(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req Profile
	if !validator.BindAndValidate(c, &req) {
		return
	}
	p, err := h.service.UpdateProfile(c.Request.Context(), id, req)
	respondProfile(c, http.StatusOK, p, err)
}

func (h *Handlers) UpdateRules(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req Rules
	if !validator.BindAndValidate(c, &req) {
		return
	}
	p, err := h.service.UpdateRules(c.Request.Context(), id, req)
	respondProfile(c, http.StatusOK, p, err)
}

func (h *Handlers) Resubmit(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	p, err := h.service.Resubmit(c.Request.Context(), id)
	respondProfile(c, http.StatusOK, p, err)
}

// ListServices includes inactive services: it is the owner's view.
func (h *Handlers) ListServices(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	services, total, err := h.service.ListServices(c.Request.Context(), id, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"services": newServices(services), "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) CreateService(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req Offer
	if !validator.BindAndValidate(c, &req) {
		return
	}
	s, err := h.service.CreateService(c.Request.Context(), id, req)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"service": newService(s)})
}

func (h *Handlers) UpdateService(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req Offer
	if !validator.BindAndValidate(c, &req) {
		return
	}
	s, err := h.service.UpdateService(c.Request.Context(), c.Param("serviceId"), id, req)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"service": newService(s)})
}

func (h *Handlers) DeleteService(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	if err := h.service.DeleteService(c.Request.Context(), c.Param("serviceId"), id); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "service deleted"})
}

func (h *Handlers) AddPhoto(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	if !h.limits.Check(c, limitPhotos, id) {
		return
	}
	release, ok := h.photos.Reserve()
	if !ok {
		apierr.Respond(c, ErrBusy)
		return
	}
	defer release()
	file, err := c.FormFile("photo")
	if err != nil {
		apierr.Respond(c, apierr.Invalid("send the image as the form field photo"))
		return
	}
	f, err := file.Open()
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxPhotoBytes))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	photo, err := h.photos.Add(c.Request.Context(), id, data)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"photo": newPhoto(photo)})
}

type photoOrder struct {
	IDs []string `json:"ids" binding:"required,max=12,dive,uuid"`
}

func (h *Handlers) ReorderPhotos(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	var req photoOrder
	if !validator.BindAndValidate(c, &req) {
		return
	}
	if err := h.photos.Reorder(c.Request.Context(), id, req.IDs); err != nil {
		apierr.Respond(c, err)
		return
	}
	p, err := h.service.GetProvider(id)
	respondProfile(c, http.StatusOK, p, err)
}

func (h *Handlers) DeletePhoto(c *gin.Context) {
	id, ok := h.owned(c)
	if !ok {
		return
	}
	if err := h.photos.Delete(c.Request.Context(), id, c.Param("photoId")); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "photo deleted"})
}

// ServePhoto streams a stored size. A photo never changes under its ID, so it
// can be cached for good.
func (h *Handlers) ServePhoto(c *gin.Context) {
	width, err := strconv.Atoi(c.Param("width"))
	if err != nil || !slices.Contains(PhotoSizes, width) {
		apierr.Respond(c, ErrPhotoNotFound)
		return
	}
	body, size, err := h.photos.Open(c.Request.Context(), c.Param("photoId"), width)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	defer body.Close()
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.DataFromReader(http.StatusOK, size, "image/jpeg", body, nil)
}

func (h *Handlers) ListFavorites(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	page, limit := paging.Params(c)
	found, total, err := h.service.Favorites(c.Request.Context(), claims.UserID, page, limit)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"providers": newCards(found), "pagination": paging.Meta(page, limit, total)})
}

func (h *Handlers) GetFavorite(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	favorite, err := h.service.IsFavorite(c.Request.Context(), claims.UserID, c.Param("providerId"))
	respond(c, http.StatusOK, "favorite", favorite, err)
}

func (h *Handlers) setFavorite(favorite bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := auth.RequireClaims(c)
		if !ok {
			return
		}
		err := h.service.SetFavorite(c.Request.Context(), claims.UserID, c.Param("providerId"), favorite)
		respond(c, http.StatusOK, "favorite", favorite, err)
	}
}
