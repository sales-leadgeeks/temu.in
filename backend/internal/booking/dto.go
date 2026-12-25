package booking

import (
	"time"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/review"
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
	CanReview       bool      `json:"can_review"`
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

// personDTO says who takes the appointment. The name is missing when the
// business does not show one.
type personDTO struct {
	StaffID   string `json:"staff_id"`
	StaffName string `json:"staff_name,omitempty"`
}

func newPersonDTO(b *models.Booking) personDTO {
	return personDTO{StaffID: b.StaffID, StaffName: b.Staff.Name}
}

// CustomerBookingDTO is the customer-facing view of their own booking. Admin
// notes are never exposed.
type CustomerBookingDTO struct {
	ID           uint    `json:"id"`
	ProviderID   string  `json:"provider_id"`
	ProviderSlug string  `json:"provider_slug"`
	ProviderName string  `json:"provider_name"`
	Address      string  `json:"address"`
	Phone        string  `json:"provider_phone"`
	ServiceID    *string `json:"service_id,omitempty"`
	ServiceName  string  `json:"service_name"`
	personDTO
	timeDTO
	CustomerName       string      `json:"customer_name"`
	CustomerPhone      string      `json:"customer_phone,omitempty"`
	CustomerNotes      string      `json:"customer_notes,omitempty"`
	Price              int64       `json:"price"`
	Discount           int64       `json:"discount"`
	PromoCode          string      `json:"promo_code,omitempty"`
	Status             string      `json:"status"`
	PaymentStatus      string      `json:"payment_status"`
	ExpiresAt          *time.Time  `json:"expires_at,omitempty"`
	IsOffer            bool        `json:"is_offer"`
	SeriesID           *uint       `json:"series_id,omitempty"`
	CancellationReason string      `json:"cancellation_reason,omitempty"`
	CancelledBy        *string     `json:"cancelled_by,omitempty"`
	Payment            *PaymentDTO `json:"payment,omitempty"`
	Refund             *RefundDTO  `json:"refund,omitempty"`
	Review             *review.DTO `json:"review,omitempty"`
	Terms              TermsDTO    `json:"terms"`
	CreatedAt          time.Time   `json:"created_at"`
}

// extras are the records shown with a booking.
type extras struct {
	refunds map[uint]models.Refund
	reviews map[uint]models.Review
}

func newCustomerBookingDTO(b *models.Booking, x extras, now time.Time) CustomerBookingDTO {
	terms := TermsFor(b, now)
	dto := CustomerBookingDTO{
		ID: b.ID, ProviderID: b.ProviderID, ProviderSlug: b.ServiceProvider.Slug, ProviderName: b.ServiceProvider.BusinessName,
		Address: b.ServiceProvider.Address, Phone: b.ServiceProvider.Phone, CustomerPhone: b.CustomerPhone, CreatedAt: b.CreatedAt,
		ServiceID: b.ServiceID, ServiceName: b.ServiceName, personDTO: newPersonDTO(b), timeDTO: newTimeDTO(b), CustomerName: b.CustomerName, CustomerNotes: b.CustomerNotes,
		Price: b.Price, Discount: b.Discount, Status: b.Status, PaymentStatus: b.PaymentStatus, ExpiresAt: b.ExpiresAt, IsOffer: b.IsOffer, SeriesID: b.SeriesID,
		CancellationReason: b.CancellationReason, CancelledBy: b.CancelledBy,
		Terms: TermsDTO{Deadline: terms.Deadline.UTC(), CanCancel: terms.CanCancel, RefundAmount: terms.RefundAmount, CanReschedule: terms.CanReschedule, ReschedulesLeft: terms.ReschedulesDue},
	}
	if b.PromoCode != nil {
		dto.PromoCode = b.PromoCode.Code
	}
	if p := b.Payment; p != nil {
		dto.Payment = &PaymentDTO{OrderID: p.OrderID, Status: p.Status, Amount: p.Amount, Currency: p.Currency, PaymentType: p.PaymentType, PaidAt: p.PaidAt}
		if b.Status == models.BookingStatusPending && p.Open() {
			dto.Payment.RedirectURL = p.RedirectURL
		}
	}
	if refund, ok := x.refunds[b.ID]; ok {
		dto.Refund = &RefundDTO{Status: refund.Status, Amount: refund.Amount, CompletedAt: refund.CompletedAt}
	}
	if r, ok := x.reviews[b.ID]; ok {
		dto.Review = new(review.NewDTO(&r))
	} else {
		dto.Terms.CanReview = b.Status == models.BookingStatusCompleted && !b.ServiceProvider.DeletedAt.Valid
	}
	return dto
}

// ProviderBookingDTO is what a provider owner (or admin) sees. It carries no
// customer email, role or admin notes: the customer is identified by the name
// and phone number they entered.
type ProviderBookingDTO struct {
	ID            uint    `json:"id"`
	CustomerName  string  `json:"customer_name"`
	CustomerPhone string  `json:"customer_phone"`
	ServiceID     *string `json:"service_id,omitempty"`
	ServiceName   string  `json:"service_name"`
	personDTO
	timeDTO
	Price              int64   `json:"price"`
	Discount           int64   `json:"discount"`
	PromoCode          string  `json:"promo_code,omitempty"`
	Status             string  `json:"status"`
	PaymentStatus      string  `json:"payment_status"`
	IsOffer            bool    `json:"is_offer"`
	SeriesID           *uint   `json:"series_id,omitempty"`
	Source             string  `json:"source"`
	CustomerNotes      string  `json:"customer_notes,omitempty"`
	CancellationReason string  `json:"cancellation_reason,omitempty"`
	CancelledBy        *string `json:"cancelled_by,omitempty"`
	// RefundOnCancel is what the customer gets back if the provider cancels.
	RefundOnCancel int64     `json:"refund_on_cancel"`
	CreatedAt      time.Time `json:"created_at"`
}

func newProviderBookingDTO(b *models.Booking) ProviderBookingDTO {
	dto := ProviderBookingDTO{
		ID: b.ID, CreatedAt: b.CreatedAt, CustomerName: b.CustomerName, CustomerPhone: b.CustomerPhone, ServiceID: b.ServiceID, ServiceName: b.ServiceName, personDTO: newPersonDTO(b), timeDTO: newTimeDTO(b), Price: b.Price, Discount: b.Discount,
		Status: b.Status, PaymentStatus: b.PaymentStatus, IsOffer: b.IsOffer, SeriesID: b.SeriesID, Source: b.Source, CustomerNotes: b.CustomerNotes,
		CancellationReason: b.CancellationReason, CancelledBy: b.CancelledBy,
	}
	if b.PromoCode != nil {
		dto.PromoCode = b.PromoCode.Code
	}
	if b.PaymentStatus == models.BookingPaymentPaid && b.Status == models.BookingStatusConfirmed {
		dto.RefundOnCancel = b.Price
	}
	return dto
}
