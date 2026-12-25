// Package booking owns the life of a booking: holding a slot, paying for it,
// moving it, cancelling it and closing it.
package booking

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/promo"
)

var (
	ErrNotFound            = apierr.New(http.StatusNotFound, "booking_not_found", "booking not found")
	ErrSlotTaken           = availability.ErrSlotTaken
	ErrProviderUnavailable = apierr.New(http.StatusNotFound, "provider_not_found", "provider not found")
	ErrServiceUnavailable  = apierr.New(http.StatusNotFound, "service_not_found", "service not found for this provider")
	ErrSlotLength          = apierr.New(http.StatusBadRequest, "invalid_slot", "the slot does not match the duration of the service")
	ErrEmailNotVerified    = apierr.New(http.StatusForbidden, "email_not_verified", "verify your email before booking")
	ErrTooManyHolds        = apierr.New(http.StatusConflict, "too_many_holds", "pay for or cancel your unpaid bookings first")
	ErrKeyReused           = apierr.New(http.StatusUnprocessableEntity, "idempotency_key_reused", "this Idempotency-Key was used for a different booking")
	ErrNotPayable          = apierr.New(http.StatusConflict, "booking_not_payable", "this booking is not waiting for a payment")
	ErrNotCancellable      = apierr.New(http.StatusConflict, "booking_not_cancellable", "this booking can no longer be cancelled")
	ErrNotReschedulable    = apierr.New(http.StatusConflict, "booking_not_reschedulable", "only a confirmed booking can be moved")
	ErrCutoffPassed        = apierr.New(http.StatusConflict, "cutoff_passed", "the deadline for changing this booking has passed")
	ErrRescheduleLimit     = apierr.New(http.StatusConflict, "reschedule_limit", "this booking has already been moved twice")
	ErrSameSlot            = apierr.New(http.StatusBadRequest, "same_slot", "the booking is already at this time")
	ErrNotStarted          = apierr.New(http.StatusConflict, "booking_not_started", "the appointment has not started yet")
	ErrPastDay             = apierr.New(http.StatusBadRequest, "date_out_of_range", "choose a time from today up to one year ahead")
	ErrNotConfirmed        = apierr.New(http.StatusConflict, "booking_not_confirmed", "only a confirmed booking can be closed")
)

const (
	MaxReschedules = 2
	// maxHoldsPerUser stops one account from blocking a calendar with bookings
	// it never pays for.
	maxHoldsPerUser = 3
	// autoCompleteAfter closes bookings a provider forgot, so customers can
	// leave a review.
	autoCompleteAfter  = 24 * time.Hour
	idempotencyKeyLife = 48 * time.Hour
)

type Service struct {
	db           *gorm.DB
	availability *availability.Service
	payments     *payment.Service
	outbox       *notification.Outbox
	hold         time.Duration
	now          func() time.Time
}

// NewService takes how long an unpaid booking holds its slot.
func NewService(db *gorm.DB, slots *availability.Service, payments *payment.Service, outbox *notification.Outbox, hold time.Duration) *Service {
	return &Service{db: db, availability: slots, payments: payments, outbox: outbox, hold: hold, now: time.Now}
}

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

type CreateInput struct {
	UserID     uint
	ProviderID string
	ServiceID  string
	// StaffID asks for one person. Empty means anyone.
	StaffID      string
	CustomerName string
	// Phone defaults to the one in the account.
	Phone string
	Notes string
	// Date, Start and End are the provider's wall clock.
	Date, Start, End time.Time
	// Repeat adds the same appointment on later dates.
	Repeat *Repeat
	// PromoCode is what the customer typed. In a series it counts for the first
	// appointment.
	PromoCode      string
	IdempotencyKey string
}

