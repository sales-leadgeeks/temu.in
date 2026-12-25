package booking

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
)

var (
	ErrWaitlistNotNeeded = apierr.New(http.StatusConflict, "waitlist_not_needed", "there are free times on this day, choose one of them")
	ErrAlreadyWaiting    = apierr.New(http.StatusConflict, "already_waiting", "you are already on the waitlist for this service and day")
	ErrTooManyWaiting    = apierr.New(http.StatusConflict, "too_many_waiting", "leave one of your other waitlists first")
	ErrWaitlistNotFound  = apierr.New(http.StatusNotFound, "waitlist_not_found", "this waitlist entry does not exist")
	ErrWaitlistDate      = apierr.New(http.StatusBadRequest, "date_out_of_range", "choose a day on which the provider takes bookings")
	ErrNotAnOffer        = apierr.New(http.StatusConflict, "offer_not_open", "this offer has ended")
)

const (
	maxWaiting = 5
	// offersPerRun bounds how many entries of one provider are looked at at once.
	offersPerRun = 50
	// Nobody has to answer an offer in the middle of the night: one made between
	// nightStart and nightEnd (provider's clock) stays open until nightEnd.
	nightStart, nightEnd = 21, 8
	// freedTimeout bounds offering a freed time while a request waits for it. The
	// periodic job catches up.
	freedTimeout = 5 * time.Second
)

type WaitInput struct {
	UserID     uint
	ProviderID string
	ServiceID  string
	StaffID    string
	Date       time.Time
	From, To   time.Time
}

// firstMatch finds the earliest free time of the day a customer waits for.
func (s *Service) firstMatch(tx *gorm.DB, p *models.ServiceProvider, e *models.WaitlistEntry, minutes int) (*availability.TimeSlot, error) {
	q := availability.Query{Minutes: minutes, ServiceID: e.ServiceID}
	if e.StaffID != nil {
		q.StaffID = *e.StaffID
	}
	slots, err := s.availability.SlotsIn(tx, p, q, e.Date)
	if err != nil {
		return nil, err
	}
	from, to := models.FormatClockHM(e.FromTime), models.FormatClockHM(e.ToTime)
	for i := range slots { // "HH:MM" compares like the time it is
		if slots[i].StartTime >= from && slots[i].EndTime <= to {
			return &slots[i], nil
		}
	}
	return nil, nil
}

