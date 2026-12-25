package availability

import (
	"context"
	"errors"
	"testing"
	"time"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestChoose(t *testing.T) {
	db := testutil.DB(t)
	owner := testutil.CreateUser(t, db, "user")
	p := testutil.CreateProvider(t, db, owner.ID)
	service := testutil.CreateService(t, db, p.ID, 60, 0)
	first, second := testutil.FirstStaff(t, db, p.ID), testutil.CreateStaff(t, db, p.ID, "Budi")
	testutil.CreateSchedule(t, db, p.ID, 1, "09:00", "12:00")
	if err := db.Create(&models.AvailabilitySchedule{ProviderID: p.ID, StaffID: second.ID, DayOfWeek: 1, StartTime: "10:00", EndTime: "12:00", IsAvailable: true}).Error; err != nil {
		t.Fatal(err)
	}
	const monday = "2030-01-07"
	b := testutil.CreateBooking(t, db, owner.ID, p.ID, &service.ID, monday, "10:00", "11:00", models.BookingStatusConfirmed) // the first person
	s := NewService(db).WithClock(func() time.Time { return time.Date(2030, 1, 5, 0, 0, 0, 0, time.UTC) })
	date := testutil.MustDate(t, monday)
	who := func(m *models.Staff) string {
		if m == nil {
			return ""
		}
		return m.ID
	}
	for name, tc := range map[string]struct {
		q     Query
		start string
		want  string
		err   error
	}{
		"only one works then":         {Query{ServiceID: service.ID}, "09:00", first.ID, nil},
		"the other one is busy":       {Query{ServiceID: service.ID}, "10:00", second.ID, nil},
		"the one with less to do":     {Query{ServiceID: service.ID}, "11:00", second.ID, nil},
		"a named person":              {Query{ServiceID: service.ID, StaffID: first.ID}, "11:00", first.ID, nil},
		"a named person who is busy":  {Query{StaffID: first.ID}, "10:00", "", ErrSlotTaken},
		"the booking that is moved":   {Query{StaffID: first.ID, Ignore: []uint{b.ID}}, "10:00", first.ID, nil},
		"outside the hours":           {Query{ServiceID: service.ID}, "13:00", "", ErrSlotNotOffered},
		"between two times":           {Query{ServiceID: service.ID}, "09:30", "", ErrSlotNotOffered},
		"a person who does not exist": {Query{StaffID: b.ProviderID}, "09:00", "", ErrStaffNotFound},
		"nonsense":                    {Query{StaffID: "x"}, "09:00", "", ErrStaffNotFound},
	} {
		tc.q.Minutes = 60
		got, err := s.Choose(db, p, tc.q, date, testutil.MustClock(t, tc.start))
		if who(got) != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("%s: %s, %v; want %s, %v", name, who(got), err, tc.want, tc.err)
		}
	}
	if _, err := s.Choose(db, p, Query{Minutes: 60}, date.AddDate(0, 0, -7), testutil.MustClock(t, "09:00")); !errors.Is(err, ErrSlotPast) {
		t.Errorf("last week: %v", err)
	}

	// The owner may use any time that is free.
	if got, err := s.ChooseAnyTime(db, p, Query{Minutes: 60, StaffID: first.ID}, date, testutil.MustClock(t, "20:15")); err != nil || got.ID != first.ID {
		t.Errorf("after hours: %v %v", got, err)
	}
	if _, err := s.ChooseAnyTime(db, p, Query{Minutes: 60, StaffID: first.ID}, date, testutil.MustClock(t, "10:30")); !errors.Is(err, ErrSlotTaken) {
		t.Errorf("a taken time: %v", err)
	}
	if _, err := s.ChooseAnyTime(db, p, Query{Minutes: 60, ServiceID: b.ProviderID}, date, testutil.MustClock(t, "20:15")); !errors.Is(err, ErrStaffNotFound) {
		t.Errorf("a service nobody does: %v", err)
	}

	slots, err := s.Slots(context.Background(), p, Query{Minutes: 60, ServiceID: service.ID}, date)
	if err != nil || len(slots) != 3 {
		t.Errorf("slots = %v %v", slots, err)
	}
	days, err := s.Days(context.Background(), p, Query{Minutes: 60, StaffID: second.ID}, date, date.AddDate(0, 0, 1))
	if err != nil || days[0].FreeSlots != 2 || days[1].FreeSlots != 0 {
		t.Errorf("days = %v %v", days, err)
	}
}
