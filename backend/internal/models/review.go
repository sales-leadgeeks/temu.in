package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	ReviewPublished = "published"
	// ReviewHidden was taken down by an administrator and does not count
	// towards the rating.
	ReviewHidden = "hidden"
)

type Review struct {
	ID           string `gorm:"primaryKey"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    gorm.DeletedAt
	BookingID    uint
	Booking      Booking `gorm:"foreignKey:BookingID"`
	ProviderID   string
	Provider     ServiceProvider `gorm:"foreignKey:ProviderID"`
	UserID       uint
	User         User `gorm:"foreignKey:UserID"`
	Rating       int
	Comment      string
	Status       string `gorm:"default:published"`
	HiddenReason string
	Reply        string
	RepliedAt    *time.Time
}

func (Review) TableName() string { return "reviews" }

func (r *Review) BeforeCreate(*gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	return nil
}
