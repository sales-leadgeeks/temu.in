package models

import "time"

// Kinds of ledger entries. Each may have either sign: a refund that turns out
// not to be owed comes back as a positive refund entry.
const (
	LedgerPayment = "payment"
	LedgerRefund  = "refund"
	// LedgerFee is what Temu.in keeps.
	LedgerFee = "fee"
	// LedgerSubsidy is the discount of a promo code of Temu.in, which the
	// business does not bear.
	LedgerSubsidy = "subsidy"
	LedgerPayout  = "payout"
)

// LedgerEntry is money Temu.in owes a business (positive) or no longer owes. The
// database refuses to change or delete entries.
type LedgerEntry struct {
	ID         uint `gorm:"primaryKey"`
	CreatedAt  time.Time
	ProviderID string
	BookingID  *uint
	Booking    *Booking `gorm:"foreignKey:BookingID"`
	PayoutID   *uint
	Kind       string
	Amount     int64
}

const (
	PayoutPending   = "pending"
	PayoutPaid      = "paid"
	PayoutCancelled = "cancelled"
	// PayoutReturned: the bank sent a transfer back, for example because the
	// account does not exist.
	PayoutReturned = "returned"
)

// Payout is money an administrator transfers to a business by hand.
type Payout struct {
	ID            uint `gorm:"primaryKey"`
	CreatedAt     time.Time
	ProviderID    string
	Provider      ServiceProvider `gorm:"foreignKey:ProviderID"`
	Amount        int64
	Status        string
	BankName      string
	AccountHolder string
	AccountNumber []byte // encrypted
	Last4         string
	CreatedBy     *uint
	ClosedBy      *uint
	ClosedAt      *time.Time
	Note          string
}

// PayoutAccount is the bank account of a business.
type PayoutAccount struct {
	ProviderID    string `gorm:"primaryKey"`
	BankName      string
	AccountHolder string
	AccountNumber []byte // encrypted
	Last4         string
	UpdatedAt     time.Time
}
