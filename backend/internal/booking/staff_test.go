package booking_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

// team adds people who work the same hours as the first one, and names him.
func team(t *testing.T, w *testworld.World, names ...string) []*models.Staff {
	first := testutil.FirstStaff(t, w.DB, w.Provider.ID)
	w.DB.Model(first).Update("name", "Ani")
	first.Name = "Ani"
	people := []*models.Staff{first}
	for _, name := range names {
		m := testutil.CreateStaff(t, w.DB, w.Provider.ID, name)
		for day := range 7 {
			if err := w.DB.Create(&models.AvailabilitySchedule{ProviderID: w.Provider.ID, StaffID: m.ID, DayOfWeek: day, StartTime: "09:00", EndTime: "17:00", IsAvailable: true}).Error; err != nil {
				t.Fatal(err)
			}
		}
		people = append(people, m)
	}
	return people
}

func with(in booking.CreateInput, m *models.Staff) booking.CreateInput {
	in.StaffID = m.ID
	return in
}

// Everybody can be booked once at a time, never more, however many ask.
func TestAnyoneAvailableUnderLoad(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi", "Cici")
	customers := make([]*models.User, 50)
	for i := range customers {
		customers[i] = testutil.CreateUser(t, w.DB, "user")
	}
	results := make([]error, len(customers))
	var wg sync.WaitGroup
	for i, u := range customers {
		wg.Go(func() {
			in := w.Input(w.Free, testworld.Tomorrow, "10:00")
			in.UserID = u.ID
			if i%3 == 0 { // some insist on a person
				in.StaffID = people[i%len(people)].ID
			}
			_, results[i] = w.Bookings.Create(w.Ctx, in)
		})
	}
	wg.Wait()
	booked := 0
	for _, err := range results {
		if err == nil {
			booked++
		} else if !errors.Is(err, booking.ErrSlotTaken) {
			t.Errorf("unexpected: %v", err)
		}
	}
	var distinct int64
	w.DB.Model(&models.Booking{}).Distinct("staff_id").Count(&distinct)
	if booked != 3 || distinct != 3 {
		t.Fatalf("%d bookings with %d people, want 3 and 3", booked, distinct)
	}
}

func TestChoosingAPerson(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	ani, budi := people[0], people[1]
	slots := func(m *models.Staff) int {
		t.Helper()
		got, err := w.Availability.Slots(w.Ctx, w.Provider, availability.Query{Minutes: 30, ServiceID: w.Free.ID, StaffID: m.ID}, testutil.MustDate(t, testworld.Tomorrow))
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	b, err := w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.Tomorrow, "10:00"), budi))
	if err != nil || b.StaffID != budi.ID {
		t.Fatalf("booked with %v, %v", b, err)
	}
	if slots(ani) != 16 || slots(budi) != 15 {
		t.Errorf("Ani has %d and Budi %d free times, want 16 and 15", slots(ani), slots(budi))
	}
	_, err = w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.Tomorrow, "10:00"), budi))
	testworld.WantErr(t, "a busy person", err, booking.ErrSlotTaken)

	// "Anyone" spreads the work: Ani has nothing that day yet.
	if b := w.Book(w.Free, testworld.Tomorrow, "11:00"); b.StaffID != ani.ID {
		t.Errorf("the busier person got the appointment")
	}

	// Somebody who does not do the service, works elsewhere or has left.
	w.DB.Delete(&models.StaffService{}, "staff_id = ? AND service_id = ?", ani.ID, w.Free.ID)
	stranger := testutil.FirstStaff(t, w.DB, testutil.CreateProvider(t, w.DB, testutil.CreateUser(t, w.DB, "user").ID).ID)
	for name, m := range map[string]*models.Staff{"another skill": ani, "another business": stranger} {
		_, err := w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.Tomorrow, "14:00"), m))
		testworld.WantErr(t, name, err, availability.ErrStaffNotFound)
	}
	if b := w.Book(w.Free, testworld.Tomorrow, "14:00"); b.StaffID != budi.ID {
		t.Error("booked with somebody who does not do this service")
	}
	w.DB.Model(budi).Update("is_active", false)
	_, err = w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.Tomorrow, "15:00"), budi))
	testworld.WantErr(t, "inactive person", err, availability.ErrStaffNotFound)
	_, err = w.Bookings.Create(w.Ctx, w.Input(w.Free, testworld.Tomorrow, "15:00"))
	testworld.WantErr(t, "nobody left for the service", err, availability.ErrSlotNotOffered)
}

