package models

import (
	"time"

	"gorm.io/gorm"
)

type User struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	Email    string `gorm:"uniqueIndex;not null" json:"email"`
	Password string `gorm:"not null" json:"-"`
	Name     string `json:"name"`
	Role     string `gorm:"default:user" json:"role"` // roles: user, admin

	// Locale is the language of the account: "id" (default) or "en".
	Locale string `gorm:"default:id" json:"locale"`

	IsVerified        bool    `gorm:"default:false" json:"isVerified"`
	VerificationToken *string `json:"-"`
}
