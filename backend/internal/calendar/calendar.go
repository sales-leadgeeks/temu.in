// Package calendar gives people a private address with their appointments, for
// the calendar app they use anyway.
package calendar

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/ics"
	"temu.in/backend/internal/models"
)

var (
	ErrFeedNotFound = apierr.New(http.StatusNotFound, "calendar_feed_not_found", "this calendar address does not exist or was revoked")
	ErrNoBusiness   = apierr.New(http.StatusConflict, "no_provider", "you have no business on Temu.in")
)

const (
	// keepPast is how long appointments stay after they are over.
	keepPast = 90 * 24 * time.Hour
	// maxEvents bounds one calendar; the furthest appointments are left out.
	maxEvents = 2000
	// usedEvery limits how often reading a calendar writes to the database.
	usedEvery = time.Hour
)

type Service struct {
	db      *gorm.DB
	baseURL string
	now     func() time.Time
}

func NewService(db *gorm.DB, baseURL string) *Service {
	return &Service{db: db, baseURL: strings.TrimRight(baseURL, "/"), now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

func (s *Service) List(ctx context.Context, userID uint) ([]models.CalendarFeed, error) {
	var out []models.CalendarFeed
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("kind DESC").Find(&out).Error
	return out, err
}

// Create makes a new address and returns it. An earlier one of the same kind
// stops working.
func (s *Service) Create(ctx context.Context, userID uint, kind string) (string, error) {
	raw, hash, err := auth.NewSecret()
	if err != nil {
		return "", err
	}
	db := s.db.WithContext(ctx)
	if kind == models.FeedBusiness {
		owns, err := auth.HasProvider(db, userID)
		if err != nil {
			return "", err
		}
		if !owns {
			return "", ErrNoBusiness
		}
	}
	feed := models.CalendarFeed{UserID: userID, Kind: kind, TokenHash: hash, CreatedAt: s.now()}
	if err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}, {Name: "kind"}}, DoUpdates: clause.AssignmentColumns([]string{"token_hash", "created_at", "last_used_at"})}).
		Create(&feed).Error; err != nil {
		return "", fmt.Errorf("save calendar feed: %w", err)
	}
	return s.baseURL + "/api/calendar/" + raw + ".ics", nil
}

func (s *Service) Revoke(ctx context.Context, userID uint, kind string) error {
	res := s.db.WithContext(ctx).Delete(&models.CalendarFeed{}, "user_id = ? AND kind = ?", userID, kind)
	if res.Error == nil && res.RowsAffected == 0 {
		return ErrFeedNotFound
	}
	return res.Error
}

// Read renders the calendar behind an address.
func (s *Service) Read(ctx context.Context, token string) ([]byte, error) {
	db := s.db.WithContext(ctx)
	var feed models.CalendarFeed
	err := db.First(&feed, "token_hash = ?", auth.HashSecret(token)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrFeedNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find calendar feed: %w", err)
	}
	var user models.User
	err = db.First(&user, feed.UserID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && user.SuspendedAt != nil) {
		return nil, ErrFeedNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load user: %w", err)
	}
	now := s.now()
	if feed.LastUsedAt == nil || now.Sub(*feed.LastUsedAt) > usedEvery {
		if err := db.Model(&models.CalendarFeed{}).Where("token_hash = ?", feed.TokenHash).Update("last_used_at", now).Error; err != nil {
			return nil, fmt.Errorf("note use of calendar feed: %w", err)
		}
	}
	english := user.Locale == "en"
	q := db.Preload("ServiceProvider", models.WithDeleted).Preload("Staff", models.WithDeleted).Where("NOT is_offer AND ends_at > ?", now.Add(-keepPast))
	name, render := "Temu.in", s.forCustomer
	if feed.Kind == models.FeedBusiness {
		// Unpaid holds of customers are not worth an entry: half of them vanish.
		q = q.Where("provider_id IN (SELECT id FROM service_providers WHERE user_id = ? AND deleted_at IS NULL)", user.ID).
			Where("status IN ?", []string{models.BookingStatusConfirmed, models.BookingStatusCompleted})
		name, render = "Temu.in: pelanggan", s.forBusiness
		if english {
			name = "Temu.in: customers"
		}
	} else {
		q = q.Where("user_id = ?", user.ID).Where("status IN ?", []string{models.BookingStatusPending, models.BookingStatusConfirmed, models.BookingStatusCompleted})
	}
	var bookings []models.Booking
	if err := q.Order("starts_at").Limit(maxEvents).Find(&bookings).Error; err != nil {
		return nil, fmt.Errorf("read appointments: %w", err)
	}
	events := make([]ics.Event, len(bookings))
	for i := range bookings {
		events[i] = render(&bookings[i], english)
	}
	return ics.Calendar(name, events...), nil
}

