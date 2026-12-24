package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Staff is a person who takes appointments. Every business has at least one.
type Staff struct {
	ID         string `gorm:"primaryKey"`
	ProviderID string
	// Name is empty for a business of one person that does not show who that
	// is.
	Name      string
	IsActive  bool
	SortOrder int
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt
	Services  []StaffService `gorm:"foreignKey:StaffID"`
}

func (Staff) TableName() string { return "staff" }

func (s *Staff) BeforeCreate(*gorm.DB) error {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	return nil
}

// StaffService says that a person does a service.
type StaffService struct {
	StaffID    string `gorm:"primaryKey"`
	ServiceID  string `gorm:"primaryKey"`
	ProviderID string
}

func (StaffService) TableName() string { return "staff_services" }
