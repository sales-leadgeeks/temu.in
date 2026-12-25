package notification

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/ics"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

// Outbox turns business events into queued messages. Every method writes with
// the *gorm.DB it is given, so a message is queued in the same transaction as
// the change it reports: neither can exist without the other.
type Outbox struct {
	baseURL string
	// WhatsApp also queues reminders for people who agreed to them there.
	WhatsApp bool
}

// NewOutbox takes the public origin of the web app, used in links.
func NewOutbox(baseURL string) *Outbox {
	return &Outbox{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/")}
}

func (o *Outbox) link(path string) string { return o.baseURL + path }

type message struct {
	kind       string
	channel    string // email by default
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
	if m.channel == "" {
		m.channel = models.NotificationChannelEmail
	}
	return NewRepository(tx).Enqueue(tx.Statement.Context, &models.Notification{
		Type:             m.kind,
		Channel:          m.channel,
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
	err := tx.Preload("User").Preload("ServiceProvider", models.WithDeleted).Preload("ServiceProvider.User").Preload("Staff", models.WithDeleted).First(&b, id).Error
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
	if b.Staff.Name != "" {
		data["staff_name"] = b.Staff.Name
	}
	if b.Price > 0 {
		data["price"] = strconv.FormatInt(b.Price, 10)
	}
	if b.Discount > 0 {
		data["discount"] = strconv.FormatInt(b.Discount, 10)
	}
	return data
}

// timesFormat is one appointment for a calendar file: booking, version, start
// and end.
const timesFormat = "%d/%d/%d/%d"

// What happened to the other appointments of a series a message names.
const (
	alsoReserved  = "reserved" // held, and to be paid for later
	alsoCancelled = "cancelled"
	alsoMoved     = "moved"
	alsoExpired   = "expired"
)

// calendarTimes describes a booking, and others that changed with it, for
// appointmentFile. It reads them again: the callers' copies are older than the
// change. What was never confirmed is in nobody's calendar.
func calendarTimes(tx *gorm.DB, b *models.Booking, also []*models.Booking) (string, error) {
	ids := []uint{b.ID}
	for _, one := range also {
		ids = append(ids, one.ID)
	}
	var rows []models.Booking
	if err := tx.Where("id IN ? AND payment_status NOT IN ?", ids, []string{models.BookingPaymentUnpaid, models.BookingPaymentPending, models.BookingPaymentFailed}).Order("starts_at").Find(&rows).Error; err != nil {
		return "", fmt.Errorf("load appointments for the calendar file: %w", err)
	}
	var out []string
	for _, one := range rows {
		out = append(out, fmt.Sprintf(timesFormat, one.ID, ics.Sequence(one.CreatedAt, one.UpdatedAt), one.StartsAt.Unix(), one.EndsAt.Unix()))
	}
	return strings.Join(out, ","), nil
}

func datesOf(bookings []*models.Booking) string {
	out := make([]string, 0, len(bookings))
	for _, b := range bookings {
		out = append(out, b.BookingDate.Format(localtime.DateLayout))
	}
	return strings.Join(out, ",")
}

func merge(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, part := range parts {
		maps.Copy(out, part)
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
		data:      merge(data, map[string]string{"link": o.link(fmt.Sprintf("/dashboard/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

func (o *Outbox) BookingConfirmed(tx *gorm.DB, bookingID uint) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	extra := map[string]string{}
	var held []*models.Booking
	if b.SeriesID != nil {
		// The first appointment announces the whole series; the later ones each
		// report their own payment.
		var others []*models.Booking
		if err := tx.Where("series_id = ? AND id <> ?", *b.SeriesID, b.ID).Order("starts_at").Find(&others).Error; err != nil {
			return fmt.Errorf("load series for notification: %w", err)
		}
		if !slices.ContainsFunc(others, func(o *models.Booking) bool { return o.ID < b.ID }) {
			for _, o := range others {
				switch o.Status {
				case models.BookingStatusPending:
					extra["also_state"] = alsoReserved
					held = append(held, o)
				case models.BookingStatusConfirmed:
					held = append(held, o)
				}
			}
			extra["also"] = datesOf(held)
		}
	}
	if extra["times"], err = calendarTimes(tx, b, held); err != nil {
		return err
	}
	return o.toBoth(tx, b, "confirmed", models.NotificationTypeBookingConfirmationCustomer, models.NotificationTypeBookingConfirmationProvider, extra)
}

// BookingCancelled reports a cancellation; refund is what the customer gets
// back, 0 for nothing. also are the dates of later appointments of the series
// that were cancelled with it. released says that reserved appointments of the
// series now have to be paid soon.
func (o *Outbox) BookingCancelled(tx *gorm.DB, bookingID uint, refund int64, also []*models.Booking, released bool) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	extra := map[string]string{"reason": b.CancellationReason, "refund": strconv.FormatInt(refund, 10), "payment_status": b.PaymentStatus, "also": datesOf(also), "also_state": alsoCancelled}
	if extra["times"], err = calendarTimes(tx, b, also); err != nil {
		return err
	}
	if released {
		extra["released"] = "true"
	}
	if b.CancelledBy != nil {
		extra["cancelled_by"] = *b.CancelledBy
	}
	return o.toBoth(tx, b, "cancelled", models.NotificationTypeBookingCancellationCustomer, models.NotificationTypeBookingCancellationProvider, extra)
}

// BookingRescheduled reports a move away from the previous date and time. also
// are the new dates of later appointments of the series that moved with it.
func (o *Outbox) BookingRescheduled(tx *gorm.DB, bookingID uint, previousDate, previousStart time.Time, also []*models.Booking) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	extra := map[string]string{"previous_date": previousDate.Format(localtime.DateLayout), "previous_start": models.FormatClockHM(previousStart), "also": datesOf(also), "also_state": alsoMoved}
	if extra["times"], err = calendarTimes(tx, b, also); err != nil {
		return err
	}
	return o.toBoth(tx, b, fmt.Sprintf("rescheduled-%d", b.RescheduleCount), models.NotificationTypeBookingRescheduledCustomer, models.NotificationTypeBookingRescheduledProvider, extra)
}

// BookingAssigned tells the customer that somebody else takes the appointment.
// A business that shows no names has nothing to tell.
func (o *Outbox) BookingAssigned(tx *gorm.DB, bookingID uint) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil || b.Staff.Name == "" {
		return err
	}
	return o.enqueue(tx, message{kind: models.NotificationTypeBookingAssignedCustomer, key: fmt.Sprintf("booking:%d:assigned:%d", b.ID, b.UpdatedAt.UnixNano()), to: b.User,
		data:      merge(o.bookingData(b), map[string]string{"link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

// WaitlistOffer tells somebody on the waitlist that a time is held for them.
func (o *Outbox) WaitlistOffer(tx *gorm.DB, bookingID uint) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	return o.enqueue(tx, message{kind: models.NotificationTypeWaitlistOffer, key: fmt.Sprintf("booking:%d:offer", b.ID), to: b.User,
		data:      merge(o.bookingData(b), until(b), map[string]string{"link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

// BookingExpired tells the customer that an unpaid hold has ended. also are the
// dates of a series that ended with it. The provider hears about it when the
// time was reserved for long.
func (o *Outbox) BookingExpired(tx *gorm.DB, bookingID uint, also []*models.Booking) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	if b.SeriesID != nil && b.ExpiresAt != nil && b.ExpiresAt.Equal(b.PaymentDue()) {
		if err := o.enqueue(tx, message{kind: models.NotificationTypeBookingCancellationProvider, key: fmt.Sprintf("booking:%d:lapsed:%d", b.ID, b.StartsAt.Unix()), to: &b.ServiceProvider.User,
			data:      merge(o.bookingData(b), map[string]string{"unpaid": "true", "link": o.link(fmt.Sprintf("/dashboard/bookings/%d", b.ID))}),
			bookingID: &b.ID, providerID: &b.ProviderID}); err != nil {
			return err
		}
	}
	return o.enqueue(tx, message{kind: models.NotificationTypeBookingExpired, key: fmt.Sprintf("booking:%d:expired:%d", b.ID, b.StartsAt.Unix()), to: b.User,
		data:      merge(o.bookingData(b), map[string]string{"also": datesOf(also), "also_state": alsoExpired, "link": o.link("/p/" + b.ServiceProvider.Slug)}),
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
			if err := o.toBoth(tx, b, "reminder", models.NotificationTypeBookingReminderCustomer, models.NotificationTypeBookingReminderProvider, nil); err != nil {
				return err
			}
			if !o.WhatsApp || b.User == nil || b.User.WhatsAppConsentAt == nil {
				return nil
			}
			return o.enqueue(tx, message{kind: models.NotificationTypeBookingReminderCustomer, channel: models.NotificationChannelWhatsApp,
				key: fmt.Sprintf("booking:%d:reminder:%d:whatsapp", b.ID, b.StartsAt.Unix()), to: b.User, data: o.bookingData(b), bookingID: &b.ID, providerID: &b.ProviderID})
		}))
	}
	return errs
}

// dueLead is how long before its deadline an unpaid appointment of a series is
// announced.
const dueLead = 48 * time.Hour

// EnqueuePaymentReminders tells customers about reserved appointments of a
// series that have to be paid within the next two days.
func (o *Outbox) EnqueuePaymentReminders(db *gorm.DB, now time.Time) error {
	var ids []uint
	if err := db.Model(&models.Booking{}).
		Where("status = ? AND NOT is_offer AND expires_at > ? AND expires_at <= ?", models.BookingStatusPending, now, now.Add(dueLead)).
		// Only its own deadline, not the short hold right after booking.
		Where("expires_at = "+models.PaymentDueSQL).
		// Nobody should pay a business that was suspended or removed.
		Where("provider_id IN (SELECT id FROM service_providers WHERE status = ? AND deleted_at IS NULL)", models.ProviderApproved).
		Where(`NOT EXISTS (SELECT 1 FROM notifications n WHERE n.booking_id = bookings.id
			AND n.deduplication_key = 'booking:' || bookings.id || ':due:' || EXTRACT(EPOCH FROM bookings.expires_at)::bigint)`).
		Order("expires_at").Limit(500).Pluck("id", &ids).Error; err != nil {
		return fmt.Errorf("find payments due: %w", err)
	}
	var errs error
	for _, id := range ids {
		errs = errors.Join(errs, db.Transaction(func(tx *gorm.DB) error {
			b, err := loadBooking(tx, id)
			if err != nil {
				return err
			}
			return o.enqueue(tx, message{kind: models.NotificationTypePaymentDue, key: fmt.Sprintf("booking:%d:due:%d", b.ID, b.ExpiresAt.Unix()), to: b.User,
				data:      merge(o.bookingData(b), until(b), map[string]string{"link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
				bookingID: &b.ID, providerID: &b.ProviderID})
		}))
	}
	return errs
}

// until says when the hold of a booking ends, on the provider's clock.
func until(b *models.Booking) map[string]string {
	end := b.ExpiresAt.In(localtime.Location(b.ServiceProvider.Timezone))
	return map[string]string{"until_date": end.Format(localtime.DateLayout), "until_time": end.Format("15:04")}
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

// PasswordChanged warns the owner of an account.
func (o *Outbox) PasswordChanged(tx *gorm.DB, user *models.User, at time.Time) error {
	return o.enqueue(tx, message{kind: models.NotificationTypePasswordChanged, key: fmt.Sprintf("user:%d:password-changed:%d", user.ID, at.UnixNano()), to: user,
		data: map[string]string{"link": o.link("/forgot-password")}})
}

// SecurityChanged warns the owner of an account about one of the
// models.Security values.
func (o *Outbox) SecurityChanged(tx *gorm.DB, user *models.User, what string, at time.Time) error {
	return o.enqueue(tx, message{kind: models.NotificationTypeSecurityChanged, key: fmt.Sprintf("user:%d:%s:%d", user.ID, what, at.UnixNano()), to: user,
		data: map[string]string{"what": what, "link": o.link("/account/security")}})
}

// AccountSuspended and AccountRestored report an administrator's decision.
func (o *Outbox) AccountSuspended(tx *gorm.DB, user *models.User, reason string, at time.Time) error {
	return o.enqueue(tx, message{kind: models.NotificationTypeAccountSuspended, key: fmt.Sprintf("user:%d:suspended:%d", user.ID, at.UnixNano()), to: user,
		data: map[string]string{"reason": reason}})
}

func (o *Outbox) AccountRestored(tx *gorm.DB, user *models.User, at time.Time) error {
	return o.enqueue(tx, message{kind: models.NotificationTypeAccountRestored, key: fmt.Sprintf("user:%d:restored:%d", user.ID, at.UnixNano()), to: user,
		data: map[string]string{"link": o.link("/login")}})
}

// AccountDeleted says goodbye. Call it before the address is erased.
func (o *Outbox) AccountDeleted(tx *gorm.DB, user *models.User) error {
	return o.enqueue(tx, message{kind: models.NotificationTypeAccountDeleted, key: fmt.Sprintf("user:%d:deleted", user.ID), to: user, data: map[string]string{}})
}

func loadProvider(tx *gorm.DB, id string) (*models.ServiceProvider, error) {
	var p models.ServiceProvider
	if err := tx.Preload("User").First(&p, "id = ?", id).Error; err != nil {
		return nil, fmt.Errorf("load provider %s for notification: %w", id, err)
	}
	return &p, nil
}

// ProviderApplied tells every administrator that somebody waits for a
// decision.
func (o *Outbox) ProviderApplied(tx *gorm.DB, providerID string) error {
	p, err := loadProvider(tx, providerID)
	if err != nil {
		return err
	}
	var admins []models.User
	if err := tx.Find(&admins, "role = ? AND suspended_at IS NULL", models.RoleAdmin).Error; err != nil {
		return fmt.Errorf("load administrators: %w", err)
	}
	for i := range admins {
		if err := o.enqueue(tx, message{kind: models.NotificationTypeProviderApplied, key: fmt.Sprintf("provider:%s:applied:%d:%d", p.ID, p.UpdatedAt.UnixNano(), admins[i].ID), to: &admins[i],
			data:       map[string]string{"business_name": p.BusinessName, "city": p.City, "owner": p.User.Name, "link": o.link("/admin/providers/" + p.ID)},
			providerID: &p.ID}); err != nil {
			return err
		}
	}
	return nil
}

// ProviderDecided tells the owner what an administrator decided.
func (o *Outbox) ProviderDecided(tx *gorm.DB, providerID string) error {
	p, err := loadProvider(tx, providerID)
	if err != nil {
		return err
	}
	kind := map[string]string{models.ProviderApproved: models.NotificationTypeProviderApproved, models.ProviderRejected: models.NotificationTypeProviderRejected,
		models.ProviderSuspended: models.NotificationTypeProviderSuspended}[p.Status]
	return o.enqueue(tx, message{kind: kind, key: fmt.Sprintf("provider:%s:%s:%d", p.ID, p.Status, p.UpdatedAt.UnixNano()), to: &p.User,
		data:       map[string]string{"business_name": p.BusinessName, "reason": p.StatusReason, "link": o.link("/dashboard")},
		providerID: &p.ID})
}

// PayoutClosed tells a business that its money was transferred, or that the bank
// sent it back. The payout's Provider has to be loaded with its User.
func (o *Outbox) PayoutClosed(tx *gorm.DB, p *models.Payout) error {
	kind := models.NotificationTypePayoutPaid
	if p.Status == models.PayoutReturned {
		kind = models.NotificationTypePayoutReturned
	}
	return o.enqueue(tx, message{kind: kind, key: fmt.Sprintf("payout:%d:%s", p.ID, p.Status), to: &p.Provider.User,
		data: map[string]string{"amount": strconv.FormatInt(p.Amount, 10), "bank": p.BankName + " •••• " + p.Last4, "reference": p.Note, "link": o.link("/dashboard/balance")}, providerID: &p.ProviderID})
}

// ReviewRequest asks a customer how a completed appointment went.
func (o *Outbox) ReviewRequest(tx *gorm.DB, bookingID uint) error {
	b, err := loadBooking(tx, bookingID)
	if err != nil {
		return err
	}
	return o.enqueue(tx, message{kind: models.NotificationTypeReviewRequest, key: fmt.Sprintf("booking:%d:review-request", b.ID), to: b.User,
		data:      merge(o.bookingData(b), map[string]string{"link": o.link(fmt.Sprintf("/bookings/%d", b.ID))}),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

func (o *Outbox) review(tx *gorm.DB, r *models.Review, kind, path string, toProvider bool, extra map[string]string) error {
	b, err := loadBooking(tx, r.BookingID)
	if err != nil {
		return err
	}
	to := b.User
	if toProvider {
		to = &b.ServiceProvider.User
	}
	return o.enqueue(tx, message{kind: kind, key: "review:" + r.ID + ":" + kind, to: to,
		data:      merge(o.bookingData(b), merge(extra, map[string]string{"link": o.link(path)})),
		bookingID: &b.ID, providerID: &b.ProviderID})
}

func (o *Outbox) ReviewReceived(tx *gorm.DB, r *models.Review) error {
	return o.review(tx, r, models.NotificationTypeReviewReceived, "/dashboard/reviews", true, map[string]string{"rating": strconv.Itoa(r.Rating), "comment": r.Comment})
}

// ReviewReplied is sent once: editing a reply does not notify again.
func (o *Outbox) ReviewReplied(tx *gorm.DB, r *models.Review) error {
	return o.review(tx, r, models.NotificationTypeReviewReply, fmt.Sprintf("/bookings/%d", r.BookingID), false, map[string]string{"reply": r.Reply})
}