// JoinWaitlist puts a customer on the list for a day without a suitable time.
func (s *Service) JoinWaitlist(ctx context.Context, in WaitInput) (*models.WaitlistEntry, error) {
	entry := &models.WaitlistEntry{UserID: in.UserID, ProviderID: in.ProviderID, ServiceID: in.ServiceID, Date: in.Date, FromTime: in.From, ToTime: in.To, Status: models.WaitlistWaiting}
	if in.StaffID != "" {
		entry.StaffID = &in.StaffID
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&user, in.UserID).Error; err != nil {
			return fmt.Errorf("load customer: %w", err)
		}
		if !user.IsVerified {
			return ErrEmailNotVerified
		}
		// A time that becomes free while somebody joins is not lost: whoever comes
		// second sees what the first one did.
		p, err := payment.LockProvider(tx, in.ProviderID)
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !p.Bookable()) {
			return ErrProviderUnavailable
		}
		if err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		var service models.Service
		err = tx.First(&service, "id = ? AND provider_id = ? AND is_active", in.ServiceID, in.ProviderID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrServiceUnavailable
		}
		if err != nil {
			return fmt.Errorf("load service: %w", err)
		}
		today := localtime.Date(s.now(), p.Timezone)
		if in.Date.Before(today) || in.Date.After(today.AddDate(0, 0, p.MaxAdvanceDays)) {
			return ErrWaitlistDate
		}
		slot, err := s.firstMatch(tx, p, entry, service.Duration)
		if err != nil {
			return err
		}
		if slot != nil {
			return ErrWaitlistNotNeeded
		}
		var active int64
		if err := tx.Model(&models.WaitlistEntry{}).Where("user_id = ? AND status IN ?", in.UserID, activeWaiting).Count(&active).Error; err != nil {
			return fmt.Errorf("count waitlists: %w", err)
		}
		if active >= maxWaiting {
			return ErrTooManyWaiting
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Omit(clause.Associations).Create(entry)
		if res.Error != nil {
			return fmt.Errorf("join waitlist: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return ErrAlreadyWaiting
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.waitlistEntry(ctx, entry.ID, in.UserID)
}

var activeWaiting = []string{models.WaitlistWaiting, models.WaitlistOffered}

func waitlistQuery(db *gorm.DB) *gorm.DB {
	return db.Preload("ServiceProvider", models.WithDeleted).Preload("Service", models.WithDeleted).Preload("Staff", models.WithDeleted)
}

func (s *Service) waitlistEntry(ctx context.Context, id, userID uint) (*models.WaitlistEntry, error) {
	var e models.WaitlistEntry
	err := waitlistQuery(s.db.WithContext(ctx)).First(&e, "id = ? AND user_id = ?", id, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrWaitlistNotFound
	}
	return &e, err
}

// Waitlist lists what a customer waits for, and what became of it.
func (s *Service) Waitlist(ctx context.Context, userID uint, page, limit int) ([]models.WaitlistEntry, int64, error) {
	return waitlistPage(s.db.WithContext(ctx).Model(&models.WaitlistEntry{}).Where("user_id = ?", userID), "status NOT IN ('waiting', 'offered'), date DESC, id DESC", page, limit)
}

// ProviderWaitlist lists who waits for a business, in the order they are served.
func (s *Service) ProviderWaitlist(ctx context.Context, providerID string, page, limit int) ([]models.WaitlistEntry, int64, error) {
	return waitlistPage(s.db.WithContext(ctx).Model(&models.WaitlistEntry{}).Preload("User").Where("provider_id = ? AND status IN ?", providerID, activeWaiting), "date, created_at, id", page, limit)
}

func waitlistPage(q *gorm.DB, order string, page, limit int) ([]models.WaitlistEntry, int64, error) {
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count waitlist: %w", err)
	}
	var out []models.WaitlistEntry
	if err := waitlistQuery(q).Order(order).Offset((page - 1) * limit).Limit(limit).Find(&out).Error; err != nil {
		return nil, 0, fmt.Errorf("list waitlist: %w", err)
	}
	return out, total, nil
}

// LeaveWaitlist takes a customer off the list. An open offer is declined and
// goes to the next one.
func (s *Service) LeaveWaitlist(ctx context.Context, id, userID uint) error {
	e, err := s.waitlistEntry(ctx, id, userID)
	if err != nil {
		return err
	}
	if e.Status == models.WaitlistOffered {
		return s.Cancel(ctx, *e.BookingID, models.CancelledByCustomer, "")
	}
	res := s.db.WithContext(ctx).Model(&models.WaitlistEntry{}).Where("id = ? AND status = ?", id, models.WaitlistWaiting).Update("status", models.WaitlistLeft)
	if res.Error != nil {
		return fmt.Errorf("leave waitlist: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrWaitlistNotFound
	}
	return nil
}

// offerEnds decides how long a customer has to answer.
func offerEnds(now, startsAt time.Time, hold time.Duration, zone string) time.Time {
	end := now.Add(hold)
	local := now.In(localtime.Location(zone))
	morning := time.Date(local.Year(), local.Month(), local.Day(), nightEnd, 0, 0, 0, local.Location())
	if local.Hour() >= nightStart {
		morning = morning.AddDate(0, 0, 1)
	}
	if (local.Hour() >= nightStart || local.Hour() < nightEnd) && morning.After(end) {
		end = morning
	}
	if end.After(startsAt) {
		end = startsAt
	}
	return end.Truncate(time.Second)
}

// OfferFreeTimes gives free times to the people waiting for them, first come,
// first served. The job runs it for everybody; changes that free a time run it
// at once for one business.
func (s *Service) OfferFreeTimes(ctx context.Context) error {
	db := s.db.WithContext(ctx)
	// The day is over everywhere in Indonesia.
	if err := db.Model(&models.WaitlistEntry{}).Where("status = ? AND date < ?", models.WaitlistWaiting, localtime.Date(s.now(), localtime.Jakarta)).
		Update("status", models.WaitlistEnded).Error; err != nil {
		return fmt.Errorf("end old waitlist entries: %w", err)
	}
	var providers []string
	if err := db.Model(&models.WaitlistEntry{}).Distinct("provider_id").Where("status = ?", models.WaitlistWaiting).Limit(500).Pluck("provider_id", &providers).Error; err != nil {
		return fmt.Errorf("find waitlists: %w", err)
	}
	var errs error
	for _, id := range providers {
		if ctx.Err() != nil {
			return errors.Join(errs, ctx.Err())
		}
		errs = errors.Join(errs, s.offerFor(ctx, id))
	}
	return errs
}

// timeFreed offers a time that has just become free. It never fails the change
// that freed it.
func (s *Service) timeFreed(ctx context.Context, providerID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), freedTimeout)
	defer cancel()
	if err := s.offerFor(ctx, providerID); err != nil {
		slog.WarnContext(ctx, "offer a freed time failed, the job tries again", "provider_id", providerID, "error", err)
	}
}

func (s *Service) offerFor(ctx context.Context, providerID string) error {
	var waiting []models.WaitlistEntry
	if err := s.db.WithContext(ctx).Where("provider_id = ? AND status = ?", providerID, models.WaitlistWaiting).Order("created_at, id").Limit(offersPerRun).Find(&waiting).Error; err != nil {
		return fmt.Errorf("read waitlist: %w", err)
	}
	var errs error
	for i := range waiting {
		if err := s.offer(ctx, &waiting[i]); err != nil {
			errs = errors.Join(errs, fmt.Errorf("waitlist entry %d: %w", waiting[i].ID, err))
		}
	}
	return errs
}

