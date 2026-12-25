package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	// ProviderPending waits for an administrator's decision.
	ProviderPending  = "pending"
	ProviderApproved = "approved"
	ProviderRejected = "rejected"
	// ProviderSuspended was approved and later taken offline by an administrator.
	ProviderSuspended = "suspended"
)

// ProviderStatuses lists every status, for validating filters.
var ProviderStatuses = []string{ProviderPending, ProviderApproved, ProviderRejected, ProviderSuspended}

type Category struct {
	ID        uint `gorm:"primaryKey"`
	Slug      string
	NameID    string
	NameEN    string
	SortOrder int
	IsActive  bool
	CreatedAt time.Time
}

type ServiceProvider struct {
	ID         string `gorm:"primaryKey"`
	UserID     uint
	User       User `gorm:"foreignKey:UserID"`
	CategoryID uint
	Category   Category `gorm:"foreignKey:CategoryID"`
	// Slug is the readable part of the public address. It never changes, so
	// shared links keep working.
	Slug         string
	BusinessName string
	Description  string
	Address      string
	City         string
	Phone        string
	// IsActive is the owner's switch for taking bookings.
	IsActive     bool
	Status       string
	StatusReason string
	ReviewedBy   *uint
	ReviewedAt   *time.Time
	RatingCount  int
	RatingAvg    float64
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    gorm.DeletedAt

	// Booking rules. All of them are evaluated in Timezone.
	Timezone                string
	MinNoticeMinutes        int
	MaxAdvanceDays          int
	BufferMinutes           int
	CancellationCutoffHours int
	// AllowSeries lets customers reserve repeating appointments, which are paid
	// one by one later.
	AllowSeries bool

	Services  []Service              `gorm:"foreignKey:ProviderID"`
	Staff     []Staff                `gorm:"foreignKey:ProviderID"`
	Photos    []ProviderPhoto        `gorm:"foreignKey:ProviderID"`
	Schedules []AvailabilitySchedule `gorm:"foreignKey:ProviderID"`
}

// Default booking rules of a new provider.
const (
	DefaultMinNoticeMinutes        = 120
	DefaultMaxAdvanceDays          = 60
	DefaultCancellationCutoffHours = 24
)

func (ServiceProvider) TableName() string { return "service_providers" }

func (p *ServiceProvider) BeforeCreate(*gorm.DB) error {
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	return nil
}

// Bookable reports whether the public may see and book this provider.
func (p *ServiceProvider) Bookable() bool {
	return p.IsActive && p.Status == ProviderApproved && !p.DeletedAt.Valid
}

// WithDeleted is a Preload condition for records that must be shown even when
// the related row was archived, such as an old booking's provider.
func WithDeleted(db *gorm.DB) *gorm.DB { return db.Unscoped() }

// ProviderPhoto describes an uploaded picture. Its files are stored under its
// ID; see catalog.PhotoKey.
type ProviderPhoto struct {
	ID         string `gorm:"primaryKey"`
	ProviderID string
	Width      int
	Height     int
	SortOrder  int
	CreatedAt  time.Time
}
