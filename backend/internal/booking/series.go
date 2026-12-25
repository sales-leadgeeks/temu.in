package booking

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

var (
	ErrSeriesNotAllowed = apierr.New(http.StatusConflict, "series_not_allowed", "this provider does not take repeating bookings")
	ErrSeriesDates      = apierr.New(http.StatusBadRequest, "invalid_series", "repeat an appointment one to eleven times, every one or two weeks")
	// ErrSeriesConflict lists the dates that do not work in its details.
	ErrSeriesConflict = apierr.New(http.StatusConflict, "series_conflict", "some of the dates are not free")
)

// maxOccurrences bounds a series, the first appointment included.
const maxOccurrences = 12

// Repeat are the later appointments of a series: the same weekday and time, one
// or two weeks apart. Dates with a conflict may be left out.
type Repeat struct {
	EveryWeeks int
	Dates      []time.Time
}

// Conflict says why one date of a series does not work.
type Conflict struct {
	Date string `json:"date"`
	Code string `json:"code"`
}

func seriesConflict(all []Conflict) error { return ErrSeriesConflict.WithDetails(all) }

func (r *Repeat) valid(first time.Time) bool {
	if (r.EveryWeeks != 1 && r.EveryWeeks != 2) || len(r.Dates) == 0 {
		return false
	}
	step := time.Duration(r.EveryWeeks) * 7 * 24 * time.Hour
	previous := first
	for _, d := range r.Dates {
		if !d.After(previous) || d.Sub(first)%step != 0 || d.Sub(first)/step >= maxOccurrences {
			return false
		}
		previous = d
	}
	return true
}

// startSeries connects a booking that is about to be saved to a new series.
func startSeries(tx *gorm.DB, b *models.Booking, p *models.ServiceProvider, r *Repeat) error {
	if !p.AllowSeries {
		return ErrSeriesNotAllowed
	}
	if !r.valid(b.BookingDate) {
		return ErrSeriesDates
	}
	series := models.BookingSeries{EveryWeeks: r.EveryWeeks}
	if err := tx.Create(&series).Error; err != nil {
		return fmt.Errorf("save series: %w", err)
	}
	b.SeriesID = &series.ID
	return nil
}

// forSeries looks for somebody to take a later appointment: preferably the
// person of the first one.
func (s *Service) forSeries(tx *gorm.DB, p *models.ServiceProvider, q availability.Query, first string, date, start time.Time) (*models.Staff, error) {
	if q.StaffID != "" || first == "" {
		return s.availability.Choose(tx, p, q, date, start)
	}
	same := q
	same.StaffID = first
	if person, err := s.availability.Choose(tx, p, same, date, start); err == nil {
		return person, nil
	}
	return s.availability.Choose(tx, p, q, date, start)
}

// repeat books the later appointments of a series. They are held as long as the
// first one; paying that one gives them their own deadline.
func (s *Service) repeat(tx *gorm.DB, first *models.Booking, p *models.ServiceProvider, service *models.Service, in CreateInput) error {
	if in.Repeat == nil {
		return nil
	}
	q := availability.Query{Minutes: service.Duration, ServiceID: service.ID, StaffID: in.StaffID}
	var conflicts []Conflict
	for _, date := range in.Repeat.Dates {
		person, err := s.forSeries(tx, p, q, first.StaffID, date, in.Start)
		var known *apierr.Error
		if errors.As(err, &known) {
			conflicts = append(conflicts, Conflict{Date: date.Format(localtime.DateLayout), Code: known.Code})
			continue
		}
		if err != nil {
			return err
		}
		b := newBooking(first.User, p, service, person)
		b.CustomerName, b.CustomerPhone, b.CustomerNotes, b.SeriesID = first.CustomerName, first.CustomerPhone, first.CustomerNotes, first.SeriesID
		b.Status, b.PaymentStatus, b.ExpiresAt = first.Status, first.PaymentStatus, first.ExpiresAt
		setTimes(b, p, date, in.Start, in.End)
		if b.Price > 0 && b.Status == models.BookingStatusConfirmed {
			// A promo code made the first one free. The others still cost money.
			b.Status, b.PaymentStatus, b.ExpiresAt = models.BookingStatusPending, models.BookingPaymentUnpaid, new(b.PaymentDue())
		}
		if err := tx.Omit(clause.Associations).Create(b).Error; err != nil {
			return fmt.Errorf("save appointment of a series: %w", err)
		}
	}
	if len(conflicts) > 0 {
		return seriesConflict(conflicts)
	}
	return nil
}

// Occurrence is one possible date of a series.
type Occurrence struct {
	models.TimeSlot
	// Code says why the date does not work; empty when it does.
	Code      string
	StaffName string
}

