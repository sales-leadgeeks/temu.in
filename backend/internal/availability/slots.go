package availability

import (
	"context"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

type TimeSlot = models.TimeSlot

var (
	ErrSlotPast       = apierr.New(409, "slot_in_past", "the requested time has already passed")
	ErrSlotTooSoon    = apierr.New(409, "slot_too_soon", "the provider needs more notice for a booking")
	ErrSlotTooFar     = apierr.New(409, "slot_too_far", "the requested date is too far ahead")
	ErrSlotNotOffered = apierr.New(409, "slot_not_offered", "the provider does not offer this time")
)

// busy is time that is taken, buffer included: [start, end).
type busy struct {
	StartsAt     time.Time
	BlockedUntil time.Time
}

// calendar is everything needed to compute a provider's slots for a range of
// dates.
type calendar struct {
	provider   *models.ServiceProvider
	schedules  []models.AvailabilitySchedule
	exceptions []models.AvailabilityException
	busy       []busy
	now        time.Time
}

// window is a span of a day in minutes since midnight; 1440 is end of day.
type window struct{ start, end int }

func minutesOf(clock string) (int, bool) {
	t, err := models.ParseClock(clock)
	if err != nil {
		return 0, false
	}
	if t.Equal(models.EndOfDayClock) {
		return 24 * 60, true
	}
	return t.Hour()*60 + t.Minute(), true
}

func parseWindow(start, end string) (window, bool) {
	s, okStart := minutesOf(start)
	e, okEnd := minutesOf(end)
	return window{s, e}, okStart && okEnd && s < e
}

func clockOf(minutes int) time.Time {
	return time.Date(0, 1, 1, 0, minutes, 0, 0, time.UTC)
}

// windows returns the open spans and the blocked spans of a date.
func (c *calendar) windows(date time.Time) (open, blocked []window) {
	for _, s := range c.schedules {
		if w, ok := parseWindow(s.StartTime, s.EndTime); ok && s.IsAvailable && s.DayOfWeek == int(date.Weekday()) {
			open = append(open, w)
		}
	}
	day := date.Format(localtime.DateLayout)
	for _, e := range c.exceptions {
		if e.Date.Format(localtime.DateLayout) != day {
			continue
		}
		w, timed := parseWindow(e.StartTime, e.EndTime)
		switch {
		case e.IsAvailable && timed:
			open = append(open, w)
		case !e.IsAvailable && timed:
			blocked = append(blocked, w)
		case !e.IsAvailable:
			blocked = append(blocked, window{0, 24 * 60})
		}
	}
	return open, merge(blocked)
}

// merge joins overlapping spans.
func merge(in []window) []window {
	sort.Slice(in, func(i, j int) bool { return in[i].start < in[j].start })
	out := in[:0]
	for _, w := range in {
		if n := len(out); n > 0 && w.start <= out[n-1].end {
			out[n-1].end = max(out[n-1].end, w.end)
			continue
		}
		out = append(out, w)
	}
	return out
}

// grid lists the start minutes offered on a date, ignoring bookings and the
// clock. It depends only on the provider's settings, so a slot a customer has
// on screen does not shift when somebody else books.
func (c *calendar) grid(date time.Time, duration int) []int {
	if duration <= 0 {
		return nil
	}
	open, blocked := c.windows(date)
	seen := map[int]bool{}
	var starts []int
	for _, w := range open {
	candidates:
		for m := w.start; m+duration <= w.end; m += duration + c.provider.BufferMinutes {
			for _, b := range blocked {
				if m < b.end && b.start < m+duration {
					continue candidates
				}
			}
			if !seen[m] {
				seen[m] = true
				starts = append(starts, m)
			}
		}
	}
	sort.Ints(starts)
	return starts
}

// checkRules applies the time limits every new or moved booking must respect.
func checkRules(p *models.ServiceProvider, startsAt, now time.Time) error {
	if !startsAt.After(now) {
		return ErrSlotPast
	}
	if startsAt.Before(now.Add(time.Duration(p.MinNoticeMinutes) * time.Minute)) {
		return ErrSlotTooSoon
	}
	last := localtime.Date(now, p.Timezone).AddDate(0, 0, p.MaxAdvanceDays)
	if localtime.Date(startsAt, p.Timezone).After(last) {
		return ErrSlotTooFar
	}
	return nil
}

func (c *calendar) free(startsAt, blockedUntil time.Time) bool {
	for _, b := range c.busy {
		if startsAt.Before(b.BlockedUntil) && b.StartsAt.Before(blockedUntil) {
			return false
		}
	}
	return true
}

// slots lists the bookable slots of a date.
func (c *calendar) slots(date time.Time, duration int) []TimeSlot {
	out := []TimeSlot{}
	for _, m := range c.grid(date, duration) {
		start := localtime.Instant(date, clockOf(m), c.provider.Timezone)
		if checkRules(c.provider, start, c.now) != nil {
			continue
		}
		if !c.free(start, start.Add(time.Duration(duration+c.provider.BufferMinutes)*time.Minute)) {
			continue
		}
		out = append(out, TimeSlot{Date: date.Format(localtime.DateLayout), StartTime: models.FormatClockHM(clockOf(m)), EndTime: models.FormatClockHM(clockOf(m + duration))})
	}
	return out
}

// load reads the calendar for [from, to].
func (s *Service) load(db *gorm.DB, p *models.ServiceProvider, from, to time.Time) (*calendar, error) {
	c := &calendar{provider: p, now: s.now()}
	if err := db.Where("provider_id = ?", p.ID).Find(&c.schedules).Error; err != nil {
		return nil, fmt.Errorf("load schedules: %w", err)
	}
	if err := db.Where("provider_id = ? AND date BETWEEN ? AND ?", p.ID, from.Format(localtime.DateLayout), to.Format(localtime.DateLayout)).Find(&c.exceptions).Error; err != nil {
		return nil, fmt.Errorf("load exceptions: %w", err)
	}
	dayStart := localtime.Instant(from, clockOf(0), p.Timezone)
	dayEnd := localtime.Instant(to, models.EndOfDayClock, p.Timezone)
	if err := db.Model(&models.Booking{}).Select("starts_at, blocked_until").
		Where("provider_id = ? AND status IN ?", p.ID, models.SlotHoldingStatuses).
		Where("starts_at < ? AND blocked_until > ?", dayEnd.Add(time.Duration(p.BufferMinutes)*time.Minute), dayStart).
		Scan(&c.busy).Error; err != nil {
		return nil, fmt.Errorf("load bookings: %w", err)
	}
	return c, nil
}

// Slots lists the bookable slots of one date.
func (s *Service) Slots(ctx context.Context, p *models.ServiceProvider, durationMinutes int, date time.Time) ([]TimeSlot, error) {
	c, err := s.load(s.db.WithContext(ctx), p, date, date)
	if err != nil {
		return nil, err
	}
	return c.slots(date, durationMinutes), nil
}

// DaySummary tells a calendar how many slots a date still has.
type DaySummary struct {
	Date      string `json:"date"`
	FreeSlots int    `json:"free_slots"`
}

// Days summarises every date in [from, to].
func (s *Service) Days(ctx context.Context, p *models.ServiceProvider, durationMinutes int, from, to time.Time) ([]DaySummary, error) {
	c, err := s.load(s.db.WithContext(ctx), p, from, to)
	if err != nil {
		return nil, err
	}
	out := []DaySummary{}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		out = append(out, DaySummary{Date: d.Format(localtime.DateLayout), FreeSlots: len(c.slots(d, durationMinutes))})
	}
	return out, nil
}

// CheckOffered verifies that a customer may ask for this time: the provider
// offers it and the notice and advance limits allow it. Whether it is still
// free is decided by the database when the booking is written. tx is the
// transaction that writes it.
func (s *Service) CheckOffered(tx *gorm.DB, p *models.ServiceProvider, durationMinutes int, date, start time.Time) error {
	if err := checkRules(p, localtime.Instant(date, start, p.Timezone), s.now()); err != nil {
		return err
	}
	c, err := s.load(tx, p, date, date)
	if err != nil {
		return err
	}
	want := start.Hour()*60 + start.Minute()
	for _, m := range c.grid(date, durationMinutes) {
		if m == want {
			return nil
		}
	}
	return ErrSlotNotOffered
}
