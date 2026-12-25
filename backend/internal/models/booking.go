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

// SlotHoldingStatuses are the statuses that occupy a person's time. The
// bookings_no_overlap constraint uses the same list.
var SlotHoldingStatuses = []string{BookingStatusPending, BookingStatusConfirmed, BookingStatusCompleted, BookingStatusNoShow}

// BookingStatuses lists every status, for validating filters.
var BookingStatuses = []string{BookingStatusPending, BookingStatusConfirmed, BookingStatusCompleted, BookingStatusCancelled, BookingStatusExpired, BookingStatusNoShow}

type Booking struct {
	ID        uint `gorm:"primaryKey"`
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt `gorm:"index"`

	// UserID is the customer's account; nil for bookings a provider entered
	// for somebody without one.
	UserID          *uint
	User            *User           `gorm:"foreignKey:UserID"`
	ProviderID      string          `gorm:"not null"`
	ServiceProvider ServiceProvider `gorm:"foreignKey:ProviderID"`
	// StaffID is the person who takes the appointment.
	StaffID   string
	Staff     Staff `gorm:"foreignKey:StaffID"`
	ServiceID *string
	// ServiceName and Price are what the customer agreed to; later edits to
	// the service do not change them.
	ServiceName string
	Price       int64
	// Discount was taken off Price with a promo code.
	Discount    int64
	PromoCodeID *uint
	PromoCode   *PromoCode `gorm:"foreignKey:PromoCodeID"`
	// PlatformFeeBPS is the share of Temu.in, fixed when the booking first earned
	// something.
	PlatformFeeBPS *int `gorm:"column:platform_fee_bps"`
	// CancellationCutoffHours is the provider's rule at booking time.
	CancellationCutoffHours int

	CustomerName  string
	CustomerPhone string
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
	// SeriesID connects appointments that repeat.
	SeriesID *uint
	// IsOffer marks a hold for somebody on the waitlist who has not accepted it.
	IsOffer bool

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

// BookingSeries are appointments that repeat every one or two weeks.
type BookingSeries struct {
	ID         uint `gorm:"primaryKey"`
	CreatedAt  time.Time
	EveryWeeks int
}

func (BookingSeries) TableName() string { return "booking_series" }

// PaymentDueSQL is PaymentDue for a query on bookings.
const PaymentDueSQL = "starts_at - LEAST(GREATEST(cancellation_cutoff_hours, 24), 72) * INTERVAL '1 hour'"

// PaymentDue is until when a reserved appointment of a series can be paid: as
// long as cancelling is free, but one to three days before it starts.
func (b *Booking) PaymentDue() time.Time {
	return b.StartsAt.Add(-time.Duration(min(max(b.CancellationCutoffHours, 24), 72)) * time.Hour)
}

// IdempotencyKey remembers which booking a client-chosen key created.
type IdempotencyKey struct {
	UserID      uint   `gorm:"primaryKey"`
	Key         string `gorm:"primaryKey"`
	RequestHash string
	BookingID   *uint
	CreatedAt   time.Time
}