// PreviewSeries checks every date of a series without booking anything.
func (s *Service) PreviewSeries(ctx context.Context, in CreateInput, everyWeeks, count int) ([]Occurrence, error) {
	db := s.db.WithContext(ctx)
	var p models.ServiceProvider
	err := db.First(&p, "id = ?", in.ProviderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !p.Bookable()) {
		return nil, ErrProviderUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("load provider: %w", err)
	}
	if !p.AllowSeries {
		return nil, ErrSeriesNotAllowed
	}
	if (everyWeeks != 1 && everyWeeks != 2) || count < 2 || count > maxOccurrences {
		return nil, ErrSeriesDates
	}
	var service models.Service
	err = db.First(&service, "id = ? AND provider_id = ? AND is_active", in.ServiceID, in.ProviderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrServiceUnavailable
	}
	if err != nil {
		return nil, fmt.Errorf("load service: %w", err)
	}
	if !in.Start.Add(time.Duration(service.Duration) * time.Minute).Equal(in.End) {
		return nil, ErrSlotLength
	}
	q, first := availability.Query{Minutes: service.Duration, ServiceID: service.ID, StaffID: in.StaffID}, ""
	out := make([]Occurrence, 0, count)
	for i := range count {
		date := in.Date.AddDate(0, 0, 7*everyWeeks*i)
		o := Occurrence{TimeSlot: models.TimeSlot{Date: date.Format(localtime.DateLayout), StartTime: models.FormatClockHM(in.Start), EndTime: models.FormatClockHM(in.End)}}
		person, err := s.forSeries(db, &p, q, first, date, in.Start)
		var known *apierr.Error
		switch {
		case errors.As(err, &known):
			o.Code = known.Code
		case err != nil:
			return nil, err
		default:
			o.StaffName = person.Name
			if i == 0 {
				first = person.ID
			}
		}
		out = append(out, o)
	}
	return out, nil
}

// SeriesOf lists every appointment of the series a customer's booking belongs
// to, that booking included.
func (s *Service) SeriesOf(ctx context.Context, id, userID uint) ([]models.Booking, error) {
	b, err := s.GetForCustomer(ctx, id, userID)
	if err != nil {
		return nil, err
	}
	if b.SeriesID == nil {
		return []models.Booking{*b}, nil
	}
	all, _, err := list(s.db.WithContext(ctx).Model(&models.Booking{}).Where("series_id = ?", *b.SeriesID), "starts_at, id", 1, maxOccurrences)
	return all, err
}

// lockWithFollowing locks a booking and, on request, every active later one of
// its series. The booking itself comes first. Rows are locked in the order of
// their IDs, so two such changes cannot block each other.
func lockWithFollowing(tx *gorm.DB, id uint, following bool) ([]*models.Booking, error) {
	if !following {
		b, err := lockBooking(tx, "id = ?", id)
		return []*models.Booking{b}, err
	}
	var rows []*models.Booking
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? OR (series_id = (SELECT series_id FROM bookings WHERE id = ?) AND starts_at > (SELECT starts_at FROM bookings WHERE id = ?) AND status IN ? AND NOT is_offer)",
			id, id, id, []string{models.BookingStatusPending, models.BookingStatusConfirmed}).
		Order("id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("lock series: %w", err)
	}
	for i, b := range rows {
		if b.ID == id {
			return append([]*models.Booking{b}, append(rows[:i:i], rows[i+1:]...)...), nil
		}
	}
	return nil, ErrNotFound
}

func datesOf(bookings []*models.Booking) []time.Time {
	var out []time.Time
	for _, b := range bookings {
		out = append(out, b.BookingDate)
	}
	return out
}

// WhereTo describes the times a booking can move to: the same length with the
// same person. The booking itself does not stand in the way, and neither does
// what moves with it.
func (s *Service) WhereTo(ctx context.Context, id, userID uint, following bool) (*models.ServiceProvider, availability.Query, error) {
	db := s.db.WithContext(ctx)
	var q availability.Query
	b, err := s.GetForCustomer(ctx, id, userID)
	if err != nil {
		return nil, q, err
	}
	p := &b.ServiceProvider
	if !p.Bookable() {
		return nil, q, ErrProviderUnavailable
	}
	q = availability.Query{Minutes: int(b.EndsAt.Sub(b.StartsAt) / time.Minute), StaffID: b.StaffID, Ignore: []uint{b.ID}}
	if following && b.SeriesID != nil {
		var later []uint
		if err := db.Model(&models.Booking{}).Where("series_id = ? AND starts_at > ? AND status IN ?", *b.SeriesID, b.StartsAt, models.SlotHoldingStatuses).Pluck("id", &later).Error; err != nil {
			return nil, q, fmt.Errorf("find series: %w", err)
		}
		q.Ignore = append(q.Ignore, later...)
	}
	var here int64
	if err := db.Model(&models.Staff{}).Where("id = ? AND is_active", b.StaffID).Count(&here).Error; err != nil {
		return nil, q, fmt.Errorf("find person: %w", err)
	}
	if here == 0 {
		q, err = anyoneElse(db, b, q)
	}
	return p, q, err
}
