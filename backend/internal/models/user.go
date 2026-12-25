package models

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"
)

type User struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`

	// Email is always normalized; see NormalizeEmail.
	Email    string
	Password string `json:"-"`
	Name     string
	Role     string `gorm:"default:user"`
	// Locale is the language of the account: "id" (default) or "en".
	Locale     string `gorm:"default:id"`
	IsVerified bool
	// Phone is offered to providers when the customer books.
	Phone string
	// Optional emails. The messages always appear in the app.
	EmailReminders      bool `gorm:"default:true"`
	EmailReviewRequests bool `gorm:"default:true"`

	// WhatsAppConsentAt is when the user agreed to reminders on WhatsApp.
	WhatsAppConsentAt *time.Time `gorm:"column:whatsapp_consent_at"`

	// GoogleSub is the permanent ID of a linked Google account.
	GoogleSub *string
	// TwoFactorAt is set while signing in needs a second factor.
	TwoFactorAt *time.Time

	SuspendedAt      *time.Time
	SuspensionReason string
}

// NormalizeEmail gives every spelling of an address one form.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }
