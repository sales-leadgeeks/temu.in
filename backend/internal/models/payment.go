package models

import (
	"slices"
	"time"

	"gorm.io/gorm"
)

const (
	// PaymentStatusCreated: saved locally, the gateway has not been asked yet.
	PaymentStatusCreated = "created"
	PaymentStatusPending = "pending"
	// PaymentStatusFailed: the last attempt was denied. The customer can retry
	// on the same order, so this is not final.
	PaymentStatusFailed    = "failed"
	PaymentStatusExpired   = "expired"
	PaymentStatusCancelled = "cancelled"
	PaymentStatusSucceeded = "succeeded"
	PaymentStatusRefunded  = "refunded"
)

// OpenPaymentStatuses can still turn into money. The unique index
// idx_payments_one_open_per_booking uses the same list.
var OpenPaymentStatuses = []string{PaymentStatusCreated, PaymentStatusPending, PaymentStatusFailed}

type Payment struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`

	UserID *uint
	// BookingID is nil only for payments made before every payment had one.
	BookingID     *uint
	Provider      string
	OrderID       string
	SnapToken     string
	RedirectURL   string
	TransactionID string
	PaymentType   string
	Amount        int64
	// ReceivedAmount is what actually arrived; refunds are based on it.
	ReceivedAmount int64
	Currency       string
	Status         string
	ExpiresAt      *time.Time
	PaidAt         *time.Time

	LockedUntil *time.Time
	NextCheckAt *time.Time
	CheckCount  int
}

// Open reports whether the payment can still turn into money.
func (p *Payment) Open() bool { return slices.Contains(OpenPaymentStatuses, p.Status) }

// PaymentWebhookEvent records a processed provider notification. Midtrans has
// no event ID, so the key is a digest of the body.
type PaymentWebhookEvent struct {
	ID        string `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	EventKey  string
	PaymentID uint
	CreatedAt time.Time
}

const (
	RefundStatusPending    = "pending"
	RefundStatusProcessing = "processing"
	// RefundStatusManualRequired: the gateway cannot do it; an admin transfers
	// the money and records it.
	RefundStatusManualRequired = "manual_required"
	RefundStatusSucceeded      = "succeeded"
	// RefundStatusDismissed: not owed, by an admin's decision or because another
	// refund already covers it.
	RefundStatusDismissed = "dismissed"

	RefundReasonCustomerCancelled = "customer_cancelled"
	RefundReasonProviderCancelled = "provider_cancelled"
	RefundReasonAdminCancelled    = "admin_cancelled"
	// RefundReasonLatePayment: paid after the hold ended and the slot was gone.
	RefundReasonLatePayment = "late_payment"
	// RefundReasonDuplicatePayment: a second payment for a paid booking.
	RefundReasonDuplicatePayment = "duplicate_payment"
	RefundReasonAmountMismatch   = "amount_mismatch"
	RefundReasonOrphanPayment    = "orphan_payment"
	// RefundReasonExternal: made in the gateway's dashboard, not by this app.
	RefundReasonExternal         = "external"
	RefundReasonLegacyUnrefunded = "legacy_unrefunded"
)

// RefundStatuses lists every refund status, for validating filters.
var RefundStatuses = []string{RefundStatusPending, RefundStatusProcessing, RefundStatusManualRequired, RefundStatusSucceeded, RefundStatusDismissed}

type Refund struct {
	ID            uint `gorm:"primaryKey"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
	PaymentID     uint
	Payment       *Payment `gorm:"foreignKey:PaymentID"`
	BookingID     *uint
	Booking       *Booking `gorm:"foreignKey:BookingID"`
	RefundKey     string
	Amount        int64
	Reason        string
	Status        string
	Attempts      int
	NextAttemptAt time.Time
	LockedAt      *time.Time
	LastError     string
	CompletedAt   *time.Time
	CompletedBy   *uint
	Reference     string
}
