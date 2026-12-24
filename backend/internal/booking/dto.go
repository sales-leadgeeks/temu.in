package booking

import (
	"time"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// PaymentDTO is the customer's view of the latest payment attempt.
type PaymentDTO struct {
	OrderID     string     `json:"order_id"`
	Status      string     `json:"status"`
	Amount      int64      `json:"amount"`
	Currency    string     `json:"currency"`
	PaymentType string     `json:"payment_type,omitempty"`
	RedirectURL string     `json:"redirect_url,omitempty"`
	PaidAt      *time.Time `json:"paid_at,omitempty"`
}

// RefundDTO is the customer's view of a refund.
type RefundDTO struct {
	Status      string     `json:"status"`
	Amount      int64      `json:"amount"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
}

// TermsDTO tells the client what is still possible, so it never has to
// recompute the rules.
type TermsDTO struct {
	Deadline        time.Time `json:"deadline"`
	CanCancel       bool      `json:"can_cancel"`
	RefundAmount    int64     `json:"refund_amount"`
	CanReschedule   bool      `json:"can_reschedule"`
	ReschedulesLeft int       `json:"reschedules_left"`
}

type timeDTO struct {
	BookingDate   string    `json:"booking_date"`
	StartTime     string    `json:"start_time"`
	EndTime       string    `json:"end_time"`
	StartsAt      time.Time `json:"starts_at"`
	EndsAt        time.Time `json:"ends_at"`
	Timezone      string    `json:"timezone"`
	TimezoneLabel string    `json:"timezone_label"`
}

func newTimeDTO(b *models.Booking) timeDTO {
	return timeDTO{
		BookingDate: b.BookingDate.Format(localtime.DateLayout), StartTime: models.FormatClockHM(b.StartTime), EndTime: models.FormatClockHM(b.EndTime),
		StartsAt: b.StartsAt.UTC(), EndsAt: b.EndsAt.UTC(), Timezone: b.ServiceProvider.Timezone, TimezoneLabel: localtime.Label(b.ServiceProvider.Timezone),
	}
}

// CustomerBookingDTO is the customer-facing view of their own booking. Admin
// notes are never exposed.
type CustomerBookingDTO struct {
	ID           uint    `json:"id"`
	ProviderID   string  `json:"provider_id"`
	ProviderName string  `json:"provider_name"`
	Address      string  `json:"address"`
	ServiceID    *string `json:"service_id,omitempty"`
	ServiceName  string  `json:"service_name"`
	timeDTO
	CustomerName       string      `json:"customer_name"`
	CustomerNotes      string      `json:"customer_notes,omitempty"`
	Price              int64       `json:"price"`
	Status             string      `json:"status"`
	PaymentStatus      string      `json:"payment_status"`
	ExpiresAt          *time.Time  `json:"expires_at,omitempty"`
	CancellationReason string      `json:"cancellation_reason,omitempty"`
	CancelledBy        *string     `json:"cancelled_by,omitempty"`
	Payment            *PaymentDTO `json:"payment,omitempty"`
	Refund             *RefundDTO  `json:"refund,omitempty"`
	Terms              TermsDTO    `json:"terms"`
}

func newCustomerBookingDTO(b *models.Booking, refund *models.Refund, now time.Time) CustomerBookingDTO {
	terms := TermsFor(b, now)
	dto := CustomerBookingDTO{
		ID: b.ID, ProviderID: b.ProviderID, ProviderName: b.ServiceProvider.BusinessName, Address: b.ServiceProvider.Address,
		ServiceID: b.ServiceID, ServiceName: b.ServiceName, timeDTO: newTimeDTO(b), CustomerName: b.CustomerName, CustomerNotes: b.CustomerNotes,
		Price: b.Price, Status: b.Status, PaymentStatus: b.PaymentStatus, ExpiresAt: b.ExpiresAt,
		CancellationReason: b.CancellationReason, CancelledBy: b.CancelledBy,
		Terms: TermsDTO{Deadline: terms.Deadline.UTC(), CanCancel: terms.CanCancel, RefundAmount: terms.RefundAmount, CanReschedule: terms.CanReschedule, ReschedulesLeft: terms.ReschedulesDue},
	}
	if p := b.Payment; p != nil {
		dto.Payment = &PaymentDTO{OrderID: p.OrderID, Status: p.Status, Amount: p.Amount, Currency: p.Currency, PaymentType: p.PaymentType, PaidAt: p.PaidAt}
		if b.Status == models.BookingStatusPending && p.Open() {
			dto.Payment.RedirectURL = p.RedirectURL
		}
	}
	if refund != nil {
		dto.Refund = &RefundDTO{Status: refund.Status, Amount: refund.Amount, CompletedAt: refund.CompletedAt}
	}
	return dto
}

// ProviderBookingDTO is what a provider owner (or admin) sees. It carries no
// customer email, role or admin notes: the customer is identified by the name
// they entered.
type ProviderBookingDTO struct {
	ID           uint    `json:"id"`
	CustomerName string  `json:"customer_name"`
	ServiceID    *string `json:"service_id,omitempty"`
	ServiceName  string  `json:"service_name"`
	timeDTO
	Price              int64   `json:"price"`
	Status             string  `json:"status"`
	PaymentStatus      string  `json:"payment_status"`
	Source             string  `json:"source"`
	CustomerNotes      string  `json:"customer_notes,omitempty"`
	CancellationReason string  `json:"cancellation_reason,omitempty"`
	CancelledBy        *string `json:"cancelled_by,omitempty"`
}

func newProviderBookingDTO(b *models.Booking) ProviderBookingDTO {
	return ProviderBookingDTO{
		ID: b.ID, CustomerName: b.CustomerName, ServiceID: b.ServiceID, ServiceName: b.ServiceName, timeDTO: newTimeDTO(b), Price: b.Price,
		Status: b.Status, PaymentStatus: b.PaymentStatus, Source: b.Source, CustomerNotes: b.CustomerNotes,
		CancellationReason: b.CancellationReason, CancelledBy: b.CancelledBy,
	}
}
