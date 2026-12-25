package booking

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/database"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
)

// Manual bookings are appointments a provider enters for walk-ins and phone
// calls. They are paid outside Temu.in. The provider knows its own calendar, so
// opening hours and notice do not apply; only other bookings do.
type ManualInput struct {
	ProviderID string
	ServiceID  string
	// StaffID is empty when anyone who is free can take it.
	StaffID       string
	CustomerName  string
	CustomerPhone string
	Notes         string
	Date, Start   time.Time
	// Minutes and Price default to the service's.
	Minutes int
	Price   *int64
}

const maxManualAdvance = 365 // days

// place gives a manual booking its time and its person, under the provider's
// lock.
func (s *Service) place(tx *gorm.DB, b *models.Booking, p *models.ServiceProvider, staffID string, date, start time.Time, length time.Duration) error {
	today := localtime.Date(s.now(), p.Timezone)
	if date.Before(today) || date.After(today.AddDate(0, 0, maxManualAdvance)) {
		return ErrPastDay
	}
	end := start.Add(length)
	if end.After(models.EndOfDayClock) {
		return ErrSlotLength
	}
	setTimes(b, p, date, start, end)
	q := availability.Query{Minutes: int(length / time.Minute), StaffID: staffID, Ignore: []uint{b.ID}}
	if b.ID == 0 {
		q.ServiceID = *b.ServiceID // a new appointment needs somebody who does the service
	}
	person, err := s.availability.ChooseAnyTime(tx, p, q, date, start)
	if b.ID != 0 && errors.Is(err, availability.ErrStaffNotFound) {
		if q, err = anyoneElse(tx, b, q); err == nil {
			person, err = s.availability.ChooseAnyTime(tx, p, q, date, start)
		}
	}
	if err != nil {
		return err
	}
	b.StaffID = person.ID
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
		if err := s.place(tx, b, p, in.StaffID, in.Date, in.Start, time.Duration(minutes)*time.Minute); err != nil {
			return err
		}
		return tx.Omit(clause.Associations).Create(b).Error
	})
	if database.IsOverlap(err) {
		return nil, ErrSlotTaken
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, b.ID)
}

// MoveManual gives a manual booking a new time with the same person, or with
// anyone who does the service when that person has left. Online bookings are moved by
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
		if err := s.place(tx, b, p, b.StaffID, date, start, b.EndsAt.Sub(b.StartsAt)); err != nil {
			return err
		}
		return tx.Model(b).Select("staff_id", "booking_date", "start_time", "end_time", "starts_at", "ends_at", "blocked_until").Updates(b).Error
	})
	if database.IsOverlap(err) {
		return nil, ErrSlotTaken
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Assign hands a confirmed booking to another person at the same time, for
// example when somebody is ill. The customer is told when names are shown.
func (s *Service) Assign(ctx context.Context, id uint, staffID string) (*models.Booking, error) {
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
		if b.Status != models.BookingStatusConfirmed {
			return ErrNotConfirmed
		}
		if b.StaffID == staffID {
			return nil
		}
		// The booking keeps the buffer it was made with.
		p.BufferMinutes = int(b.BlockedUntil.Sub(b.EndsAt) / time.Minute)
		person, err := s.availability.ChooseAnyTime(tx, p, availability.Query{Minutes: int(b.EndsAt.Sub(b.StartsAt) / time.Minute), StaffID: staffID, Ignore: []uint{b.ID}}, b.BookingDate, b.StartTime)
		if err != nil {
			return err
		}
		if err := tx.Model(&models.Booking{}).Where("id = ?", id).Update("staff_id", person.ID).Error; err != nil {
			return err
		}
		return s.outbox.BookingAssigned(tx, id)
	})
	if database.IsOverlap(err) {
		return nil, ErrSlotTaken
	}
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}
