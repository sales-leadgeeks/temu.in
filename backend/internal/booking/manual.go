package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
)

// Manual bookings are appointments a provider enters for walk-ins and phone
// calls. They are paid outside Temu.in. The provider knows its own calendar, so
// opening hours and notice do not apply; only other bookings do.
type ManualInput struct {
	ProviderID    string
	ServiceID     string
	CustomerName  string
	CustomerPhone string
	Notes         string
	Date, Start   time.Time
	// Minutes and Price default to the service's.
	Minutes int
	Price   *int64
}

const maxManualAdvance = 365 // days

// place checks and stores the time of a manual booking under the provider's
// lock.
func (s *Service) place(tx *gorm.DB, b *models.Booking, p *models.ServiceProvider, date, start time.Time, length time.Duration) error {
	today := localtime.Date(s.now(), p.Timezone)
	if date.Before(today) || date.After(today.AddDate(0, 0, maxManualAdvance)) {
		return ErrPastDay
	}
	end := start.Add(length)
	if end.After(models.EndOfDayClock) {
		return ErrSlotLength
	}
	setTimes(b, p, date, start, end)
	taken, err := overlaps(tx, b)
	if err != nil {
		return fmt.Errorf("check overlap: %w", err)
	}
	if taken {
		return ErrSlotTaken
	}
	return nil
}

func (s *Service) CreateManual(ctx context.Context, in ManualInput) (*models.Booking, error) {
	var b *models.Booking
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := payment.LockProvider(tx, in.ProviderID)
		if err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		var service models.Service
		err = tx.First(&service, "id = ? AND provider_id = ?", in.ServiceID, in.ProviderID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrServiceUnavailable
		}
		if err != nil {
			return fmt.Errorf("load service: %w", err)
		}
		minutes, price := in.Minutes, service.Price
		if minutes == 0 {
			minutes = service.Duration
		}
		if in.Price != nil {
			price = *in.Price
		}
		b = &models.Booking{ProviderID: p.ID, ServiceID: &service.ID, ServiceName: service.Name, Price: price, CancellationCutoffHours: p.CancellationCutoffHours,
			CustomerName: in.CustomerName, CustomerPhone: in.CustomerPhone, CustomerNotes: in.Notes,
			Source: models.BookingSourceManual, Status: models.BookingStatusConfirmed, PaymentStatus: models.BookingPaymentNotRequired}
		if err := s.place(tx, b, p, in.Date, in.Start, time.Duration(minutes)*time.Minute); err != nil {
			return err
		}
		return tx.Omit(clause.Associations).Create(b).Error
	})
	if payment.IsOverlap(err) {
		return nil, ErrSlotTaken
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, b.ID)
}

// MoveManual gives a manual booking a new time. Online bookings are moved by
// their customers.
func (s *Service) MoveManual(ctx context.Context, id uint, date, start time.Time) (*models.Booking, error) {
	b, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, err := payment.LockProvider(tx, b.ProviderID)
		if err != nil {
			return fmt.Errorf("lock provider: %w", err)
		}
		b, err := lockBooking(tx, "id = ?", id)
		if err != nil {
			return err
		}
		if b.Source != models.BookingSourceManual || b.Status != models.BookingStatusConfirmed {
			return ErrNotReschedulable
		}
		if err := s.place(tx, b, p, date, start, b.EndsAt.Sub(b.StartsAt)); err != nil {
			return err
		}
		return tx.Model(b).Select("booking_date", "start_time", "end_time", "starts_at", "ends_at", "blocked_until").Updates(b).Error
	})
	if payment.IsOverlap(err) {
		return nil, ErrSlotTaken
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}