func (in CreateInput) hash() string {
	raw, _ := json.Marshal([]any{in.ProviderID, in.ServiceID, in.StaffID, in.CustomerName, in.Phone, in.Notes, in.Date, in.Start, in.End, in.Repeat, in.PromoCode})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// setTimes derives the instants of a booking from the provider's wall clock.
func setTimes(b *models.Booking, p *models.ServiceProvider, date, start, end time.Time) {
	b.BookingDate, b.StartTime, b.EndTime = date, start, end
	b.StartsAt = localtime.Instant(date, start, p.Timezone)
	b.EndsAt = localtime.Instant(date, end, p.Timezone)
	b.BlockedUntil = b.EndsAt.Add(time.Duration(p.BufferMinutes) * time.Minute)
}

// Create books a slot. A free service is confirmed at once. Otherwise the slot
// is held while the customer pays: the hold is stored before the gateway is
// contacted and released when the gateway cannot open a payment.
func (s *Service) Create(ctx context.Context, in CreateInput) (*models.Booking, error) {
	var b *models.Booking
	var p *models.Payment
	replayed := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if in.IdempotencyKey != "" {
			original, err := s.claimKey(tx, in)
			if err != nil {
				return err
			}
			if original != 0 {
				b, replayed = &models.Booking{ID: original}, true
				return nil
			}
		}
		var err error
		if b, p, err = s.reserve(tx, in); err != nil {
			return err
		}
		if in.IdempotencyKey == "" {
			return nil
		}
		return tx.Model(&models.IdempotencyKey{}).Where("user_id = ? AND key = ?", in.UserID, in.IdempotencyKey).Update("booking_id", b.ID).Error
	})
	if err != nil {
		if database.IsOverlap(err) {
			return nil, ErrSlotTaken
		}
		return nil, err
	}
	if p != nil && !replayed {
		if err := s.payments.Open(ctx, p, b); err != nil {
			s.release(ctx, b, p, in)
			return nil, err
		}
	}
	return s.GetForCustomer(ctx, b.ID, in.UserID)
}

// claimKey reserves an idempotency key, or returns the booking an earlier
// request with the same key created. A concurrent duplicate waits here until
// the first request commits.
func (s *Service) claimKey(tx *gorm.DB, in CreateInput) (uint, error) {
	row := &models.IdempotencyKey{UserID: in.UserID, Key: in.IdempotencyKey, RequestHash: in.hash(), CreatedAt: s.now()}
	res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(row)
	if res.Error != nil {
		return 0, fmt.Errorf("claim idempotency key: %w", res.Error)
	}
	if res.RowsAffected == 1 {
		return 0, nil
	}
	var existing models.IdempotencyKey
	if err := tx.First(&existing, "user_id = ? AND key = ?", in.UserID, in.IdempotencyKey).Error; err != nil {
		return 0, fmt.Errorf("load idempotency key: %w", err)
	}
	if existing.RequestHash != in.hash() || existing.BookingID == nil {
		return 0, ErrKeyReused
	}
	return *existing.BookingID, nil
}

func (s *Service) reserve(tx *gorm.DB, in CreateInput) (*models.Booking, *models.Payment, error) {
	// Locked before the provider, everywhere: serialises the count of unpaid
	// holds below when one customer books with several providers at once.
	var user models.User
	if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&user, in.UserID).Error; err != nil {
		return nil, nil, fmt.Errorf("load customer: %w", err)
	}
	if !user.IsVerified {
		return nil, nil, ErrEmailNotVerified
	}
	// Serialises bookings per provider: competing requests queue here and then
	// see each other's rows, instead of deadlocking on the overlap constraint.
	provider, err := payment.LockProvider(tx, in.ProviderID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !provider.Bookable()) {
		return nil, nil, ErrProviderUnavailable
	}
	if err != nil {
		return nil, nil, fmt.Errorf("lock provider: %w", err)
	}
	var service models.Service
	err = tx.First(&service, "id = ? AND provider_id = ? AND is_active", in.ServiceID, in.ProviderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrServiceUnavailable
	}
	if err != nil {
		return nil, nil, fmt.Errorf("load service: %w", err)
	}
	if !in.Start.Add(time.Duration(service.Duration) * time.Minute).Equal(in.End) {
		return nil, nil, ErrSlotLength
	}
	person, err := s.availability.Choose(tx, provider, availability.Query{Minutes: service.Duration, ServiceID: service.ID, StaffID: in.StaffID}, in.Date, in.Start)
	if err != nil {
		return nil, nil, err
	}

	b := newBooking(&user, provider, &service, person)
	b.CustomerName, b.CustomerPhone, b.CustomerNotes = in.CustomerName, in.Phone, in.Notes
	if b.CustomerPhone == "" {
		b.CustomerPhone = user.Phone
	}
	setTimes(b, provider, in.Date, in.Start, in.End)
	if in.PromoCode != "" {
		code, discount, err := promo.Redeem(tx, provider, in.PromoCode, user.ID, service.Price, s.now())
		if err != nil {
			return nil, nil, err
		}
		b.PromoCodeID, b.Discount, b.Price = &code.ID, discount, service.Price-discount
		if in.Repeat != nil && b.Price == 0 {
			return nil, nil, promo.ErrSeries
		}
	}
	if in.Repeat != nil {
		if err := startSeries(tx, b, provider, in.Repeat); err != nil {
			return nil, nil, err
		}
	}
	if b.Price == 0 {
		if err := tx.Omit(clause.Associations).Create(b).Error; err != nil {
			return nil, nil, fmt.Errorf("save booking: %w", err)
		}
		if err := s.repeat(tx, b, provider, &service, in); err != nil {
			return nil, nil, err
		}
		if err := payment.StopWaiting(tx, b); err != nil {
			return nil, nil, err
		}
		if err := s.payments.Ledger().Sync(tx, b.ID, s.now()); err != nil {
			return nil, nil, err
		}
		return b, nil, s.outbox.BookingConfirmed(tx, b.ID)
	}

	if err := checkHolds(tx, user.ID); err != nil {
		return nil, nil, err
	}
	b.Status, b.PaymentStatus = models.BookingStatusPending, models.BookingPaymentUnpaid
	b.ExpiresAt = new(s.holdEnd(b.StartsAt))
	if err := tx.Omit(clause.Associations).Create(b).Error; err != nil {
		return nil, nil, fmt.Errorf("save booking: %w", err)
	}
	if err := s.repeat(tx, b, provider, &service, in); err != nil {
		return nil, nil, err
	}
	p, err := s.payments.Create(tx, b)
	return b, p, err
}

