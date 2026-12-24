package availability

import (
	"errors"
	"slices"
	"testing"
	"time"

	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
)

func mustDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(localtime.DateLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func open(start, end string) models.AvailabilitySchedule {
	return models.AvailabilitySchedule{DayOfWeek: 1, StartTime: start, EndTime: end, IsAvailable: true}
}

// 2030-01-07 is a Monday; "now" is two days earlier unless a test says so.
func TestSlots(t *testing.T) {
	const day = "2030-01-07"
	date := mustDate(t, day)
	exception := func(start, end string, available bool) models.AvailabilityException {
		return models.AvailabilityException{Date: date, StartTime: start, EndTime: end, IsAvailable: available}
	}
	at := func(clock string) time.Time {
		c, err := models.ParseClock(clock)
		if err != nil {
			t.Fatal(err)
		}
		return localtime.Instant(date, c, localtime.Jakarta)
	}
	tests := []struct {
		name       string
		schedules  []models.AvailabilitySchedule
		exceptions []models.AvailabilityException
		busy       []busy
		buffer     int
		notice     int
		now        time.Time
		duration   int
		want       []string
	}{
		{name: "steps by duration", schedules: []models.AvailabilitySchedule{open("09:00", "12:00")}, duration: 60, want: []string{"09:00-10:00", "10:00-11:00", "11:00-12:00"}},
		{name: "database clock with seconds", schedules: []models.AvailabilitySchedule{open("09:00:00", "10:00:00")}, duration: 30, want: []string{"09:00-09:30", "09:30-10:00"}},
		{name: "remainder is not offered", schedules: []models.AvailabilitySchedule{open("09:00", "10:30")}, duration: 60, want: []string{"09:00-10:00"}},
		{name: "longer than the window", schedules: []models.AvailabilitySchedule{open("09:00", "10:00")}, duration: 90},
		{name: "until midnight", schedules: []models.AvailabilitySchedule{open("22:00", "24:00")}, duration: 60, want: []string{"22:00-23:00", "23:00-24:00"}},
		{name: "no duration", schedules: []models.AvailabilitySchedule{open("09:00", "10:00")}, duration: 0},
		{name: "unusable windows", schedules: []models.AvailabilitySchedule{open("nine", "10:00"), open("09:00", "25:00"), open("11:00", "10:00")}, duration: 30},
		{name: "closed schedule", schedules: []models.AvailabilitySchedule{{DayOfWeek: 1, StartTime: "09:00", EndTime: "10:00"}}, duration: 30},
		{name: "other weekday", schedules: []models.AvailabilitySchedule{{DayOfWeek: 2, StartTime: "09:00", EndTime: "10:00", IsAvailable: true}}, duration: 30},
		{name: "windows overlap", schedules: []models.AvailabilitySchedule{open("10:00", "11:00"), open("09:00", "11:00")}, duration: 60, want: []string{"09:00-10:00", "10:00-11:00"}},
		{name: "blocked part", schedules: []models.AvailabilitySchedule{open("09:00", "12:00")}, exceptions: []models.AvailabilityException{exception("10:00:00", "11:00:00", false)}, duration: 60, want: []string{"09:00-10:00", "11:00-12:00"}},
		{name: "blocked day", schedules: []models.AvailabilitySchedule{open("09:00", "12:00")}, exceptions: []models.AvailabilityException{exception("", "", false)}, duration: 60},
		{name: "extra hours", exceptions: []models.AvailabilityException{exception("18:00", "19:00", true)}, duration: 30, want: []string{"18:00-18:30", "18:30-19:00"}},
		{name: "exception on another day", schedules: []models.AvailabilitySchedule{open("09:00", "10:00")}, exceptions: []models.AvailabilityException{{Date: date.AddDate(0, 0, 7)}}, duration: 60, want: []string{"09:00-10:00"}},
		{name: "taken and touching", schedules: []models.AvailabilitySchedule{open("09:00", "12:00")}, busy: []busy{{StartsAt: at("10:00"), BlockedUntil: at("11:00")}}, duration: 60, want: []string{"09:00-10:00", "11:00-12:00"}},
		{name: "buffer after and before a booking", schedules: []models.AvailabilitySchedule{open("09:00", "13:00")}, buffer: 30, busy: []busy{{StartsAt: at("10:30"), BlockedUntil: at("12:00")}}, duration: 60, want: []string{"09:00-10:00", "12:00-13:00"}},
		{name: "own buffer reaches a booking", schedules: []models.AvailabilitySchedule{open("09:00", "11:30")}, buffer: 30, busy: []busy{{StartsAt: at("10:15"), BlockedUntil: at("11:45")}}, duration: 60},
		{name: "notice", schedules: []models.AvailabilitySchedule{open("09:00", "12:00")}, notice: 60, now: at("09:00"), duration: 60, want: []string{"10:00-11:00", "11:00-12:00"}},
		{name: "already started", schedules: []models.AvailabilitySchedule{open("09:00", "11:00")}, now: at("09:00"), duration: 60, want: []string{"10:00-11:00"}},
		{name: "yesterday", schedules: []models.AvailabilitySchedule{open("09:00", "11:00")}, now: at("09:00").AddDate(0, 0, 1), duration: 60},
		{name: "too far ahead", schedules: []models.AvailabilitySchedule{open("09:00", "11:00")}, now: at("09:00").AddDate(0, 0, -61), duration: 60},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.now.IsZero() {
				tt.now = at("09:00").AddDate(0, 0, -2)
			}
			p := &models.ServiceProvider{Timezone: localtime.Jakarta, BufferMinutes: tt.buffer, MinNoticeMinutes: tt.notice, MaxAdvanceDays: 60}
			c := &calendar{provider: p, people: []person{{schedules: tt.schedules, exceptions: tt.exceptions, busy: tt.busy}}, now: tt.now}
			got := []string{}
			for _, s := range c.slots(date, tt.duration) {
				if s.Date != day {
					t.Fatalf("slot date = %s", s.Date)
				}
				got = append(got, s.StartTime+"-"+s.EndTime)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// A time is offered while anybody is free, and only once.
func TestSlotsOfSeveralPeople(t *testing.T) {
	date := mustDate(t, "2030-01-07")
	at := func(hour int) time.Time { return localtime.Instant(date, clockOf(hour*60), localtime.Jakarta) }
	c := &calendar{provider: &models.ServiceProvider{Timezone: localtime.Jakarta, MaxAdvanceDays: 60}, now: at(9).AddDate(0, 0, -2), people: []person{
		{schedules: []models.AvailabilitySchedule{open("09:00", "12:00")}, busy: []busy{{StartsAt: at(10), BlockedUntil: at(12)}}},
		{schedules: []models.AvailabilitySchedule{open("10:00", "13:00")}, busy: []busy{{StartsAt: at(11), BlockedUntil: at(12)}}},
		{schedules: []models.AvailabilitySchedule{open("09:00", "24:00")}, exceptions: []models.AvailabilityException{{Date: date}}},
	}}
	var got []string
	for _, s := range c.slots(date, 60) {
		got = append(got, s.StartTime)
	}
	if want := []string{"09:00", "10:00", "12:00"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCheckRules(t *testing.T) {
	p := &models.ServiceProvider{Timezone: localtime.Makassar, MinNoticeMinutes: 120, MaxAdvanceDays: 1}
	now := time.Date(2030, 1, 7, 15, 30, 0, 0, time.UTC) // 23:30 WITA
	for name, tt := range map[string]struct {
		start time.Time
		want  error
	}{
		"now":                  {now, ErrSlotPast},
		"one minute too soon":  {now.Add(119 * time.Minute), ErrSlotTooSoon},
		"exactly enough":       {now.Add(120 * time.Minute), nil},
		"end of tomorrow":      {time.Date(2030, 1, 8, 15, 59, 0, 0, time.UTC), nil},
		"first minute too far": {time.Date(2030, 1, 8, 16, 0, 0, 0, time.UTC), ErrSlotTooFar},
	} {
		if err := checkRules(p, tt.start, now); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
}
