package models

import "time"

// What a calendar feed shows: the appointments a person has booked, or those of
// their business.
const (
	FeedCustomer = "customer"
	FeedBusiness = "business"
)

// CalendarFeed is a private address for calendar apps.
type CalendarFeed struct {
	UserID     uint   `gorm:"primaryKey"`
	Kind       string `gorm:"primaryKey"`
	TokenHash  string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}