// checkHolds stops one account from blocking calendars with bookings it never
// pays for. A new series counts as one; its later appointments have a deadline
// of their own once the first is paid, and no longer count.
func checkHolds(tx *gorm.DB, userID uint) error {
	var holds int64
	if err := tx.Model(&models.Booking{}).Select("COUNT(DISTINCT COALESCE('s' || series_id, 'b' || id))").
		Where("user_id = ? AND status = ? AND NOT is_offer AND (series_id IS NULL OR expires_at <> "+models.PaymentDueSQL+")", userID, models.BookingStatusPending).
		Scan(&holds).Error; err != nil {
		return fmt.Errorf("count holds: %w", err)
	}
	if holds >= maxHoldsPerUser {
		return ErrTooManyHolds
	}
	return nil
}

// minHold is the shortest useful time to pay.
const minHold = 5 * time.Minute

// holdEnd is until when a new hold lasts. Nobody should still be paying when the
// appointment has begun.
func (s *Service) holdEnd(startsAt time.Time) time.Time {
	now := s.now()
	end := now.Add(s.hold)
	if end.After(startsAt) {
		end = startsAt
	}
	if short := now.Add(minHold); end.Before(short) {
		end = short
	}
	return end.Truncate(time.Second)
}

// newBooking is a confirmed booking without a time; the caller sets the rest.
func newBooking(user *models.User, p *models.ServiceProvider, service *models.Service, person *models.Staff) *models.Booking {
	return &models.Booking{
		UserID: &user.ID, User: user, ProviderID: p.ID, StaffID: person.ID, ServiceID: &service.ID, ServiceName: service.Name, Price: service.Price,
		CancellationCutoffHours: p.CancellationCutoffHours,
		Source:                  models.BookingSourceOnline, Status: models.BookingStatusConfirmed, PaymentStatus: models.BookingPaymentNotRequired,
	}
}

// release undoes a hold whose payment page could not be opened. The key is
// freed too, so the client can retry with it.
func (s *Service) release(ctx context.Context, b *models.Booking, p *models.Payment, in CreateInput) {
	ctx = context.WithoutCancel(ctx)
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Booking{}).Where("(id = ? OR series_id = ?) AND status = ?", b.ID, b.SeriesID, models.BookingStatusPending).
			Updates(map[string]any{"status": models.BookingStatusCancelled, "cancelled_by": models.CancelledBySystem, "cancelled_at": s.now(),
				"cancellation_reason": "payment_unavailable", "payment_status": models.BookingPaymentUnpaid, "expires_at": nil}).Error; err != nil {
			return err
		}
		if err := tx.Model(&models.Payment{}).Where("id = ? AND status = ?", p.ID, models.PaymentStatusCreated).
			Updates(map[string]any{"status": models.PaymentStatusCancelled, "next_check_at": nil}).Error; err != nil {
			return err
		}
		if in.IdempotencyKey == "" {
			return nil
		}
		return tx.Delete(&models.IdempotencyKey{}, "user_id = ? AND key = ?", in.UserID, in.IdempotencyKey).Error
	})
	if err != nil {
		// The hold still ends by itself when it expires.
		slog.ErrorContext(ctx, "release hold failed", "booking_id", b.ID, "error", err)
	}
}

