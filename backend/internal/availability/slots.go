package availability

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/ids"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

type TimeSlot = models.TimeSlot

var (
	ErrSlotPast       = apierr.New(409, "slot_in_past", "the requested time has already passed")
	ErrSlotTooSoon    = apierr.New(409, "slot_too_soon", "the provider needs more notice for a booking")
	ErrSlotTooFar     = apierr.New(409, "slot_too_far", "the requested date is too far ahead")
	ErrSlotNotOffered = apierr.New(409, "slot_not_offered", "the provider does not offer this time")
	ErrSlotTaken      = apierr.New(409, "slot_taken", "this time was just taken, please choose another")
	ErrStaffNotFound  = apierr.New(404, "staff_not_found", "this person does not take these appointments")
)

// Query is what somebody asks a calendar for.
type Query struct {
	// Minutes is the length of the appointment.
	Minutes int
	// ServiceID limits the search to people who do the service. Empty means
	// everybody.
	ServiceID string
	// StaffID asks for one person. Empty means anyone.
	StaffID string
	// Ignore are bookings that do not count as taken: the ones being moved.
	Ignore []uint
}

// longestHold is more than any booking keeps a person busy: bookings end on the
// day they start, plus a buffer of at most four hours. It lets the database skip
// everything that happened before, which for an old business is nearly all.
const longestHold = 36 * time.Hour

// busy is time that is taken, buffer included: [start, end).
type busy struct {
	StaffID      string
	StartsAt     time.Time
	BlockedUntil time.Time
}

// person is somebody's part of the calendar.
type person struct {
	staff      models.Staff
	schedules  []models.AvailabilitySchedule
	exceptions []models.AvailabilityException
	busy       []busy
}

