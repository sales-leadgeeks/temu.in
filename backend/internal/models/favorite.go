package models

import "time"

// Favorite is a provider a customer saved.
type Favorite struct {
	ID         string `gorm:"primaryKey;default:gen_random_uuid()"`
	UserID     uint
	ProviderID string
	CreatedAt  time.Time
}