func TestOnePersonsDayOff(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	if _, err := w.Availability.AddExceptions(w.Ctx, w.Provider, availability.Exception{Date: testworld.Tomorrow, StaffID: &people[0].ID}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.Slots(w.Free, testworld.Tomorrow)); n != 16 {
		t.Errorf("%d times on the day Ani is off, want 16", n)
	}
	if b := w.Book(w.Free, testworld.Tomorrow, "10:00"); b.StaffID != people[1].ID {
		t.Error("booked with somebody who is off")
	}
	if _, err := w.Availability.AddExceptions(w.Ctx, w.Provider, availability.Exception{Date: testworld.Tomorrow}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.Slots(w.Free, testworld.Tomorrow)); n != 0 {
		t.Errorf("%d times on a day the business is closed", n)
	}
}

func TestMovedBookingStaysWithItsPerson(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	ani, budi := people[0], people[1]
	b, err := w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.NextWeek, "10:00"), budi))
	if err != nil {
		t.Fatal(err)
	}
	other, err := w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.NextWeek, "12:00"), budi))
	if err != nil {
		t.Fatal(err)
	}
	move := func(start, end string) error {
		return w.Bookings.Reschedule(w.Ctx, b.ID, w.Customer.ID, testutil.MustDate(t, testworld.NextWeek), testutil.MustClock(t, start), testutil.MustClock(t, end))
	}
	testworld.WantErr(t, "his other appointment", move("12:00", "12:30"), booking.ErrSlotTaken)
	if err := move("13:00", "13:30"); err != nil || w.Reload(b).StaffID != budi.ID {
		t.Fatalf("moved to somebody else, %v", err)
	}
	// Once he has left, a move goes to whoever does the service.
	w.DB.Model(&models.Booking{}).Where("id = ?", other.ID).Update("status", models.BookingStatusCancelled)
	w.DB.Model(budi).Update("is_active", false)
	if err := move("14:00", "14:30"); err != nil || w.Reload(b).StaffID != ani.ID {
		t.Fatalf("the booking is stuck with somebody who left: %v", err)
	}
}

func TestHandingOverAnAppointment(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	ani, budi := people[0], people[1]
	b, err := w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.Tomorrow, "10:00"), ani))
	if err != nil {
		t.Fatal(err)
	}
	blocker, err := w.Bookings.CreateManual(w.Ctx, booking.ManualInput{ProviderID: w.Provider.ID, ServiceID: w.Free.ID, StaffID: budi.ID, CustomerName: "x",
		Date: testutil.MustDate(t, testworld.Tomorrow), Start: testutil.MustClock(t, "10:15")})
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/providers/%s/bookings/%d/staff", w.Provider.ID, b.ID)
	for name, tc := range map[string]struct {
		user  *models.User
		staff string
		want  int
	}{
		"a stranger":     {testutil.CreateUser(t, w.DB, "user"), budi.ID, 403},
		"somebody busy":  {w.Owner, budi.ID, 409},
		"an unknown one": {w.Owner, "00000000-0000-0000-0000-000000000000", 404},
		"nonsense":       {w.Owner, "x", 400},
	} {
		if code, body := w.Call(tc.user, "PUT", path, map[string]any{"staff_id": tc.staff}); code != tc.want {
			t.Errorf("%s = %d %v, want %d", name, code, body, tc.want)
		}
	}
	if err := w.Bookings.Cancel(w.Ctx, blocker.ID, models.CancelledByProvider, "x"); err != nil {
		t.Fatal(err)
	}
	code, body := w.Call(w.Owner, "PUT", path, map[string]any{"staff_id": budi.ID})
	if got, _ := body["booking"].(map[string]any); code != 200 || got["staff_name"] != "Budi" {
		t.Fatalf("hand over = %d %v", code, body)
	}
	if n := w.Mails(models.NotificationTypeBookingAssignedCustomer); n != 1 {
		t.Errorf("the customer was told %d times", n)
	}
	// Doing it again changes nothing and tells nobody.
	if code, _ := w.Call(w.Owner, "PUT", path, map[string]any{"staff_id": budi.ID}); code != 200 || w.Mails(models.NotificationTypeBookingAssignedCustomer) != 1 {
		t.Error("repeating the hand-over had an effect")
	}
}

