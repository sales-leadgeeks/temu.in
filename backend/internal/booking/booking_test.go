package booking_test

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestTakenSlotsAreNotOffered(t *testing.T) {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.BufferMinutes = 15 })
	// 60 minutes plus a 15 minute buffer: a new appointment every 75 minutes.
	if got, want := w.Slots(w.Paid, testworld.Tomorrow), []string{"09:00", "10:15", "11:30", "12:45", "14:00", "15:15"}; !slices.Equal(got, want) {
		t.Fatalf("empty day = %v, want %v", got, want)
	}
	w.Book(w.Paid, testworld.Tomorrow, "10:15") // blocks 10:15-11:30 with its buffer
	if got, want := w.Slots(w.Paid, testworld.Tomorrow), []string{"09:00", "11:30", "12:45", "14:00", "15:15"}; !slices.Equal(got, want) {
		t.Fatalf("after a booking = %v, want %v", got, want)
	}
	// The 30 minute service sees the same calendar.
	if got, want := w.Slots(w.Free, testworld.Tomorrow)[:3], []string{"09:00", "12:00", "12:45"}; !slices.Equal(got, want) {
		t.Fatalf("other service = %v, want %v", got, want)
	}
}

func TestOnlyActiveBookingsHoldTheirSlot(t *testing.T) {
	w := testworld.New(t)
	for _, status := range models.BookingStatuses {
		b := testutil.CreateBooking(t, w.DB, w.Customer.ID, w.Provider.ID, &w.Paid.ID, testworld.NextWeek, "10:00", "11:00", status)
		holds := slices.Contains(models.SlotHoldingStatuses, status)
		if offered := slices.Contains(w.Slots(w.Paid, testworld.NextWeek), "10:00"); offered == holds {
			t.Errorf("%s: offered = %v", status, offered)
		}
		_, err := w.Bookings.Create(w.Ctx, w.Input(w.Free, testworld.NextWeek, "10:00"))
		if holds {
			testworld.WantErr(t, status, err, booking.ErrSlotTaken)
		} else if err != nil {
			t.Errorf("%s still blocks the slot: %v", status, err)
		}
		if err := w.DB.Exec("DELETE FROM notifications; DELETE FROM bookings").Error; err != nil {
			t.Fatal(b, err)
		}
	}
}

func TestBookingRules(t *testing.T) {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.MinNoticeMinutes, p.MaxAdvanceDays = 120, 60 })
	create := func(date, start string) error {
		_, err := w.Bookings.Create(w.Ctx, w.Input(w.Free, date, start))
		return err
	}
	testworld.WantErr(t, "yesterday", create("2030-01-06", "09:00"), availability.ErrSlotPast)
	testworld.WantErr(t, "in 90 minutes", create(testworld.Today, "09:30"), availability.ErrSlotTooSoon)
	testworld.WantErr(t, "off the grid", create(testworld.Tomorrow, "09:10"), availability.ErrSlotNotOffered)
	testworld.WantErr(t, "before opening", create(testworld.Tomorrow, "08:30"), availability.ErrSlotNotOffered)
	testworld.WantErr(t, "across closing", create(testworld.Tomorrow, "17:00"), availability.ErrSlotNotOffered)
	testworld.WantErr(t, "61 days ahead", create("2030-03-09", "09:00"), availability.ErrSlotTooFar)
	if err := create("2030-03-08", "09:00"); err != nil {
		t.Errorf("60 days ahead: %v", err)
	}
	if err := create(testworld.Today, "10:00"); err != nil {
		t.Errorf("exactly two hours ahead: %v", err)
	}
	// The same limits shape what is offered.
	if got := w.Slots(w.Free, testworld.Today); got[0] != "10:30" {
		t.Errorf("first slot today = %s, want 10:30 (10:00 is taken, earlier is too soon)", got[0])
	}
	if got := w.Slots(w.Free, "2030-01-06"); len(got) != 0 {
		t.Errorf("yesterday offers %v", got)
	}

	in := w.Input(w.Paid, testworld.Tomorrow, "09:00")
	in.End = in.End.Add(-15 * time.Minute)
	_, err := w.Bookings.Create(w.Ctx, in)
	testworld.WantErr(t, "shorter than the service", err, booking.ErrSlotLength)

	in = w.Input(w.Paid, testworld.Tomorrow, "09:00")
	in.ServiceID = "00000000-0000-0000-0000-000000000000"
	_, err = w.Bookings.Create(w.Ctx, in)
	testworld.WantErr(t, "unknown service", err, booking.ErrServiceUnavailable)

	w.DB.Model(w.Customer).Update("is_verified", false)
	testworld.WantErr(t, "unverified email", create(testworld.Tomorrow, "09:00"), booking.ErrEmailNotVerified)
	w.DB.Model(w.Customer).Update("is_verified", true)
	w.DB.Model(w.Provider).Update("is_active", false)
	testworld.WantErr(t, "inactive provider", create(testworld.Tomorrow, "09:00"), booking.ErrProviderUnavailable)
}