func event(b *models.Booking) ics.Event {
	e := ics.Event{UID: ics.UID(b.ID), Sequence: ics.Sequence(b.CreatedAt, b.UpdatedAt), Updated: b.UpdatedAt, Start: b.StartsAt, End: b.EndsAt, Status: ics.Confirmed}
	if b.Status == models.BookingStatusPending {
		e.Status = ics.Tentative
	}
	return e
}

func (s *Service) forCustomer(b *models.Booking, english bool) ics.Event {
	e := event(b)
	e.Summary, e.Location = b.ServiceName+", "+b.ServiceProvider.BusinessName, b.ServiceProvider.Address
	if b.Status == models.BookingStatusPending {
		unpaid := " (belum dibayar)"
		if english {
			unpaid = " (not paid yet)"
		}
		e.Summary += unpaid
	}
	e.Description = b.Staff.Name
	e.URL = fmt.Sprintf("%s/bookings/%d", s.baseURL, b.ID)
	return e
}

func (s *Service) forBusiness(b *models.Booking, _ bool) ics.Event {
	e := event(b)
	e.Summary = b.CustomerName + ", " + b.ServiceName
	var details []string
	for _, d := range []string{b.Staff.Name, b.CustomerPhone, b.CustomerNotes} {
		if d != "" {
			details = append(details, d)
		}
	}
	e.Description = strings.Join(details, "\n")
	e.URL = fmt.Sprintf("%s/dashboard/bookings/%d", s.baseURL, b.ID)
	return e
}

type Handlers struct{ service *Service }

func NewHandlers(service *Service) *Handlers { return &Handlers{service: service} }

func (h *Handlers) Register(public, private *gin.RouterGroup) {
	public.GET("/calendar/:token", h.Read)
	private.GET("/me/calendar-feeds", h.List)
	private.POST("/me/calendar-feeds/:kind", h.Create)
	private.DELETE("/me/calendar-feeds/:kind", h.Revoke)
}

// Read serves calendar apps, which cannot sign in: the address is the secret.
func (h *Handlers) Read(c *gin.Context) {
	out, err := h.service.Read(c.Request.Context(), strings.TrimSuffix(c.Param("token"), ".ics"))
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Robots-Tag", "noindex")
	c.Data(http.StatusOK, ics.ContentType, out)
}

type feedDTO struct {
	Kind       string     `json:"kind"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

func (h *Handlers) List(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	feeds, err := h.service.List(c.Request.Context(), claims.UserID)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	out := make([]feedDTO, 0, len(feeds))
	for _, f := range feeds {
		out = append(out, feedDTO{Kind: f.Kind, CreatedAt: f.CreatedAt, LastUsedAt: f.LastUsedAt})
	}
	c.JSON(http.StatusOK, gin.H{"calendar_feeds": out})
}

func kind(c *gin.Context) (string, bool) {
	k := c.Param("kind")
	if k != models.FeedCustomer && k != models.FeedBusiness {
		apierr.Respond(c, ErrFeedNotFound)
		return "", false
	}
	return k, true
}

func (h *Handlers) Create(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	k, ok := kind(c)
	if !ok {
		return
	}
	url, err := h.service.Create(c.Request.Context(), claims.UserID, k)
	if err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, gin.H{"url": url})
}

func (h *Handlers) Revoke(c *gin.Context) {
	claims, ok := auth.RequireClaims(c)
	if !ok {
		return
	}
	k, ok := kind(c)
	if !ok {
		return
	}
	if err := h.service.Revoke(c.Request.Context(), claims.UserID, k); err != nil {
		apierr.Respond(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
