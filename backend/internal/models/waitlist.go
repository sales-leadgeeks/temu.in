package models

import "time"

const (
	WaitlistWaiting = "waiting"
	// WaitlistOffered: BookingID holds a time for this customer.
	WaitlistOffered  = "offered"
	WaitlistAccepted = "accepted"
	// WaitlistMissed: the offer ran out unanswered.
	WaitlistMissed = "missed"
	// WaitlistLeft: the customer declined or left the list.
	WaitlistLeft = "left"
	// WaitlistEnded: the day passed without a free time.
	WaitlistEnded = "ended"
)

// WaitlistEntry is a customer waiting for a time on a full day.
type WaitlistEntry struct {
	ID              uint `gorm:"primaryKey"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
	UserID          uint
	User            User `gorm:"foreignKey:UserID"`
	ProviderID      string
	ServiceProvider ServiceProvider `gorm:"foreignKey:ProviderID"`
	ServiceID       string
	Service         Service `gorm:"foreignKey:ServiceID"`
	// StaffID is nil when anyone will do.
	StaffID *string
	Staff   *Staff    `gorm:"foreignKey:StaffID"`
	Date    time.Time `gorm:"type:date"`
	// FromTime and ToTime bound the part of the day that suits the customer.
	FromTime  time.Time `gorm:"type:time;serializer:clock"`
	ToTime    time.Time `gorm:"type:time;serializer:clock"`
	Status    string
	BookingID *uint
}