// Pay returns the booking with a usable payment page: the open one, or a new
// attempt when the previous one ended. It works while the hold is active.
func (s *Service) Pay(ctx context.Context, id, userID uint) (*models.Booking, error) {
	b, err := s.GetForCustomer(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	if b.Payment != nil && b.Status == models.BookingStatusPending {
		// The local state may be stale: never open a second attempt for a
		// booking that has just been paid.
		if _, err := s.payments.Sync(ctx, b.Payment.OrderID); err != nil {
			slog.WarnContext(ctx, "refresh payment before paying failed", "booking_id", id, "error", err)
		} else if b, err = s.GetForCustomer(ctx, id, userID); err != nil {
			return nil, err
		}
	}
	if b.Status == models.BookingStatusConfirmed && b.PaymentStatus == models.BookingPaymentPaid {
		return b, nil
	}
	if b.Status != models.BookingStatusPending || b.IsOffer || b.ExpiresAt == nil || !b.ExpiresAt.After(s.now()) {
		return nil, ErrNotPayable
	}
	p := b.Payment
	switch {
	case p != nil && p.Open() && p.ExpiresAt != nil && !p.ExpiresAt.After(s.now()):
		// The attempt is over although the booking is still held.
		if p, err = s.newAttempt(ctx, id); err != nil {
			return nil, err
		}
	case p != nil && p.Open() && p.Status != models.PaymentStatusCreated:
		return b, nil // the hosted page also lets a customer retry a denied payment
	case p != nil && p.Status == models.PaymentStatusCreated:
		if err := s.payments.Lock(ctx, p.ID); err != nil {
			// Another request may have opened the page since it was read.
			if now, findErr := s.GetForCustomer(ctx, id, userID); findErr == nil && now.Payment != nil && now.Payment.Open() && now.Payment.RedirectURL != "" {
				return now, nil
			}
			return nil, err
		}
	default:
		if p, err = s.newAttempt(ctx, id); err != nil {
			return nil, err
		}
	}
	if err := s.payments.Open(ctx, p, b); err != nil {
		return nil, err
	}
	return s.GetForCustomer(ctx, id, userID)
}

func (s *Service) newAttempt(ctx context.Context, id uint) (*models.Payment, error) {
	var p *models.Payment
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := lockBooking(tx, "id = ?", id)
		if err != nil {
			return err
		}
		if b.Status != models.BookingStatusPending || !b.ExpiresAt.After(s.now()) {
			return ErrNotPayable
		}
		// The appointments of a series are held for weeks; meanwhile the business
		// may have been suspended or removed. One that only pauses new bookings
		// keeps the ones it has.
		var provider models.ServiceProvider
		if err := tx.First(&provider, "id = ?", b.ProviderID).Error; errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && provider.Status != models.ProviderApproved) {
			return ErrProviderUnavailable
		} else if err != nil {
			return fmt.Errorf("load provider: %w", err)
		}
		// Attempts that are over no longer count. Reconciliation goes on, so money
		// that arrives for one is still found.
		if err := tx.Model(&models.Payment{}).Where("booking_id = ? AND status IN ? AND expires_at <= ?", id, models.OpenPaymentStatuses, s.now()).
			Update("status", models.PaymentStatusExpired).Error; err != nil {
			return fmt.Errorf("end old payment attempts: %w", err)
		}
		var open int64
		if err := tx.Model(&models.Payment{}).Where("booking_id = ? AND status IN ?", id, models.OpenPaymentStatuses).Count(&open).Error; err != nil {
			return err
		}
		if open > 0 {
			return payment.ErrInProgress
		}
		p, err = s.payments.Create(tx, b)
		return err
	})
	return p, err
}