func TestExtraOpeningHoursCanBeBooked(t *testing.T) {
	w := testworld.New(t)
	w.DB.Create(&models.AvailabilityException{ProviderID: w.Provider.ID, Date: testutil.MustDate(t, testworld.Tomorrow), StartTime: "18:00", EndTime: "19:00", IsAvailable: true})
	w.DB.Create(&models.AvailabilityException{ProviderID: w.Provider.ID, Date: testutil.MustDate(t, testworld.Tomorrow), StartTime: "09:00", EndTime: "12:00", IsAvailable: false})
	w.Book(w.Paid, testworld.Tomorrow, "18:00")
	_, err := w.Bookings.Create(w.Ctx, w.Input(w.Paid, testworld.Tomorrow, "10:00"))
	testworld.WantErr(t, "closed by an exception", err, availability.ErrSlotNotOffered)
}

func TestProviderTimezoneDecidesDates(t *testing.T) {
	// 7 January 2030 22:30 UTC is 05:30 on the 8th in Jakarta and 07:30 in Jayapura.
	w := testworld.New(t, func(p *models.ServiceProvider) {
		p.Timezone, p.MinNoticeMinutes, p.MaxAdvanceDays = localtime.Jayapura, 120, 1
	})
	w.Clock.Advance(21*time.Hour + 30*time.Minute)
	if got := w.Slots(w.Free, testworld.Tomorrow); got[0] != "09:30" {
		t.Fatalf("first slot = %s, want 09:30 WIT (two hours after 07:30)", got[0])
	}
	b := w.Book(w.Free, "2030-01-09", "09:00")
	if want := time.Date(2030, 1, 9, 0, 0, 0, 0, time.UTC); !b.StartsAt.Equal(want) {
		t.Fatalf("09:00 WIT is stored as %s, want %s", b.StartsAt.UTC(), want)
	}
	// "Tomorrow" is the 9th for this provider, so the 10th is too far ahead.
	_, err := w.Bookings.Create(w.Ctx, w.Input(w.Free, "2030-01-10", "09:00"))
	testworld.WantErr(t, "two local days ahead", err, availability.ErrSlotTooFar)
}

func TestConcurrentRequestsForOneSlot(t *testing.T) {
	w := testworld.New(t)
	const n = 50
	customers := make([]uint, n)
	for i := range customers {
		customers[i] = testutil.CreateUser(t, w.DB, "user").ID
	}
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		in := w.Input(w.Paid, testworld.Tomorrow, "10:00")
		in.UserID = customers[i]
		wg.Go(func() {
			<-start
			_, errs[i] = w.Bookings.Create(w.Ctx, in)
		})
	}
	close(start)
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, booking.ErrSlotTaken):
			t.Errorf("unexpected error: %v", err)
		}
	}
	var stored, payments int64
	w.DB.Model(&models.Booking{}).Count(&stored)
	w.DB.Model(&models.Payment{}).Count(&payments)
	if won != 1 || stored != 1 || payments != 1 || w.Gateway.Creates() != 1 {
		t.Fatalf("%d requests won, %d bookings, %d payments, %d gateway transactions; want 1 of each", won, stored, payments, w.Gateway.Creates())
	}
}