// calendar is everything needed to compute a provider's slots for a range of
// dates.
type calendar struct {
	provider *models.ServiceProvider
	people   []person
	now      time.Time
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
func (p *person) windows(date time.Time) (open, blocked []window) {
	for _, s := range p.schedules {
		if w, ok := parseWindow(s.StartTime, s.EndTime); ok && s.IsAvailable && s.DayOfWeek == int(date.Weekday()) {
			open = append(open, w)
		}
	}
	day := date.Format(localtime.DateLayout)
	for _, e := range p.exceptions {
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

// grid lists the start minutes a person offers on a date, ignoring bookings and
// the clock. It depends only on settings, so a slot a customer has on screen
// does not shift when somebody else books.
func (p *person) grid(date time.Time, duration, buffer int) []int {
	if duration <= 0 {
		return nil
	}
	open, blocked := p.windows(date)
	seen := map[int]bool{}
	var starts []int
	for _, w := range open {
	candidates:
		for m := w.start; m+duration <= w.end; m += duration + buffer {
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

func (p *person) free(startsAt, blockedUntil time.Time) bool {
	for _, b := range p.busy {
		if startsAt.Before(b.BlockedUntil) && b.StartsAt.Before(blockedUntil) {
			return false
		}
	}
	return true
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

// slots lists the times of a date at which at least one person is free.
func (c *calendar) slots(date time.Time, duration int) []TimeSlot {
	open := map[int]bool{}
	for i := range c.people {
		p := &c.people[i]
		for _, m := range p.grid(date, duration, c.provider.BufferMinutes) {
			start := localtime.Instant(date, clockOf(m), c.provider.Timezone)
			if !open[m] && checkRules(c.provider, start, c.now) == nil && p.free(start, start.Add(time.Duration(duration+c.provider.BufferMinutes)*time.Minute)) {
				open[m] = true
			}
		}
	}
	starts := make([]int, 0, len(open))
	for m := range open {
		starts = append(starts, m)
	}
	sort.Ints(starts)
	out := make([]TimeSlot, 0, len(starts))
	for _, m := range starts {
		out = append(out, TimeSlot{Date: date.Format(localtime.DateLayout), StartTime: models.FormatClockHM(clockOf(m)), EndTime: models.FormatClockHM(clockOf(m + duration))})
	}
	return out
}

// team finds the people a query is about.
func team(db *gorm.DB, providerID string, q Query) ([]models.Staff, error) {
	find := db.Where("provider_id = ? AND is_active", providerID).Order("sort_order, created_at, id")
	if q.StaffID != "" {
		if !ids.Valid(q.StaffID) {
			return nil, ErrStaffNotFound
		}
		find = find.Where("id = ?", q.StaffID)
	}
	if q.ServiceID != "" {
		find = find.Where("id IN (?)", db.Session(&gorm.Session{NewDB: true}).Model(&models.StaffService{}).Select("staff_id").Where("service_id = ?", q.ServiceID))
	}
	var out []models.Staff
	if err := find.Find(&out).Error; err != nil {
		return nil, fmt.Errorf("load staff: %w", err)
	}
	if len(out) == 0 && q.StaffID != "" {
		return nil, ErrStaffNotFound
	}
	return out, nil
}

// load reads the calendar for [from, to].
func (s *Service) load(db *gorm.DB, p *models.ServiceProvider, q Query, from, to time.Time) (*calendar, error) {
	c := &calendar{provider: p, now: s.now()}
	people, err := team(db, p.ID, q)
	if err != nil || len(people) == 0 {
		return c, err
	}
	staffIDs := make([]string, 0, len(people))
	for _, m := range people {
		staffIDs = append(staffIDs, m.ID)
	}
	var schedules []models.AvailabilitySchedule
	if err := db.Where("staff_id IN ?", staffIDs).Find(&schedules).Error; err != nil {
		return nil, fmt.Errorf("load schedules: %w", err)
	}
	var exceptions []models.AvailabilityException
	if err := db.Where("provider_id = ? AND (staff_id IS NULL OR staff_id IN ?) AND date BETWEEN ? AND ?", p.ID, staffIDs, from.Format(localtime.DateLayout), to.Format(localtime.DateLayout)).
		Find(&exceptions).Error; err != nil {
		return nil, fmt.Errorf("load exceptions: %w", err)
	}
	dayStart := localtime.Instant(from, clockOf(0), p.Timezone)
	dayEnd := localtime.Instant(to, models.EndOfDayClock, p.Timezone)
	var taken []busy
	holding := db.Model(&models.Booking{})
	if len(q.Ignore) > 0 {
		holding = holding.Where("id NOT IN ?", q.Ignore)
	}
	if err := holding.Select("staff_id, starts_at, blocked_until").
		Where("staff_id IN ? AND status IN ?", staffIDs, models.SlotHoldingStatuses).
		Where("starts_at < ? AND blocked_until > ?", dayEnd.Add(time.Duration(p.BufferMinutes)*time.Minute), dayStart).
		Where("starts_at > ?", dayStart.Add(-longestHold)).
		Scan(&taken).Error; err != nil {
		return nil, fmt.Errorf("load bookings: %w", err)
	}
	for _, m := range people {
		one := person{staff: m}
		for _, r := range schedules {
			if r.StaffID == m.ID {
				one.schedules = append(one.schedules, r)
			}
		}
		for _, r := range exceptions {
			if r.StaffID == nil || *r.StaffID == m.ID {
				one.exceptions = append(one.exceptions, r)
			}
		}
		for _, r := range taken {
			if r.StaffID == m.ID {
				one.busy = append(one.busy, r)
			}
		}
		c.people = append(c.people, one)
	}
	return c, nil
}

// Slots lists the bookable slots of one date.
func (s *Service) Slots(ctx context.Context, p *models.ServiceProvider, q Query, date time.Time) ([]TimeSlot, error) {
	return s.SlotsIn(s.db.WithContext(ctx), p, q, date)
}

// SlotsIn is Slots as part of a transaction.
func (s *Service) SlotsIn(tx *gorm.DB, p *models.ServiceProvider, q Query, date time.Time) ([]TimeSlot, error) {
	c, err := s.load(tx, p, q, date, date)
	if err != nil {
		return nil, err
	}
	return c.slots(date, q.Minutes), nil
}

// DaySummary tells a calendar how many slots a date still has.
type DaySummary struct {
	Date      string `json:"date"`
	FreeSlots int    `json:"free_slots"`
}

// Days summarises every date in [from, to].
func (s *Service) Days(ctx context.Context, p *models.ServiceProvider, q Query, from, to time.Time) ([]DaySummary, error) {
	c, err := s.load(s.db.WithContext(ctx), p, q, from, to)
	if err != nil {
		return nil, err
	}
	out := []DaySummary{}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		out = append(out, DaySummary{Date: d.Format(localtime.DateLayout), FreeSlots: len(c.slots(d, q.Minutes))})
	}
	return out, nil
}

// fewestFirst orders people by their appointments in the calendar, so "anyone"
// spreads the work.
func (c *calendar) fewestFirst() {
	slices.SortStableFunc(c.people, func(a, b person) int { return cmp.Compare(len(a.busy), len(b.busy)) })
}

// Choose finds who takes an appointment at a time a customer asked for: the
// time has to be offered by the opening hours and the provider's rules, and be
// free. tx is the transaction that writes the booking and must hold the lock of
// payment.LockProvider, or two customers could be given the same person.
func (s *Service) Choose(tx *gorm.DB, p *models.ServiceProvider, q Query, date, start time.Time) (*models.Staff, error) {
	startsAt := localtime.Instant(date, start, p.Timezone)
	if err := checkRules(p, startsAt, s.now()); err != nil {
		return nil, err
	}
	c, err := s.load(tx, p, q, date, date)
	if err != nil {
		return nil, err
	}
	c.fewestFirst()
	want, offered := start.Hour()*60+start.Minute(), false
	for i := range c.people {
		one := &c.people[i]
		if !slices.Contains(one.grid(date, q.Minutes, p.BufferMinutes), want) {
			continue
		}
		offered = true
		if one.free(startsAt, startsAt.Add(time.Duration(q.Minutes+p.BufferMinutes)*time.Minute)) {
			return &one.staff, nil
		}
	}
	if offered {
		return nil, ErrSlotTaken
	}
	return nil, ErrSlotNotOffered
}

// ChooseAnyTime finds somebody who is free at a time the provider picked.
// Opening hours, notice and the advance limit do not apply. The lock is the
// same as for Choose.
func (s *Service) ChooseAnyTime(tx *gorm.DB, p *models.ServiceProvider, q Query, date, start time.Time) (*models.Staff, error) {
	c, err := s.load(tx, p, q, date, date)
	if err != nil {
		return nil, err
	}
	if len(c.people) == 0 {
		return nil, ErrStaffNotFound
	}
	c.fewestFirst()
	startsAt := localtime.Instant(date, start, p.Timezone)
	for i := range c.people {
		if c.people[i].free(startsAt, startsAt.Add(time.Duration(q.Minutes+p.BufferMinutes)*time.Minute)) {
			return &c.people[i].staff, nil
		}
	}
	return nil, ErrSlotTaken
}