// RefreshPayment asks the gateway about a booking's payment and returns the
// result. The customer's return page uses it, so it never has to trust what
// the redirect claims.
func (s *Service) RefreshPayment(ctx context.Context, id, userID uint) (*models.Booking, error) {
	b, err := s.GetForCustomer(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	if b.Payment == nil || !b.Payment.Open() {
		return b, nil
	}
	if _, err := s.payments.Sync(ctx, b.Payment.OrderID); err != nil {
		slog.WarnContext(ctx, "refresh payment failed", "booking_id", id, "error", err)
		return b, nil // the stored state is still correct, only possibly old
	}
	return s.GetForCustomer(ctx, id, userID)
}

func lockBooking(tx *gorm.DB, query string, args ...any) (*models.Booking, error) {
	var b models.Booking
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(query, args...).First(&b).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &b, err
}

// Terms says what a customer can still do with a booking and what it costs.
type Terms struct {
	Deadline       time.Time
	CanCancel      bool
	RefundAmount   int64
	CanReschedule  bool
	ReschedulesDue int
}

// TermsFor applies the customer's rules: a full refund before the cutoff and
// nothing after it.
func TermsFor(b *models.Booking, now time.Time) Terms {
	t := Terms{Deadline: b.StartsAt.Add(-time.Duration(b.CancellationCutoffHours) * time.Hour), ReschedulesDue: max(0, MaxReschedules-b.RescheduleCount)}
	active := b.Status == models.BookingStatusPending || b.Status == models.BookingStatusConfirmed
	t.CanCancel = active && now.Before(b.StartsAt)
	if t.CanCancel && b.PaymentStatus == models.BookingPaymentPaid && now.Before(t.Deadline) {
		t.RefundAmount = b.Price
	}
	t.CanReschedule = b.Status == models.BookingStatusConfirmed && b.UserID != nil && t.ReschedulesDue > 0 && now.Before(t.Deadline)
	return t
}

// CancelOptions widen a cancellation.
type CancelOptions struct {
	// Following also ends every later appointment of the series.
	Following bool
	// CloseTime keeps the time closed instead of giving it to somebody else: the
	// provider cannot come.
	CloseTime bool
}

// Cancel ends a booking. by is one of the models.CancelledBy values and
// decides the refund: customers follow the cutoff, providers and admins always
// refund in full. Cancelling twice is a no-op.
func (s *Service) Cancel(ctx context.Context, id uint, by, reason string, options ...CancelOptions) error {
	var o CancelOptions
	if len(options) > 0 {
		o = options[0]
	}
	var open []*models.Payment
	var freed string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// A payment for another appointment of the series may arrive right now;
		// it takes this lock too.
		var peek models.Booking
		if err := tx.Select("provider_id").First(&peek, id).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("find booking: %w", err)
		}
		if _, err := payment.LockProvider(tx, peek.ProviderID); err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		all, err := lockWithFollowing(tx, id, o.Following)
		if err != nil {
			return err
		}
		b := all[0]
		if b.Status == models.BookingStatusCancelled {
			return nil
		}
		paid := slices.ContainsFunc(all, func(one *models.Booking) bool { return one.PaymentStatus == models.BookingPaymentPaid })
		if b.Status != models.BookingStatusPending && b.Status != models.BookingStatusConfirmed {
			return ErrNotCancellable
		}
		if by == models.CancelledByCustomer && !TermsFor(b, s.now()).CanCancel {
			return ErrNotCancellable
		}
		freed = b.ProviderID
		var refund int64
		for _, one := range all {
			p, amount, err := s.cancelOne(tx, one, by, reason)
			if err != nil {
				return err
			}
			refund += amount
			if p != nil {
				open = append(open, p)
			}
			if err := s.payments.Ledger().Sync(tx, one.ID, s.now()); err != nil {
				return err
			}
		}
		if o.CloseTime || (b.IsOffer && by != models.CancelledByCustomer) {
			if err := closeTimes(tx, all); err != nil {
				return err
			}
		}
		if b.IsOffer {
			// Declining an offer is not news to anybody. When the business takes it
			// back the customer keeps their place.
			if by == models.CancelledByCustomer {
				return endWaiting(tx, id, models.WaitlistLeft)
			}
			return waitAgain(tx, id)
		}
		released := false
		if by == models.CancelledByCustomer && paid {
			if released, err = s.releaseUnpaidSeries(tx, b); err != nil {
				return err
			}
		}
		return s.outbox.BookingCancelled(tx, id, refund, all[1:], released)
	})
	if err != nil {
		return err
	}
	// First: the calendar shows the time as free from now on.
	if freed != "" {
		s.timeFreed(ctx, freed)
	}
	for _, p := range open {
		s.payments.CancelAtGateway(ctx, p)
	}
	return nil
}

// closeTimes takes the times of cancelled bookings out of the calendar of their
// person.
func closeTimes(tx *gorm.DB, bookings []*models.Booking) error {
	for _, b := range bookings {
		row := models.AvailabilityException{ProviderID: b.ProviderID, StaffID: &b.StaffID, Date: b.BookingDate, StartTime: models.FormatClock(b.StartTime), EndTime: models.FormatClock(b.EndTime)}
		if err := tx.Omit(clause.Associations).Create(&row).Error; err != nil {
			return fmt.Errorf("close the time: %w", err)
		}
	}
	return nil
}

