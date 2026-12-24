package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ServiceProvider struct {
	ID           string    `json:"id" gorm:"type:uuid;primary_key;default:gen_random_uuid()"`
	UserID       uint      `json:"user_id" gorm:"not null"`
	User         User      `json:"user" gorm:"foreignKey:UserID"`
	BusinessName string    `json:"business_name" gorm:"type:varchar(255);not null"`
	BusinessType string    `json:"business_type" gorm:"type:varchar(50);not null"` // doctor, salon, consultant, studio
	Description  string    `json:"description" gorm:"type:text"`
	Address      string    `json:"address" gorm:"type:text"`
	Latitude     *float64  `json:"latitude" gorm:"type:decimal(10,8)"`
	Longitude    *float64  `json:"longitude" gorm:"type:decimal(11,8)"`
	PricingInfo  string    `json:"pricing_info" gorm:"type:jsonb"` // JSON string for pricing details
	IsActive     bool      `json:"is_active" gorm:"default:true"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`

	// Booking rules. All of them are evaluated in Timezone.
	// No GORM defaults: they would silently replace an explicit 0 on insert.
	Timezone                string `json:"timezone" gorm:"default:Asia/Jakarta"`
	MinNoticeMinutes        int    `json:"min_notice_minutes"`
	MaxAdvanceDays          int    `json:"max_advance_days"`
	BufferMinutes           int    `json:"buffer_minutes"`
	CancellationCutoffHours int    `json:"cancellation_cutoff_hours"`
}

// TableName specifies the table name for GORM
func (ServiceProvider) TableName() string {
	return "service_providers"
}

// BeforeCreate will set a UUID rather than numeric ID.
func (sp *ServiceProvider) BeforeCreate(tx *gorm.DB) (err error) {
	if sp.ID == "" {
		sp.ID = uuid.New().String()
	}
	return
}

// Default booking rules of a new provider.
const (
	DefaultMinNoticeMinutes        = 120
	DefaultMaxAdvanceDays          = 60
	DefaultCancellationCutoffHours = 24
)