func TestWalkInGoesToWhoeverIsFree(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	seen := map[string]bool{}
	enter := func() error {
		b, err := w.Bookings.CreateManual(w.Ctx, booking.ManualInput{ProviderID: w.Provider.ID, ServiceID: w.Free.ID, CustomerName: "x", Date: testutil.MustDate(t, testworld.Tomorrow), Start: testutil.MustClock(t, "20:00")})
		if err == nil {
			seen[b.StaffID] = true
		}
		return err
	}
	for range people {
		if err := enter(); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 2 {
		t.Errorf("two walk-ins went to %d people", len(seen))
	}
	testworld.WantErr(t, "nobody is free", enter(), booking.ErrSlotTaken)
}

// Money that arrives after the hold ended revives the booking only while its
// person still works there.
func TestLatePaymentForSomebodyWhoLeft(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	in := with(w.Input(w.Paid, testworld.Tomorrow, "10:00"), people[1])
	b, err := w.Bookings.Create(w.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	w.DB.Model(people[1]).Update("is_active", false)
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusExpired, models.BookingPaymentRefundPending)
}

func TestManualBookingsAndPeople(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi", "Cici")
	ani, budi, cici := people[0], people[1], people[2]
	enter := func(m *models.Staff, start string) (*models.Booking, error) {
		return w.Bookings.CreateManual(w.Ctx, booking.ManualInput{ProviderID: w.Provider.ID, ServiceID: w.Free.ID, StaffID: m.ID, CustomerName: "x", Date: testutil.MustDate(t, testworld.Tomorrow), Start: testutil.MustClock(t, start)})
	}
	w.DB.Delete(&models.StaffService{}, "staff_id = ? AND service_id = ?", cici.ID, w.Free.ID)
	_, err := enter(cici, "10:00")
	testworld.WantErr(t, "somebody who does not do the service", err, availability.ErrStaffNotFound)

	// The person of a walk-in has left: a move finds somebody else.
	b, err := enter(budi, "10:00")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enter(ani, "10:00"); err != nil {
		t.Fatal(err)
	}
	w.DB.Model(budi).Update("is_active", false)
	moved, err := w.Bookings.MoveManual(w.Ctx, b.ID, testutil.MustDate(t, testworld.Tomorrow), testutil.MustClock(t, "14:00"))
	if err != nil || moved.StaffID != ani.ID {
		t.Fatalf("a walk-in of somebody who left cannot be moved: %v %v", moved, err)
	}

	// A longer buffer applies to new bookings, not to handing over an old one.
	w.DB.Model(budi).Update("is_active", true)
	if _, err := enter(budi, "14:30"); err != nil {
		t.Fatal(err)
	}
	w.DB.Model(w.Provider).Update("buffer_minutes", 15)
	if got, err := w.Bookings.Assign(w.Ctx, b.ID, budi.ID); err != nil || got.StaffID != budi.ID {
		t.Errorf("handing over next to another appointment: %v", err)
	}
}

// The person has left and the service is no longer offered: any time shown in
// the move dialog, which then asks for everybody's, has to work.
func TestMovingABookingOfARetiredService(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	b, err := w.Bookings.Create(w.Ctx, with(w.Input(w.Free, testworld.NextWeek, "10:00"), people[1]))
	if err != nil {
		t.Fatal(err)
	}
	w.DB.Model(people[1]).Update("is_active", false)
	w.DB.Model(w.Free).Update("is_active", false)
	w.DB.Delete(&models.StaffService{}, "staff_id = ?", people[0].ID)
	if err := w.Bookings.Reschedule(w.Ctx, b.ID, w.Customer.ID, testutil.MustDate(t, testworld.NextWeek), testutil.MustClock(t, "11:00"), testutil.MustClock(t, "11:30")); err != nil {
		t.Errorf("move: %v", err)
	}
}
