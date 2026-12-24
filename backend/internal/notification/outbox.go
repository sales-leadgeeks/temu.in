package notification

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// Outbox turns business events into queued messages. Every method writes with
// the *gorm.DB it is given, so a message is queued in the same transaction as
// the change it reports: neither can exist without the other.
type Outbox struct {
	baseURL string
}

// NewOutbox takes the public origin of the web app, used in links.
func NewOutbox(baseURL string) *Outbox {
	return &Outbox{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/")}
}

func (o *Outbox) link(path string) string { return o.baseURL + path }

type message struct {
	kind       string
	key        string
	to         *models.User
	data       map[string]string
	bookingID  *uint
	providerID *string
}

func (o *Outbox) enqueue(tx *gorm.DB, m message) error {
	if m.to == nil || m.to.Email == "" {
		// Walk-in customers have no account to notify.
		return nil
	}
	payload, err := json.Marshal(m.data)
	if err != nil {
		return fmt.Errorf("marshal notification payload: %w", err)
	}
	return NewRepository(tx).Enqueue(tx.Statement.Context, &models.Notification{
		Type:             m.kind,
		Channel:          models.NotificationChannelEmail,
		DeduplicationKey: m.key,
		RecipientEmail:   m.to.Email,
		RecipientName:    m.to.Name,
		Locale:           m.to.Locale,
		Subject:          m.kind, // rendered at delivery
		Template:         m.kind,
		Payload:          string(payload),
		BookingID:        m.bookingID,
		UserID:           &m.to.ID,
		ProviderID:       m.providerID,
	})
}

func loadBooking(tx *gorm.DB, id uint) (*models.Booking, error) {
	var b models.Booking
	err := tx.Preload("User").Preload("ServiceProvider").Preload("ServiceProvider.User").First(&b, id).Error
	if err != nil {
		return nil, fmt.Errorf("load booking %d for notification: %w", id, err)
	}
	return &b, nil
}

func (o *Outbox) bookingData(b *models.Booking) map[string]string {
	data := map[string]string{
		"booking_id":    strconv.FormatUint(uint64(b.ID), 10),
		"customer_name": b.CustomerName,
		"business_name": b.ServiceProvider.BusinessName,
		"address":       b.ServiceProvider.Address,
		"service_name":  b.ServiceName,
		"date":          b.BookingDate.Format(localtime.DateLayout),
		"start_time":    models.FormatClockHM(b.StartTime),
		"end_time":      models.FormatClockHM(b.EndTime),
		"zone":          localtime.Label(b.ServiceProvider.Timezone),
		"starts_at":     b.StartsAt.UTC().Format(time.RFC3339),
		"notes":         b.CustomerNotes,
	}
	if b.Price > 0 {
		data["price"] = strconv.FormatInt(b.Price, 10)
	}
	return data
}

func merge(base map[string]string, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

// toBoth queues one message for the customer and one for the provider. The key
// carries the booking's start, so the same event after a reschedule is new.
func (o *Outbox) toBoth(tx *gorm.DB, b *models.Booking, event, customerKind, providerKind string, extra map[string]string) error {
	data := merge(o.bookingData(b), extra)
	key := fmt.Sprintf("booking:%d:%s:%d", b.ID, event, b.StartsAt.Unix())
	if err := o.enqueue(tx, message{kind: customerKind, key: key + ":customer", to: b.User,
		data:      merge(data, map[string]string{"link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID}); err != nil {
		return err
	}
	return o.enqueue(tx, message{kind: providerKind, key: key + ":provider", to: &b.ServiceProvider.User,
		data:      merge(data, map[string]string{"link": o.link("/dashboard/bookings")}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

func (o *Outbox) BookingConfirmed(tx *gorm.DB, bookingID uint) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	return o.toBoth(tx, b, "confirmed", models.NotificationTypeBookingConfirmationCustomer, models.NotificationTypeBookingConfirmationProvider, nil)
}

// BookingCancelled reports a cancellation; refund is what the customer gets
// back, 0 for nothing.
func (o *Outbox) BookingCancelled(tx *gorm.DB, bookingID uint, refund int64) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	extra := map[string]string{"reason": b.CancellationReason, "refund": strconv.FormatInt(refund, 10), "payment_status": b.PaymentStatus}
	if b.CancelledBy != nil {
		extra["cancelled_by"] = *b.CancelledBy
	}
	return o.toBoth(tx, b, "cancelled", models.NotificationTypeBookingCancellationCustomer, models.NotificationTypeBookingCancellationProvider, extra)
}

// BookingRescheduled reports a move away from the previous date and time.
func (o *Outbox) BookingRescheduled(tx *gorm.DB, bookingID uint, previousDate, previousStart time.Time) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	extra := map[string]string{"previous_date": previousDate.Format(localtime.DateLayout), "previous_start": models.FormatClockHM(previousStart)}
	return o.toBoth(tx, b, fmt.Sprintf("rescheduled-%d", b.RescheduleCount), models.NotificationTypeBookingRescheduledCustomer, models.NotificationTypeBookingRescheduledProvider, extra)
}

// BookingExpired tells the customer that an unpaid hold has ended.
func (o *Outbox) BookingExpired(tx *gorm.DB, bookingID uint) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	return o.enqueue(tx, message{kind: models.NotificationTypeBookingExpired, key: fmt.Sprintf("booking:%d:expired:%d", b.ID, b.StartsAt.Unix()), to: b.User,
		data:      merge(o.bookingData(b), map[string]string{"link": o.link("/providers/" + b.ProviderID)}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

func (o *Outbox) PaymentReceipt(tx *gorm.DB, bookingID uint, payment *models.Payment) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	return o.enqueue(tx, message{kind: models.NotificationTypePaymentReceipt, key: "payment:" + payment.OrderID + ":receipt", to: b.User,
		data: merge(o.bookingData(b), map[string]string{"amount": strconv.FormatInt(payment.Amount, 10), "order_id": payment.OrderID,
			"payment_type": payment.PaymentType, "link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

// RefundStarted tells a customer that money which arrived for a booking we
// could not honour is on its way back. Cancellations report their refund in
// BookingCancelled instead.
func (o *Outbox) RefundStarted(tx *gorm.DB, refund *models.Refund) error {
	return o.refund(tx, refund, models.NotificationTypeRefundStarted, "started")
}

func (o *Outbox) RefundCompleted(tx *gorm.DB, refund *models.Refund) error {
	return o.refund(tx, refund, models.NotificationTypeRefundCompleted, "completed")
}

func (o *Outbox) refund(tx *gorm.DB, refund *models.Refund, kind, stage string) error {
	if refund.BookingID == nil {
		return nil
	}
	b, err := loadBooking(tx, *refund.BookingID)
	if err != nil {
		return err
	}
	return o.enqueue(tx, message{kind: kind, key: "refund:" + refund.RefundKey + ":" + stage, to: b.User,
		data: merge(o.bookingData(b), map[string]string{"amount": strconv.FormatInt(refund.Amount, 10), "refund_reason": refund.Reason,
			"reference": refund.Reference, "link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

// reminderLead is how long before the appointment reminders go out.
const reminderLead = 24 * time.Hour

// EnqueueReminders queues reminders for confirmed bookings that start within
// the next 24 hours. A booking made or moved inside that window gets none: its
// confirmation has just been sent. The key contains the start time, so a
// rescheduled booking gets a reminder for its new time, and the worker drops a
// reminder whose booking changed after it was queued.
func (o *Outbox) EnqueueReminders(db *gorm.DB, now time.Time) error {
	var ids []uint
	if err := db.Model(&models.Booking{}).
		Where("status = ? AND starts_at > ? AND starts_at <= ?", models.BookingStatusConfirmed, now, now.Add(reminderLead)).
		Where("COALESCE(rescheduled_at, created_at) < starts_at - ? * INTERVAL '1 second'", int(reminderLead.Seconds())).
		Where(`NOT EXISTS (SELECT 1 FROM notifications n WHERE n.booking_id = bookings.id
			AND n.deduplication_key = 'booking:' || bookings.id || ':reminder:' || EXTRACT(EPOCH FROM bookings.starts_at)::bigint || ':provider')`).
		Order("starts_at").Limit(500).Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("find reminder bookings: %w", err)
	}
	var errs error
	for _, id := range ids {
		errs = errors.Join(errs, db.Transaction(func(tx *gorm.DB) error {
			b, err := loadBooking(tx, id)
			if err != nil {
				return err
			}
			return o.toBoth(tx, b, "reminder", models.NotificationTypeBookingReminderCustomer, models.NotificationTypeBookingReminderProvider, nil)
		}))
	}
	return errs
}

// tokenKey identifies a token in a deduplication key without storing it.
func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

func (o *Outbox) PasswordReset(tx *gorm.DB, user *models.User, token string) error {
	return o.enqueue(tx, message{kind: models.NotificationTypePasswordReset, key: fmt.Sprintf("user:%d:password-reset:%s", user.ID, tokenKey(token)), to: user,
		data: map[string]string{"link": o.link("/reset-password?token=" + url.QueryEscape(token))}})
}

func (o *Outbox) EmailVerification(tx *gorm.DB, user *models.User, token string) error {
	return o.enqueue(tx, message{kind: models.NotificationTypeEmailVerification, key: fmt.Sprintf("user:%d:email-verification:%s", user.ID, tokenKey(token)), to: user,
		data: map[string]string{"link": o.link("/verify-email?token=" + url.QueryEscape(token))}})
}