// releaseUnpaidSeries shortens the reservations of a series of which nothing is
// paid any more: paying once must not block a calendar for months. It returns
// whether there were any.
func (s *Service) releaseUnpaidSeries(tx *gorm.DB, b *models.Booking) (bool, error) {
	if b.SeriesID == nil {
		return false, nil
	}
	var kept int64
	if err := tx.Model(&models.Booking{}).Where("series_id = ? AND status IN ?", *b.SeriesID,
		[]string{models.BookingStatusConfirmed, models.BookingStatusCompleted, models.BookingStatusNoShow}).Count(&kept).Error; err != nil {
		return false, fmt.Errorf("count series: %w", err)
	}
	if kept > 0 {
		return false, nil
	}
	end := s.now().Add(s.hold).Truncate(time.Second)
	res := tx.Model(&models.Booking{}).Where("series_id = ? AND status = ? AND expires_at > ?", *b.SeriesID, models.BookingStatusPending, end).Update("expires_at", end)
	if res.Error != nil {
		return false, fmt.Errorf("release series: %w", res.Error)
	}
	return res.RowsAffected > 0, nil
}

// cancelOne ends one locked, active booking. It returns the open payment, which
// the gateway should close, and the amount that goes back.
func (s *Service) cancelOne(tx *gorm.DB, b *models.Booking, by, reason string) (open *models.Payment, refund int64, err error) {
	terms := TermsFor(b, s.now())
	if b.Status == models.BookingStatusPending && b.PaymentID != nil {
		var p models.Payment
		if err := tx.First(&p, *b.PaymentID).Error; err != nil {
			return nil, 0, err
		}
		open = &p
	}
	if b.PaymentStatus == models.BookingPaymentPaid && (by != models.CancelledByCustomer || terms.RefundAmount > 0) {
		reasons := map[string]string{models.CancelledByCustomer: models.RefundReasonCustomerCancelled, models.CancelledByProvider: models.RefundReasonProviderCancelled}
		refundReason := reasons[by]
		if refundReason == "" {
			refundReason = models.RefundReasonAdminCancelled
		}
		if refund, err = s.payments.RefundBooking(tx, b, refundReason); err != nil {
			return nil, 0, err
		}
	}
	updates := map[string]any{"status": models.BookingStatusCancelled, "cancelled_by": by, "cancelled_at": s.now(), "cancellation_reason": reason, "expires_at": nil}
	if refund > 0 {
		updates["payment_status"] = models.BookingPaymentRefundPending
	}
	if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).Updates(updates).Error; err != nil {
		return nil, 0, fmt.Errorf("cancel booking: %w", err)
	}
	return open, refund, nil
}

// Reschedule moves a customer's confirmed booking at its original price and
// length. It stays with the same person while that person still works there.
func (s *Service) Reschedule(ctx context.Context, id, userID uint, date, start, end time.Time) error {
	return s.reschedule(ctx, id, userID, date, start, end, false)
}

// RescheduleFollowing moves an appointment of a series, and every later one by
// the same number of days to the same time. Either all of them move or none.
func (s *Service) RescheduleFollowing(ctx context.Context, id, userID uint, date, start, end time.Time) error {
	return s.reschedule(ctx, id, userID, date, start, end, true)
}

func (s *Service) reschedule(ctx context.Context, id, userID uint, date, start, end time.Time, following bool) error {
	var freed string
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var peek models.Booking
		err := tx.Select("provider_id").First(&peek, "id = ? AND user_id = ?", id, userID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		provider, err := payment.LockProvider(tx, peek.ProviderID)
		if err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		if !provider.Bookable() {
			return ErrProviderUnavailable
		}
		all, err := lockWithFollowing(tx, id, following)
		if err != nil {
			return err
		}
		b := all[0]
		if b.Status != models.BookingStatusConfirmed {
			return ErrNotReschedulable
		}
		if !s.now().Before(TermsFor(b, s.now()).Deadline) {
			return ErrCutoffPassed
		}
		if !start.Add(b.EndsAt.Sub(b.StartsAt)).Equal(end) {
			return ErrSlotLength
		}
		target := localtime.Instant(date, start, provider.Timezone)
		if b.StartsAt.Equal(target) {
			return ErrSameSlot
		}
		previousDate, previousStart, days := b.BookingDate, b.StartTime, int(date.Sub(b.BookingDate)/(24*time.Hour))
		// Appointments of a series may move into each other's place, so the one
		// in front goes first.
		order := slices.Clone(all)
		slices.SortFunc(order, func(x, y *models.Booking) int {
			if target.After(b.StartsAt) {
				x, y = y, x
			}
			return x.StartsAt.Compare(y.StartsAt)
		})
		var conflicts []Conflict
		for _, one := range order {
			to := one.BookingDate.AddDate(0, 0, days)
			err := s.moveOne(tx, one, provider, to, start)
			var known *apierr.Error
			if len(all) > 1 && errors.As(err, &known) {
				conflicts = append(conflicts, Conflict{Date: to.Format(localtime.DateLayout), Code: known.Code})
				continue
			}
			if err != nil {
				return err
			}
		}
		if len(conflicts) > 0 {
			return seriesConflict(conflicts)
		}
		freed = b.ProviderID
		return s.outbox.BookingRescheduled(tx, id, previousDate, previousStart, all[1:])
	})
	if database.IsOverlap(err) {
		return ErrSlotTaken
	}
	if err == nil {
		s.timeFreed(ctx, freed)
	}
	return err
}

