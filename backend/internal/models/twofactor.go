package models

import "time"

// TwoFactorSecret is what an authenticator app and the server share.
type TwoFactorSecret struct {
	UserID    uint   `gorm:"primaryKey"`
	Secret    []byte // encrypted
	LastStep  int64
	CreatedAt time.Time
}

// RecoveryCode signs a user in once without their device.
type RecoveryCode struct {
	UserID   uint   `gorm:"primaryKey"`
	CodeHash string `gorm:"primaryKey"`
}

// Changes to the security of an account that its owner hears about.
const (
	SecurityTwoFactorOn      = "two_factor_on"
	SecurityTwoFactorOff     = "two_factor_off"
	SecurityRecoveryCodeUsed = "recovery_code_used"
	SecurityGoogleLinked     = "google_linked"
	SecurityGoogleUnlinked   = "google_unlinked"
	SecurityBankAccount      = "bank_account_changed"
)