// offer holds the first suitable time for one waiting customer, if there is one.
func (s *Service) offer(ctx context.Context, peek *models.WaitlistEntry) error {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&user, peek.UserID).Error; err != nil {
			return fmt.Errorf("load customer: %w", err)
		}
		p, err := payment.LockProvider(tx, peek.ProviderID)
		if err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		var e models.WaitlistEntry
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&e, "id = ? AND status = ?", peek.ID, models.WaitlistWaiting).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil // served or gone in the meantime
		}
		if err != nil {
			return err
		}
		if !p.Bookable() || user.SuspendedAt != nil {
			return nil
		}
		var service models.Service
		err = tx.First(&service, "id = ? AND is_active", e.ServiceID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("load service: %w", err)
		}
		slot, err := s.firstMatch(tx, p, &e, service.Duration)
		if errors.Is(err, availability.ErrStaffNotFound) || (err == nil && slot == nil) {
			return nil
		}
		if err != nil {
			return err
		}
		start, err := models.ParseClock(slot.StartTime)
		if err != nil {
			return err
		}
		q := availability.Query{Minutes: service.Duration, ServiceID: service.ID}
		if e.StaffID != nil {
			q.StaffID = *e.StaffID
		}
		person, err := s.availability.Choose(tx, p, q, e.Date, start)
		if errors.Is(err, availability.ErrSlotTaken) || errors.Is(err, availability.ErrSlotTooSoon) {
			return nil
		}
		if err != nil {
			return err
		}
		b := newBooking(&user, p, &service, person)
		b.CustomerName, b.CustomerPhone = user.Name, user.Phone
		setTimes(b, p, e.Date, start, start.Add(time.Duration(service.Duration)*time.Minute))
		b.Status, b.PaymentStatus, b.IsOffer = models.BookingStatusPending, models.BookingPaymentUnpaid, true
		b.ExpiresAt = new(offerEnds(s.now(), b.StartsAt, s.hold, p.Timezone))
		if err := tx.Omit(clause.Associations).Create(b).Error; err != nil {
			return fmt.Errorf("hold the time: %w", err)
		}
		if err := tx.Model(&e).Updates(map[string]any{"status": models.WaitlistOffered, "booking_id": b.ID}).Error; err != nil {
			return err
		}
		return s.outbox.WaitlistOffer(tx, b.ID)
	})
	if database.IsOverlap(err) {
		return nil // taken in the last moment
	}
	return err
}

// Claim accepts an offer. A free appointment is confirmed at once; otherwise the
// customer gets a full hold to pay.
func (s *Service) Claim(ctx context.Context, id, userID uint) (*models.Booking, error) {
	var p *models.Payment
	var b *models.Booking
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if b, err = lockBooking(tx, "id = ? AND user_id = ?", id, userID); err != nil {
			return err
		}
		if !b.IsOffer || b.Status != models.BookingStatusPending || !b.ExpiresAt.After(s.now()) {
			return ErrNotAnOffer
		}
		if err := endWaiting(tx, id, models.WaitlistAccepted); err != nil {
			return err
		}
		if b.Price == 0 {
			if err := tx.Model(&models.Booking{}).Where("id = ?", id).Updates(map[string]any{"is_offer": false, "status": models.BookingStatusConfirmed,
				"payment_status": models.BookingPaymentNotRequired, "expires_at": nil}).Error; err != nil {
				return fmt.Errorf("accept offer: %w", err)
			}
			return s.outbox.BookingConfirmed(tx, id)
		}
		b.IsOffer, b.ExpiresAt = false, new(s.now().Add(s.hold).Truncate(time.Second))
		if err := tx.Model(b).Select("is_offer", "expires_at").Updates(b).Error; err != nil {
			return fmt.Errorf("accept offer: %w", err)
		}
		p, err = s.payments.Create(tx, b)
		return err
	})
	if err != nil {
		return nil, err
	}
	if p != nil {
		if b, err = s.GetForCustomer(ctx, id, userID); err != nil {
			return nil, err
		}
		// The time is theirs either way; without a page they can try again.
		if err := s.payments.Open(ctx, p, b); err != nil {
			return nil, err
		}
	}
	return s.GetForCustomer(ctx, id, userID)
}

// endWaiting closes the waitlist entry behind an offer.
func endWaiting(tx *gorm.DB, bookingID uint, status string) error {
	if err := tx.Model(&models.WaitlistEntry{}).Where("booking_id = ? AND status = ?", bookingID, models.WaitlistOffered).Update("status", status).Error; err != nil {
		return fmt.Errorf("close waitlist entry: %w", err)
	}
	return nil
}