// moveOne gives a locked booking a new time.
func (s *Service) moveOne(tx *gorm.DB, b *models.Booking, p *models.ServiceProvider, date, start time.Time) error {
	if b.RescheduleCount >= MaxReschedules {
		return ErrRescheduleLimit
	}
	length := b.EndsAt.Sub(b.StartsAt)
	person, err := s.stayWith(tx, p, b, int(length/time.Minute), date, start)
	if err != nil {
		return err
	}
	b.StaffID = person.ID
	setTimes(b, p, date, start, start.Add(length))
	b.RescheduleCount++
	b.RescheduledAt = new(s.now())
	if b.Status == models.BookingStatusPending {
		b.ExpiresAt = new(b.PaymentDue())
		if !b.ExpiresAt.After(s.now()) {
			return availability.ErrSlotTooSoon // there would be no time left to pay
		}
	}
	if err := tx.Model(b).Select("staff_id", "booking_date", "start_time", "end_time", "starts_at", "ends_at", "blocked_until", "reschedule_count", "rescheduled_at", "expires_at").
		Updates(b).Error; err != nil {
		return fmt.Errorf("move booking: %w", err)
	}
	return nil
}

// stayWith finds the person for a moved booking: the same one, or, when that
// person has left, anyone who does the service.
func (s *Service) stayWith(tx *gorm.DB, p *models.ServiceProvider, b *models.Booking, minutes int, date, start time.Time) (*models.Staff, error) {
	q := availability.Query{Minutes: minutes, StaffID: b.StaffID, Ignore: []uint{b.ID}}
	person, err := s.availability.Choose(tx, p, q, date, start)
	if !errors.Is(err, availability.ErrStaffNotFound) {
		return person, err
	}
	if q, err = anyoneElse(tx, b, q); err != nil {
		return nil, err
	}
	return s.availability.Choose(tx, p, q, date, start)
}

// anyoneElse widens a query for a booking whose person has left to everybody who
// does the service. When the service is no longer offered, everybody qualifies.
func anyoneElse(tx *gorm.DB, b *models.Booking, q availability.Query) (availability.Query, error) {
	q.StaffID, q.ServiceID = "", ""
	if b.ServiceID == nil {
		return q, nil
	}
	var n int64
	if err := tx.Model(&models.Service{}).Where("id = ? AND is_active", *b.ServiceID).Count(&n).Error; err != nil {
		return q, fmt.Errorf("find service: %w", err)
	}
	if n > 0 {
		q.ServiceID = *b.ServiceID
	}
	return q, nil
}

// Close records how a confirmed appointment ended: completed or no_show.
func (s *Service) Close(ctx context.Context, id uint, status string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := lockBooking(tx, "id = ?", id)
		if err != nil {
			return err
		}
		if b.Status == status {
			return nil
		}
		if b.Status != models.BookingStatusConfirmed {
			return ErrNotConfirmed
		}
		if b.StartsAt.After(s.now()) {
			return ErrNotStarted
		}
		if err := tx.Model(&models.Booking{}).Where("id = ?", id).Updates(map[string]any{"status": status, "completed_at": s.now()}).Error; err != nil {
			return fmt.Errorf("close booking: %w", err)
		}
		if status != models.BookingStatusCompleted {
			return nil
		}
		return s.outbox.ReviewRequest(tx, id)
	})
}

// expiryCheckTimeout is short because freeing the slot must not wait for a slow
// gateway.
const expiryCheckTimeout = 3 * time.Second

