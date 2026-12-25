package catalog

import (
	"fmt"
	"time"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// CategoryDTO is a category in both languages.
type CategoryDTO struct {
	Slug   string `json:"slug"`
	NameID string `json:"name_id"`
	NameEN string `json:"name_en"`
}

// PhotoDTO links to the stored sizes of a photo.
type PhotoDTO struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Small  string `json:"small_url"`
	Medium string `json:"medium_url"`
	Large  string `json:"large_url"`
}

func newPhoto(p *models.ProviderPhoto) PhotoDTO {
	url := func(width int) string { return fmt.Sprintf("/api/photos/%s/%d", p.ID, width) }
	return PhotoDTO{ID: p.ID, Width: p.Width, Height: p.Height, Small: url(PhotoSizes[0]), Medium: url(PhotoSizes[1]), Large: url(PhotoSizes[2])}
}

func newPhotos(in []models.ProviderPhoto) []PhotoDTO {
	out := make([]PhotoDTO, 0, len(in))
	for i := range in {
		out = append(out, newPhoto(&in[i]))
	}
	return out
}

// Summary identifies a provider in lists.
type Summary struct {
	ID           string      `json:"id"`
	Slug         string      `json:"slug"`
	BusinessName string      `json:"business_name"`
	Category     CategoryDTO `json:"category"`
	City         string      `json:"city"`
	Description  string      `json:"description"`
	RatingAvg    float64     `json:"rating_avg"`
	RatingCount  int         `json:"rating_count"`
}

// NewSummary maps a provider loaded with its category.
func NewSummary(p *models.ServiceProvider) Summary {
	return Summary{ID: p.ID, Slug: p.Slug, BusinessName: p.BusinessName, Category: CategoryDTO{Slug: p.Category.Slug, NameID: p.Category.NameID, NameEN: p.Category.NameEN},
		City: p.City, Description: p.Description, RatingAvg: p.RatingAvg, RatingCount: p.RatingCount}
}

// Card is a search result.
type Card struct {
	Summary
	PriceFrom    int64     `json:"price_from"`
	ServiceCount int       `json:"service_count"`
	Photo        *PhotoDTO `json:"photo,omitempty"`
}

func newCards(in []Found) []Card {
	out := make([]Card, 0, len(in))
	for i := range in {
		card := Card{Summary: NewSummary(&in[i].ServiceProvider), PriceFrom: in[i].PriceFrom, ServiceCount: in[i].ServiceCount}
		if len(in[i].Photos) > 0 {
			card.Photo = new(newPhoto(&in[i].Photos[0]))
		}
		out = append(out, card)
	}
	return out
}

// ServiceDTO is a service as customers see it.
type ServiceDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Duration    int    `json:"duration"`
	Price       int64  `json:"price"`
	IsActive    bool   `json:"is_active"`
	SortOrder   int    `json:"sort_order"`
}

func newService(s *models.Service) ServiceDTO {
	return ServiceDTO{ID: s.ID, Name: s.Name, Description: s.Description, Duration: s.Duration, Price: s.Price, IsActive: s.IsActive, SortOrder: s.SortOrder}
}

func newServices(in []models.Service) []ServiceDTO {
	out := make([]ServiceDTO, 0, len(in))
	for i := range in {
		out = append(out, newService(&in[i]))
	}
	return out
}

// RulesDTO are the booking rules a customer agrees to.
type RulesDTO struct {
	MinNoticeMinutes        int `json:"min_notice_minutes"`
	MaxAdvanceDays          int `json:"max_advance_days"`
	BufferMinutes           int `json:"buffer_minutes"`
	CancellationCutoffHours int `json:"cancellation_cutoff_hours"`
	// AllowSeries: appointments can repeat every one or two weeks.
	AllowSeries bool `json:"allow_series"`
}

// OpeningHours is one weekly window.
type OpeningHours struct {
	DayOfWeek int    `json:"day_of_week"`
	StartTime string `json:"start_time"`
	EndTime   string `json:"end_time"`
}

type base struct {
	Summary
	Address       string     `json:"address"`
	Phone         string     `json:"phone"`
	Timezone      string     `json:"timezone"`
	TimezoneLabel string     `json:"timezone_label"`
	Rules         RulesDTO   `json:"rules"`
	Photos        []PhotoDTO `json:"photos"`
}

func newBase(p *models.ServiceProvider) base {
	return base{Summary: NewSummary(p), Address: p.Address, Phone: p.Phone, Timezone: p.Timezone, TimezoneLabel: localtime.Label(p.Timezone),
		Rules:  RulesDTO{MinNoticeMinutes: p.MinNoticeMinutes, MaxAdvanceDays: p.MaxAdvanceDays, BufferMinutes: p.BufferMinutes, CancellationCutoffHours: p.CancellationCutoffHours, AllowSeries: p.AllowSeries},
		Photos: newPhotos(p.Photos)}
}

// Page is a provider's public page.
type Page struct {
	base
	Services []ServiceDTO `json:"services"`
	// OpeningHours are the hours at which at least one person works.
	OpeningHours []OpeningHours `json:"opening_hours"`
	// Staff are the people a customer can choose from.
	Staff []PersonDTO `json:"staff"`
}

func clockHM(s string) string {
	if v, err := models.ParseClock(s); err == nil {
		return models.FormatClockHM(v)
	}
	return s
}

func newPage(p *models.ServiceProvider) Page {
	out := Page{base: newBase(p), Services: newServices(p.Services), OpeningHours: make([]OpeningHours, 0, len(p.Schedules)), Staff: make([]PersonDTO, 0, len(p.Staff))}
	for _, s := range p.Schedules { // sorted by day and start
		next := OpeningHours{DayOfWeek: s.DayOfWeek, StartTime: clockHM(s.StartTime), EndTime: clockHM(s.EndTime)}
		if n := len(out.OpeningHours); n > 0 {
			// "HH:MM" compares like the time it is.
			if last := &out.OpeningHours[n-1]; last.DayOfWeek == next.DayOfWeek && next.StartTime <= last.EndTime {
				last.EndTime = max(last.EndTime, next.EndTime)
				continue
			}
		}
		out.OpeningHours = append(out.OpeningHours, next)
	}
	for i := range p.Staff {
		out.Staff = append(out.Staff, newPerson(&p.Staff[i]))
	}
	return out
}

// ProfileDTO is a provider as its owner and administrators see it.
type ProfileDTO struct {
	base
	IsActive     bool       `json:"is_active"`
	Status       string     `json:"status"`
	StatusReason string     `json:"status_reason,omitempty"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// NewProfile maps a provider loaded with its category and photos.
func NewProfile(p *models.ServiceProvider) ProfileDTO {
	return ProfileDTO{base: newBase(p), IsActive: p.IsActive, Status: p.Status, StatusReason: p.StatusReason, ReviewedAt: p.ReviewedAt, CreatedAt: p.CreatedAt}
}
