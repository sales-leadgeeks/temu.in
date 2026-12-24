package models

import (
	"time"

	"gorm.io/gorm"
)

const (
	// BookingStatusPending holds the slot until ExpiresAt while the customer pays.
	BookingStatusPending   = "pending"
	BookingStatusConfirmed = "confirmed"
	BookingStatusCompleted = "completed"
	BookingStatusCancelled = "cancelled"
	// BookingStatusExpired is a hold that ended without payment.
	BookingStatusExpired = "expired"
	BookingStatusNoShow  = "no_show"

	BookingPaymentUnpaid        = "unpaid"
	BookingPaymentPending       = "pending"
	BookingPaymentPaid          = "paid"
	BookingPaymentFailed        = "failed"
	BookingPaymentNotRequired   = "not_required"
	BookingPaymentRefundPending = "refund_pending"
	BookingPaymentRefunded      = "refunded"

	BookingSourceOnline = "online"
	BookingSourceManual = "manual"

	CancelledByCustomer = "customer"
	CancelledByProvider = "provider"
	CancelledByAdmin    = "admin"
	CancelledBySystem   = "system"
)

// SlotHoldingStatuses are the statuses that occupy the provider's time. The
// bookings_no_overlap constraint uses the same list.
var SlotHoldingStatuses = []string{BookingStatusPending, BookingStatusConfirmed, BookingStatusCompleted, BookingStatusNoShow}

// BookingStatuses lists every status, for validating filters.
var BookingStatuses = []string{BookingStatusPending, BookingStatusConfirmed, BookingStatusCompleted, BookingStatusCancelled, BookingStatusExpired, BookingStatusNoShow}

type Booking struct {
	ID        uint           `gorm:"primaryKey"`
	CreatedAt time.Time      ``
	UpdatedAt time.Time      ``
	DeletedAt gorm.DeletedAt `gorm:"index"`

	// UserID is the customer's account; nil for bookings a provider entered
	// for somebody without one.
	UserID          *uint
	User            *User           `gorm:"foreignKey:UserID"`
	ProviderID      string          `gorm:"not null"`
	ServiceProvider ServiceProvider `gorm:"foreignKey:ProviderID"`
	ServiceID       *string
	// ServiceName and Price are what the customer agreed to; later edits to
	// the service do not change them.
	ServiceName string
	Price       int64
	// CancellationCutoffHours is the provider's rule at booking time.
	CancellationCutoffHours int

	CustomerName string
	// BookingDate, StartTime and EndTime are the provider's wall clock.
	BookingDate time.Time `gorm:"type:date"`
	StartTime   time.Time `gorm:"type:time;serializer:clock"`
	EndTime     time.Time `gorm:"type:time;serializer:clock"`
	// StartsAt, EndsAt and BlockedUntil are the matching instants;
	// BlockedUntil adds the provider's buffer.
	StartsAt     time.Time
	EndsAt       time.Time
	BlockedUntil time.Time
	// ExpiresAt ends the hold of a pending booking.
	ExpiresAt *time.Time

	Status             string
	Source             string `gorm:"default:online"`
	CustomerNotes      string
	AdminNotes         string
	CancellationReason string
	CancelledBy        *string
	CancelledAt        *time.Time
	CompletedAt        *time.Time
	RescheduleCount    int
	RescheduledAt      *time.Time

	PaymentStatus string
	// PaymentID is the latest payment attempt.
	PaymentID *uint
	Payment   *Payment `gorm:"foreignKey:PaymentID"`
}

type ProviderStats struct {
	TotalBookings     int64 `json:"total_bookings"`
	PendingBookings   int64 `json:"pending_bookings"`
	CompletedBookings int64 `json:"completed_bookings"`
	TotalRevenue      int64 `json:"total_revenue"`
}

// IdempotencyKey remembers which booking a client-chosen key created.
type IdempotencyKey struct {
	UserID      uint   `gorm:"primaryKey"`
	Key         string `gorm:"primaryKey"`
	RequestHash string
	BookingID   *uint
	CreatedAt   time.Time
}