// ExpireHolds ends unpaid bookings whose time is up. The gateway is asked
// first, because a payment made in the last seconds may not have been reported
// yet. When it does not answer it is not asked again in this run and the slots
// are freed anyway: a payment that shows up later revives the booking or is
// refunded.
//
// Appointments of a series that end at the same moment end together, led by the
// first of them: its payment decides about the others.
func (s *Service) ExpireHolds(ctx context.Context) error {
	var due []models.Booking
	if err := s.db.WithContext(ctx).Where("status = ? AND expires_at <= ?", models.BookingStatusPending, s.now()).
		Where(`NOT EXISTS (SELECT 1 FROM bookings e WHERE e.series_id = bookings.series_id AND e.id < bookings.id
			AND e.status = 'pending' AND e.expires_at = bookings.expires_at)`).
		Order("expires_at, id").Limit(100).Find(&due).Error; err != nil {
		return fmt.Errorf("find expired holds: %w", err)
	}
	gatewayAnswers := true
	var errs error
	var ended []*models.Payment
	for i := range due {
		payments, err := s.expire(ctx, &due[i], &gatewayAnswers)
		if err != nil {
			errs = errors.Join(errs, fmt.Errorf("expire booking %d: %w", due[i].ID, err))
		}
		ended = append(ended, payments...)
	}
	// Only once every slot is free. The gateway ends these transactions at the
	// same moment by itself, so skipping this loses nothing.
	for _, p := range ended {
		if !gatewayAnswers || ctx.Err() != nil {
			break
		}
		s.payments.CancelAtGateway(ctx, p)
	}
	return errs
}

// together selects a pending booking and the appointments of its series that end
// at the same moment.
func together(db *gorm.DB, b *models.Booking) *gorm.DB {
	return db.Where("(id = ? OR (series_id = ? AND expires_at = ?)) AND status = ?", b.ID, b.SeriesID, b.ExpiresAt, models.BookingStatusPending).Order("id")
}

// expire ends one hold, with what belongs to it, and returns payments the
// gateway should close.
func (s *Service) expire(ctx context.Context, b *models.Booking, gatewayAnswers *bool) ([]*models.Payment, error) {
	var held []models.Booking
	if err := together(s.db.WithContext(ctx).Preload("Payment"), b).Find(&held).Error; err != nil {
		return nil, err
	}
	for i := range held {
		p := held[i].Payment
		if !*gatewayAnswers || p == nil || !p.Open() || p.Status == models.PaymentStatusCreated {
			continue
		}
		checkCtx, cancel := context.WithTimeout(ctx, expiryCheckTimeout)
		_, err := s.payments.Sync(checkCtx, p.OrderID)
		*gatewayAnswers = checkCtx.Err() == nil
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "check payment before expiring failed", "booking_id", held[i].ID, "error", err)
		}
	}
	var payments []*models.Payment
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []*models.Booking
		// A payment found above has confirmed its booking and extended the others.
		if err := together(tx.Clauses(clause.Locking{Strength: "UPDATE"}), b).Where("expires_at <= ?", s.now()).Find(&rows).Error; err != nil || len(rows) == 0 {
			return err
		}
		var ids []uint
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if err := tx.Model(&models.Booking{}).Where("id IN ?", ids).Update("status", models.BookingStatusExpired).Error; err != nil {
			return err
		}
		for i := range held {
			if slices.Contains(ids, held[i].ID) {
				payments = append(payments, held[i].Payment)
			}
		}
		if b.IsOffer {
			return endWaiting(tx, b.ID, models.WaitlistMissed)
		}
		return s.outbox.BookingExpired(tx, rows[0].ID, rows[1:])
	})
	if err != nil {
		return nil, err
	}
	if len(payments) > 0 {
		s.timeFreed(ctx, b.ProviderID)
	}
	return payments, nil
}

// Housekeep completes appointments nobody closed and drops old idempotency
// keys.
func (s *Service) Housekeep(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	now := s.now()
	return errors.Join(
		db.Transaction(func(tx *gorm.DB) error {
			var closed []models.Booking
			if err := tx.Model(&closed).Clauses(clause.Returning{Columns: []clause.Column{{Name: "id"}}}).
				Where("status = ? AND ends_at < ?", models.BookingStatusConfirmed, now.Add(-autoCompleteAfter)).
				Updates(map[string]any{"status": models.BookingStatusCompleted, "completed_at": now}).Error; err != nil {
				return fmt.Errorf("complete bookings: %w", err)
			}
			for _, b := range closed {
				if err := s.outbox.ReviewRequest(tx, b.ID); err != nil {
					return err
				}
			}
			return nil
		}),
		db.Delete(&models.IdempotencyKey{}, "created_at < ?", now.Add(-idempotencyKeyLife)).Error,
	)
}
