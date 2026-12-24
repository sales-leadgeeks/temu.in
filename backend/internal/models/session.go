package models

import "time"

const (
	TokenPasswordReset     = "password_reset"
	TokenEmailVerification = "email_verification"
)

// UserToken is a one-time link sent by email. Only its SHA-256 is stored.
type UserToken struct {
	TokenHash string `gorm:"primaryKey"`
	UserID    uint
	Kind      string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// Session is one signed-in device: a family of rotating refresh tokens.
type Session struct {
	ID            string `gorm:"primaryKey;default:gen_random_uuid()"`
	UserID        uint
	CreatedAt     time.Time
	LastUsedAt    time.Time
	ExpiresAt     time.Time
	RevokedAt     *time.Time
	RevokedReason string
	UserAgent     string
	IP            string
}

type RefreshToken struct {
	TokenHash string `gorm:"primaryKey"`
	SessionID string
	CreatedAt time.Time
	RotatedAt *time.Time
}