func TestIdempotencyKey(t *testing.T) {
	w := testworld.New(t)
	in := w.Input(w.Paid, testworld.Tomorrow, "10:00")
	in.IdempotencyKey = "key-1"

	const n = 20
	ids := make([]uint, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			b, err := w.Bookings.Create(w.Ctx, in)
			if err != nil {
				t.Errorf("request %d: %v", i, err)
				return
			}
			ids[i] = b.ID
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("the same key produced bookings %v", ids)
		}
	}
	if w.Gateway.Creates() != 1 {
		t.Fatalf("%d gateway transactions, want 1", w.Gateway.Creates())
	}

	other := w.Input(w.Paid, testworld.Tomorrow, "11:00")
	other.IdempotencyKey = "key-1"
	_, err := w.Bookings.Create(w.Ctx, other)
	testworld.WantErr(t, "key reused for another booking", err, booking.ErrKeyReused)

	// Keys belong to a user.
	other.UserID = testutil.CreateUser(t, w.DB, "user").ID
	if _, err := w.Bookings.Create(w.Ctx, other); err != nil {
		t.Fatalf("another user's key: %v", err)
	}
}

func TestUnpaidHoldsAreLimitedPerCustomer(t *testing.T) {
	w := testworld.New(t)
	for _, start := range []string{"09:00", "10:00", "11:00"} {
		w.Book(w.Paid, testworld.Tomorrow, start)
	}
	_, err := w.Bookings.Create(w.Ctx, w.Input(w.Paid, testworld.Tomorrow, "12:00"))
	testworld.WantErr(t, "fourth hold", err, booking.ErrTooManyHolds)
	w.Book(w.Free, testworld.Tomorrow, "12:00")
}

func TestReschedule(t *testing.T) {
	w := testworld.New(t)
	b := w.BookPaid(testworld.NextWeek, "10:00")
	move := func(date, start string) error {
		from := testutil.MustClock(t, start)
		return w.Bookings.Reschedule(w.Ctx, b.ID, w.Customer.ID, testutil.MustDate(t, date), from, from.Add(time.Hour))
	}
	testworld.WantErr(t, "same slot", move(testworld.NextWeek, "10:00"), booking.ErrSameSlot)
	testworld.WantErr(t, "past", move("2030-01-06", "10:00"), availability.ErrSlotPast)
	testworld.WantErr(t, "too far", move("2030-06-01", "10:00"), availability.ErrSlotTooFar)
	taken := w.Book(w.Free, "2030-01-15", "10:00")
	testworld.WantErr(t, "taken", move("2030-01-15", "10:00"), booking.ErrSlotTaken)
	testworld.WantErr(t, "somebody else's booking", w.Bookings.Reschedule(w.Ctx, taken.ID, w.Owner.ID, b.BookingDate, b.StartTime, b.EndTime), booking.ErrNotFound)

	// The price and length the customer paid for do not change with the service.
	w.DB.Model(w.Paid).Updates(map[string]any{"price": 999999, "duration": 90})
	if err := move("2030-01-15", "11:00"); err != nil {
		t.Fatal(err)
	}
	got := w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	if got.Price != 150000 || got.RescheduleCount != 1 || !got.StartsAt.Equal(time.Date(2030, 1, 15, 4, 0, 0, 0, time.UTC)) {
		t.Fatalf("after moving: %+v", got)
	}
	if !slices.Contains(w.Slots(w.Free, testworld.NextWeek), "10:00") {
		t.Error("the old slot is still taken")
	}
	if c, p := w.Mails(models.NotificationTypeBookingRescheduledCustomer), w.Mails(models.NotificationTypeBookingRescheduledProvider); c != 1 || p != 1 {
		t.Errorf("notified %d customers and %d providers, want 1 and 1", c, p)
	}
	if err := move("2030-01-16", "11:00"); err != nil {
		t.Fatal(err)
	}
	testworld.WantErr(t, "third move", move("2030-01-17", "11:00"), booking.ErrRescheduleLimit)
	w.DB.Model(w.Paid).Updates(map[string]any{"price": 150000, "duration": 60})

	late := w.BookPaid(testworld.Tomorrow, "14:00")
	w.Clock.Advance(6 * time.Hour) // 14:00 today: exactly 24 hours left
	err := w.Bookings.Reschedule(w.Ctx, late.ID, w.Customer.ID, testutil.MustDate(t, testworld.NextWeek), late.StartTime, late.EndTime)
	testworld.WantErr(t, "after the cutoff", err, booking.ErrCutoffPassed)
}

