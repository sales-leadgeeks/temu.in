package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Service struct {
	ID          string `gorm:"primaryKey"`
	ProviderID  string
	Provider    ServiceProvider `gorm:"foreignKey:ProviderID"`
	Name        string
	Description string
	Duration    int   // minutes
	Price       int64 // whole rupiah; 0 is free
	IsActive    bool
	SortOrder   int
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// DeletedAt keeps services that bookings refer to.
	DeletedAt gorm.DeletedAt
}

func (Service) TableName() string { return "services" }

func (s *Service) BeforeCreate(*gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}