func TestConcurrentReschedulesIntoOneSlot(t *testing.T) {
	w := testworld.New(t)
	var bookings []*models.Booking
	for _, start := range []string{"09:00", "10:00", "11:00", "12:00", "13:00"} {
		bookings = append(bookings, w.BookPaid(testworld.NextWeek, start))
	}
	date, from := testutil.MustDate(t, "2030-01-15"), testutil.MustClock(t, "10:00")
	errs := make([]error, len(bookings))
	var wg sync.WaitGroup
	for i, b := range bookings {
		wg.Go(func() { errs[i] = w.Bookings.Reschedule(w.Ctx, b.ID, w.Customer.ID, date, from, from.Add(time.Hour)) })
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		if err == nil {
			won++
		} else if !errors.Is(err, booking.ErrSlotTaken) {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d bookings moved into one slot", won)
	}
}

func TestCloseBooking(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Free, testworld.Today, "10:00")
	testworld.WantErr(t, "before it starts", w.Bookings.Close(w.Ctx, b.ID, models.BookingStatusCompleted), booking.ErrNotStarted)
	w.Clock.Advance(3 * time.Hour)
	if err := w.Bookings.Close(w.Ctx, b.ID, models.BookingStatusCompleted); err != nil {
		t.Fatal(err)
	}
	w.Expect(b, models.BookingStatusCompleted, models.BookingPaymentNotRequired)
	testworld.WantErr(t, "completed to no-show", w.Bookings.Close(w.Ctx, b.ID, models.BookingStatusNoShow), booking.ErrNotConfirmed)
	testworld.WantErr(t, "cancel after completion", w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"), booking.ErrNotCancellable)

	forgotten := w.Book(w.Free, testworld.Today, "14:00")
	w.Clock.Advance(5 * time.Hour) // the appointment is over
	w.Run(w.Bookings.Housekeep)
	w.Expect(forgotten, models.BookingStatusConfirmed, models.BookingPaymentNotRequired)
	w.Clock.Advance(24 * time.Hour)
	w.Run(w.Bookings.Housekeep)
	w.Expect(forgotten, models.BookingStatusCompleted, models.BookingPaymentNotRequired)
}

func TestReminders(t *testing.T) {
	w := testworld.New(t)
	remind := func() {
		t.Helper()
		if err := w.Outbox.EnqueueReminders(w.DB, w.Clock.Now()); err != nil {
			t.Fatal(err)
		}
	}
	b := w.BookPaid(testworld.NextWeek, "10:00")
	soon := w.Book(w.Free, testworld.Today, "14:00")
	if err := w.DB.Model(soon).Update("created_at", w.Clock.Now()).Error; err != nil {
		t.Fatal(err)
	}
	remind()
	if n := w.Mails(models.NotificationTypeBookingReminderCustomer); n != 0 {
		t.Fatalf("%d reminders; a booking for the same day already has its confirmation", n)
	}

	w.Clock.Advance(6*24*time.Hour + 2*time.Hour) // 24 hours before
	remind()
	remind()
	if c, p := w.Mails(models.NotificationTypeBookingReminderCustomer), w.Mails(models.NotificationTypeBookingReminderProvider); c != 1 || p != 1 {
		t.Fatalf("queued %d and %d reminders, want one for each side", c, p)
	}

	// Moved: the queued reminder is stale and the new time gets its own.
	w.DB.Model(&models.Booking{}).Where("id = ?", b.ID).Updates(map[string]any{
		"starts_at": b.StartsAt.AddDate(0, 0, 3), "ends_at": b.EndsAt.AddDate(0, 0, 3), "blocked_until": b.EndsAt.AddDate(0, 0, 3), "rescheduled_at": w.Clock.Now()})
	w.Clock.Advance(72 * time.Hour)
	remind()
	if n := w.Mails(models.NotificationTypeBookingReminderCustomer); n != 2 {
		t.Fatalf("%d reminders after moving the booking, want 2", n)
	}

	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByProvider, "sakit"); err != nil {
		t.Fatal(err)
	}
	cancelled := w.BookPaid("2030-01-20", "10:00")
	if err := w.Bookings.Cancel(w.Ctx, cancelled.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(3 * 24 * time.Hour)
	remind()
	if n := w.Mails(models.NotificationTypeBookingReminderCustomer); n != 2 {
		t.Fatalf("a cancelled booking was reminded")
	}
}

func TestLists(t *testing.T) {
	w := testworld.New(t)
	first := w.BookPaid(testworld.Tomorrow, "10:00")
	second := w.BookPaid(testworld.NextWeek, "10:00")
	w.Book(w.Free, testworld.Today, "14:00")
	if err := w.Bookings.Cancel(w.Ctx, second.ID, models.CancelledByCustomer, "berubah pikiran"); err != nil {
		t.Fatal(err)
	}
	upcoming, total, err := w.Bookings.ListForCustomer(w.Ctx, w.Customer.ID, booking.ScopeUpcoming, 1, 1)
	if err != nil || total != 2 || len(upcoming) != 1 || upcoming[0].BookingDate.Format("2006-01-02") != testworld.Today {
		t.Fatalf("upcoming = %v (total %d), %v", upcoming, total, err)
	}
	past, total, err := w.Bookings.ListForCustomer(w.Ctx, w.Customer.ID, booking.ScopePast, 1, 10)
	if err != nil || total != 1 || past[0].ID != second.ID {
		t.Fatalf("past = %v, %v", past, err)
	}
	if refunds := w.RefundsOf(second); len(refunds) != 1 || len(w.RefundsOf(first)) != 0 {
		t.Fatalf("refunds = %v", refunds)
	}
}

func TestBookingEndpoints(t *testing.T) {
	w := testworld.New(t)
	stranger, admin := testutil.CreateUser(t, w.DB, "user"), testutil.CreateUser(t, w.DB, "admin")
	slot := func(date, start, end string) map[string]any {
		return map[string]any{"date": date, "start_time": start, "end_time": end}
	}
	body := func(serviceID string, s map[string]any) map[string]any {
		return map[string]any{"provider_id": w.Provider.ID, "service_id": serviceID, "customer_name": " Budi ", "notes": "alergi", "slot": s}
	}
	call := func(user *models.User, method, path string, payload any, want int, code string) map[string]any {
		t.Helper()
		status, out := w.Call(user, method, path, payload)
		if status != want || (code != "" && out["code"] != code) {
			t.Fatalf("%s %s = %d %v, want %d %s", method, path, status, out, want, code)
		}
		b, _ := out["booking"].(map[string]any)
		return b
	}

	call(nil, "POST", "/bookings", body(w.Paid.ID, slot(testworld.Tomorrow, "10:00", "11:00")), 401, "unauthenticated")
	for name, bad := range map[string]any{
		"no name":      map[string]any{"provider_id": w.Provider.ID, "service_id": w.Paid.ID, "slot": slot(testworld.Tomorrow, "10:00", "11:00")},
		"provider id":  map[string]any{"provider_id": "x", "service_id": w.Paid.ID, "customer_name": "B", "slot": slot(testworld.Tomorrow, "10:00", "11:00")},
		"date":         body(w.Paid.ID, slot("8/1/2030", "10:00", "11:00")),
		"start":        body(w.Paid.ID, slot(testworld.Tomorrow, "10", "11:00")),
		"end":          body(w.Paid.ID, slot(testworld.Tomorrow, "10:00", "09:00")),
		"wrong length": body(w.Paid.ID, slot(testworld.Tomorrow, "10:00", "10:30")),
	} {
		if status, out := w.Call(w.Customer, "POST", "/bookings", bad); status != 400 || out["code"] == nil {
			t.Errorf("%s: %d %v", name, status, out)
		}
	}
	created := call(w.Customer, "POST", "/bookings", body(w.Paid.ID, slot(testworld.Tomorrow, "10:00", "11:00")), 201, "")
	payment := created["payment"].(map[string]any)
	if created["status"] != "pending" || created["customer_name"] != "Budi" || payment["redirect_url"] == nil || created["timezone_label"] != "WIB" || created["starts_at"] != "2030-01-08T03:00:00Z" {
		t.Fatalf("created = %v", created)
	}
	call(stranger, "POST", "/bookings", body(w.Free.ID, slot(testworld.Tomorrow, "10:30", "11:00")), 409, "slot_taken")
	path := fmt.Sprintf("/bookings/%v", created["id"])

	call(w.Customer, "GET", path, nil, 200, "")
	call(w.Customer, "GET", "/bookings/x", nil, 404, "booking_not_found")
	call(w.Customer, "POST", path+"/pay", nil, 200, "")
	call(w.Customer, "PUT", path, map[string]any{"slot": slot(testworld.NextWeek, "10:00", "11:00")}, 409, "booking_not_reschedulable")
	w.Pay(payment["order_id"].(string), "settlement", "qris")
	paid := call(w.Customer, "POST", path+"/payment/refresh", nil, 200, "")
	if paid["status"] != "confirmed" || paid["payment"].(map[string]any)["redirect_url"] != nil || paid["terms"].(map[string]any)["refund_amount"] != 150000.0 {
		t.Fatalf("paid = %v; a paid booking shows no payment link and promises a refund", paid)
	}
	moved := call(w.Customer, "PUT", path, map[string]any{"slot": slot(testworld.NextWeek, "10:00", "11:00")}, 200, "")
	if moved["booking_date"] != testworld.NextWeek || moved["terms"].(map[string]any)["reschedules_left"] != 1.0 {
		t.Fatalf("moved = %v", moved)
	}
	call(w.Customer, "PUT", path, map[string]any{"slot": slot("x", "10:00", "11:00")}, 400, "invalid_request")

	for user, want := range map[*models.User]int{stranger: 403, w.Customer: 403, w.Owner: 409, admin: 409} {
		call(user, "POST", path+"/complete", nil, want, "")
	}
	call(w.Owner, "POST", "/bookings/999999/no-show", nil, 404, "booking_not_found")
	call(w.Customer, "POST", path+"/cancel", map[string]any{"reason": "  "}, 400, "validation_failed")
	call(stranger, "POST", path+"/cancel", map[string]any{"reason": "x"}, 404, "booking_not_found")
	cancelled := call(w.Customer, "POST", path+"/cancel", map[string]any{"reason": "sakit"}, 200, "")
	if cancelled["status"] != "cancelled" || cancelled["cancelled_by"] != "customer" || cancelled["refund"].(map[string]any)["amount"] != 150000.0 {
		t.Fatalf("cancelled = %v", cancelled)
	}
	call(w.Customer, "POST", path+"/pay", nil, 409, "booking_not_payable")

	second := call(w.Customer, "POST", "/bookings", body(w.Free.ID, slot(testworld.Tomorrow, "10:00", "10:30")), 201, "")
	byProvider := call(w.Owner, "POST", fmt.Sprintf("/bookings/%v/cancel", second["id"]), map[string]any{"reason": "tutup"}, 200, "")
	if byProvider["cancelled_by"] != "provider" || byProvider["terms"] != nil {
		t.Fatalf("cancelled by provider = %v", byProvider)
	}

	for query, want := range map[string]float64{"": 2, "?scope=past": 2, "?scope=upcoming": 0} {
		status, out := w.Call(w.Customer, "GET", "/bookings"+query, nil)
		if status != 200 || out["pagination"].(map[string]any)["total"] != want {
			t.Errorf("GET /bookings%s = %d %v, want %v", query, status, out["pagination"], want)
		}
	}
	call(w.Customer, "GET", "/bookings?scope=nope", nil, 400, "invalid_request")

	base := "/providers/" + w.Provider.ID
	for _, tt := range []struct {
		user *models.User
		path string
		want int
	}{{w.Owner, base + "/bookings", 200}, {w.Owner, base + "/bookings?status=cancelled", 200}, {w.Owner, base + "/bookings?status=nope", 400},
		{w.Owner, base + "/bookings?from=nope", 400}, {stranger, base + "/bookings", 403}, {stranger, base + "/bookings/1", 403}} {
		if status, out := w.Call(tt.user, http.MethodGet, tt.path, nil); status != tt.want {
			t.Errorf("GET %s = %d %v, want %d", tt.path, status, out, tt.want)
		}
	}
}

func TestManualBookings(t *testing.T) {
	w := testworld.New(t)
	stranger := testutil.CreateUser(t, w.DB, "user")
	base := "/providers/" + w.Provider.ID + "/bookings"
	input := func(date, start string, more ...any) map[string]any {
		out := map[string]any{"service_id": w.Paid.ID, "date": date, "start_time": start, "customer_name": "Walk-in"}
		for i := 0; i < len(more); i += 2 {
			out[more[i].(string)] = more[i+1]
		}
		return out
	}
	call := func(user *models.User, method, path string, payload any, want int, code string) map[string]any {
		t.Helper()
		status, out := w.Call(user, method, path, payload)
		if status != want || (code != "" && out["code"] != code) {
			t.Fatalf("%s %s %v = %d %v, want %d %s", method, path, payload, status, out, want, code)
		}
		b, _ := out["booking"].(map[string]any)
		return b
	}

	// Opening hours and notice do not bind the provider: 07:00 today has even
	// passed already. Another booking does.
	early := call(w.Owner, "POST", base, input(testworld.Today, "07:00"), 201, "")
	if early["source"] != "manual" || early["status"] != "confirmed" || early["payment_status"] != "not_required" || early["price"] != 150000.0 || early["end_time"] != "08:00" {
		t.Fatalf("manual booking = %v", early)
	}
	w.Book(w.Paid, testworld.Tomorrow, "10:00")
	call(w.Owner, "POST", base, input(testworld.Tomorrow, "10:30"), 409, "slot_taken")
	custom := call(w.Owner, "POST", base, input(testworld.Tomorrow, "11:00", "duration", 90, "price", 0, "customer_phone", "0812 3456 789"), 201, "")
	if custom["end_time"] != "12:30" || custom["price"] != 0.0 {
		t.Fatalf("custom booking = %v", custom)
	}
	if got := w.Slots(w.Paid, testworld.Tomorrow); slices.Contains(got, "11:00") || slices.Contains(got, "12:00") || !slices.Contains(got, "13:00") {
		t.Fatalf("slots next to a manual booking = %v", got)
	}
	for _, bad := range []struct {
		body map[string]any
		want int
		code string
	}{
		{input("2030-01-06", "10:00"), 400, "date_out_of_range"}, {input("2032-01-06", "10:00"), 400, "date_out_of_range"}, {input(testworld.Tomorrow, "23:30"), 400, "invalid_slot"},
		{input(testworld.Tomorrow, "25:00"), 400, "invalid_request"}, {input("besok", "10:00"), 400, "invalid_request"}, {input(testworld.Tomorrow, "15:00", "customer_name", " "), 400, "validation_failed"},
		{input(testworld.Tomorrow, "15:00", "customer_phone", "=1+1"), 400, "validation_failed"}, {input(testworld.Tomorrow, "15:00", "service_id", stranger2ID), 404, "service_not_found"},
	} {
		call(w.Owner, "POST", base, bad.body, bad.want, bad.code)
	}
	call(stranger, "POST", base, input(testworld.Tomorrow, "15:00"), 403, "")

	path := fmt.Sprintf("%s/%v", base, custom["id"])
	moved := call(w.Owner, "PUT", path, map[string]any{"date": testworld.NextWeek, "start_time": "19:00"}, 200, "")
	if moved["booking_date"] != testworld.NextWeek || moved["end_time"] != "20:30" {
		t.Fatalf("moved = %v", moved)
	}
	online := w.BookPaid(testworld.NextWeek, "10:00")
	call(w.Owner, "PUT", path, map[string]any{"date": testworld.NextWeek, "start_time": "10:30"}, 409, "slot_taken")
	call(w.Owner, "PUT", fmt.Sprintf("%s/%d", base, online.ID), map[string]any{"date": testworld.NextWeek, "start_time": "15:00"}, 409, "booking_not_reschedulable")
	call(w.Owner, "GET", path, nil, 200, "")

	// Somebody else's booking is not reachable through one's own business.
	other := testutil.CreateProvider(t, w.DB, stranger.ID)
	call(stranger, "GET", fmt.Sprintf("/providers/%s/bookings/%v", other.ID, custom["id"]), nil, 404, "booking_not_found")

	call(w.Owner, "POST", fmt.Sprintf("/bookings/%v/cancel", custom["id"]), map[string]any{"reason": "batal"}, 200, "")
	if refunds := w.Mails(models.NotificationTypeBookingCancellationCustomer); refunds != 0 {
		t.Error("a walk-in customer without an account was notified")
	}
}

const stranger2ID = "00000000-0000-0000-0000-000000000000"

func TestProviderBookingFilters(t *testing.T) {
	w := testworld.New(t)
	in := w.Input(w.Paid, testworld.Tomorrow, "10:00")
	in.CustomerName, in.Phone = "Rahmat 100%", "081299998888"
	if _, err := w.Bookings.Create(w.Ctx, in); err != nil {
		t.Fatal(err)
	}
	w.Book(w.Free, testworld.Tomorrow, "14:00")
	w.Book(w.Free, testworld.NextWeek, "09:00")
	day := func(s string) *time.Time { return new(testutil.MustDate(t, s)) }
	for name, tc := range map[string]struct {
		filter booking.ProviderFilter
		want   int64
	}{
		"everything": {booking.ProviderFilter{}, 3},
		"name":       {booking.ProviderFilter{Query: "rahmat"}, 1},
		"percent":    {booking.ProviderFilter{Query: "%"}, 1},
		"phone":      {booking.ProviderFilter{Query: "9999"}, 1},
		"service":    {booking.ProviderFilter{Query: w.Free.Name}, 2},
		"range":      {booking.ProviderFilter{From: day(testworld.Tomorrow), To: day(testworld.Tomorrow)}, 2},
		"status":     {booking.ProviderFilter{Status: models.BookingStatusPending}, 1},
		"combined":   {booking.ProviderFilter{Status: models.BookingStatusPending, From: day(testworld.NextWeek)}, 0},
	} {
		tc.filter.Page, tc.filter.Limit = 1, 10
		if _, total, err := w.Bookings.ListForProvider(w.Ctx, w.Provider.ID, tc.filter); err != nil || total != tc.want {
			t.Errorf("%s: %d bookings, %v; want %d", name, total, err, tc.want)
		}
	}
	calendar, _, err := w.Bookings.ListForProvider(w.Ctx, w.Provider.ID, booking.ProviderFilter{From: day(testworld.Today), Page: 1, Limit: 10})
	if err != nil || !calendar[0].StartsAt.Before(calendar[2].StartsAt) {
		t.Errorf("the calendar is not in order: %v", err)
	}
}

func TestReviewRequests(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Free, testworld.Today, "10:00")
	forgotten := w.Book(w.Free, testworld.Today, "11:00")
	missed := w.Book(w.Free, testworld.Today, "12:00")
	w.Clock.Advance(5 * time.Hour)
	for id, status := range map[uint]string{b.ID: models.BookingStatusCompleted, missed.ID: models.BookingStatusNoShow} {
		if err := w.Bookings.Close(w.Ctx, id, status); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.Mails(models.NotificationTypeReviewRequest); n != 1 {
		t.Fatalf("%d review requests, want 1", n)
	}
	w.Clock.Advance(26 * time.Hour)
	w.Run(w.Bookings.Housekeep)
	w.Run(w.Bookings.Housekeep)
	w.Expect(forgotten, models.BookingStatusCompleted, models.BookingPaymentNotRequired)
	if n := w.Mails(models.NotificationTypeReviewRequest); n != 2 {
		t.Fatalf("%d review requests, want 2", n)
	}
}
