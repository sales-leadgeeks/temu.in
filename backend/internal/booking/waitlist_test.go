package booking_test

import (
	"fmt"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

// fullDay books every free time of tomorrow and returns those bookings.
func fullDay(t *testing.T, w *testworld.World) []*models.Booking {
	t.Helper()
	var out []*models.Booking
	for _, start := range w.Slots(w.Free, testworld.Tomorrow) {
		in := w.Input(w.Free, testworld.Tomorrow, start)
		in.UserID = testutil.CreateUser(t, w.DB, "user").ID
		b, err := w.Bookings.Create(w.Ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	return out
}

func wait(t *testing.T, w *testworld.World, u *models.User, change ...func(*booking.WaitInput)) *models.WaitlistEntry {
	t.Helper()
	in := booking.WaitInput{UserID: u.ID, ProviderID: w.Provider.ID, ServiceID: w.Free.ID, Date: testutil.MustDate(t, testworld.Tomorrow), From: testutil.MustClock(t, "00:00"), To: models.EndOfDayClock}
	for _, c := range change {
		c(&in)
	}
	e, err := w.Bookings.JoinWaitlist(w.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func entry(t *testing.T, w *testworld.World, e *models.WaitlistEntry) models.WaitlistEntry {
	t.Helper()
	var out models.WaitlistEntry
	if err := w.DB.First(&out, e.ID).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func cancelled(t *testing.T, w *testworld.World, b *models.Booking) {
	t.Helper()
	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
}

func TestFreedTimeGoesToTheFirstWhoWaits(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	first, second := testutil.CreateUser(t, w.DB, "user"), testutil.CreateUser(t, w.DB, "user")
	a, b := wait(t, w, first), wait(t, w, second)

	cancelled(t, w, day[3])
	got := entry(t, w, a)
	if got.Status != models.WaitlistOffered || entry(t, w, b).Status != models.WaitlistWaiting {
		t.Fatalf("after a cancellation: %s and %s", got.Status, entry(t, w, b).Status)
	}
	offer := w.Reload(&models.Booking{ID: *got.BookingID})
	if !offer.IsOffer || !offer.StartsAt.Equal(day[3].StartsAt) || !offer.ExpiresAt.Equal(w.Clock.Now().Add(30*time.Minute)) {
		t.Fatalf("offer = %+v", offer)
	}
	if w.Mails(models.NotificationTypeWaitlistOffer) != 1 || len(w.Slots(w.Free, testworld.Tomorrow)) != 0 {
		t.Error("the offer was not announced, or the time is public")
	}
	// Nobody else can take it, and it is not a booking to pay for yet.
	for name, u := range map[string]*models.User{"somebody else": second, "a stranger": w.Customer} {
		_, err := w.Bookings.Claim(w.Ctx, offer.ID, u.ID)
		testworld.WantErr(t, name, err, booking.ErrNotFound)
	}
	_, err := w.Bookings.Pay(w.Ctx, offer.ID, first.ID)
	testworld.WantErr(t, "pay before accepting", err, booking.ErrNotPayable)

	// Unanswered, it goes to the next one.
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	_, err = w.Bookings.Claim(w.Ctx, offer.ID, first.ID)
	testworld.WantErr(t, "accept too late", err, booking.ErrNotAnOffer)
	next := entry(t, w, b)
	if entry(t, w, a).Status != models.WaitlistMissed || next.Status != models.WaitlistOffered {
		t.Fatalf("after the offer ended: %s and %s", entry(t, w, a).Status, next.Status)
	}
	claimed, err := w.Bookings.Claim(w.Ctx, *next.BookingID, second.ID)
	if err != nil || claimed.Status != models.BookingStatusConfirmed || claimed.IsOffer || entry(t, w, b).Status != models.WaitlistAccepted {
		t.Fatalf("claimed = %+v %v", claimed, err)
	}
	if w.Mails(models.NotificationTypeBookingExpired) != 0 || w.Mails(models.NotificationTypeBookingConfirmationCustomer) != int64(len(day)+1) {
		t.Error("wrong messages around the offer")
	}
}

func TestDeclinedOfferGoesOn(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	first, second := testutil.CreateUser(t, w.DB, "user"), testutil.CreateUser(t, w.DB, "user")
	a, b := wait(t, w, first), wait(t, w, second)
	cancelled(t, w, day[0])
	mails := w.Mails(models.NotificationTypeBookingCancellationProvider)
	if err := w.Bookings.LeaveWaitlist(w.Ctx, a.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if entry(t, w, a).Status != models.WaitlistLeft || entry(t, w, b).Status != models.WaitlistOffered {
		t.Fatalf("after declining: %s and %s", entry(t, w, a).Status, entry(t, w, b).Status)
	}
	if w.Mails(models.NotificationTypeBookingCancellationProvider) != mails {
		t.Error("the provider heard about an offer nobody accepted")
	}
	testworld.WantErr(t, "leave twice", w.Bookings.LeaveWaitlist(w.Ctx, a.ID, first.ID), booking.ErrWaitlistNotFound)
	testworld.WantErr(t, "leave for somebody else", w.Bookings.LeaveWaitlist(w.Ctx, b.ID, first.ID), booking.ErrWaitlistNotFound)
}

func TestPaidOfferGetsAFullHold(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	u := testutil.CreateUser(t, w.DB, "user")
	e := wait(t, w, u, func(in *booking.WaitInput) { in.ServiceID = w.Paid.ID })
	cancelled(t, w, day[4]) // 11:00, half an hour is too short
	if entry(t, w, e).Status != models.WaitlistWaiting {
		t.Fatal("offered a time that is too short")
	}
	cancelled(t, w, day[5])
	got := entry(t, w, e)
	if got.Status != models.WaitlistOffered {
		t.Fatal("two free halves make an hour")
	}
	w.Clock.Advance(20 * time.Minute)
	b, err := w.Bookings.Claim(w.Ctx, *got.BookingID, u.ID)
	if err != nil || b.Payment == nil || b.Payment.RedirectURL == "" || !b.ExpiresAt.Equal(w.Clock.Now().Add(30*time.Minute)) {
		t.Fatalf("claimed = %+v %v", b, err)
	}
	_, err = w.Bookings.Claim(w.Ctx, b.ID, u.ID)
	testworld.WantErr(t, "accept twice", err, booking.ErrNotAnOffer)
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
}

func TestWaitlistWishes(t *testing.T) {
	w := testworld.New(t)
	people := team(t, w, "Budi")
	day := fullDay(t, w)
	day = append(day, fullDay(t, w)...) // the second person
	afternoon := testutil.CreateUser(t, w.DB, "user")
	budi := testutil.CreateUser(t, w.DB, "user")
	a := wait(t, w, afternoon, func(in *booking.WaitInput) {
		in.From, in.To = testutil.MustClock(t, "14:00"), testutil.MustClock(t, "15:00")
	})
	b := wait(t, w, budi, func(in *booking.WaitInput) { in.StaffID = people[1].ID })
	free := func(start string, m *models.Staff) {
		t.Helper()
		i := slices.IndexFunc(day, func(b *models.Booking) bool {
			return b.StartTime.Format("15:04") == start && b.StaffID == m.ID
		})
		cancelled(t, w, day[i])
	}
	free("10:00", people[0])
	if entry(t, w, a).Status != models.WaitlistWaiting || entry(t, w, b).Status != models.WaitlistWaiting {
		t.Fatal("offered a time or person nobody asked for")
	}
	free("14:30", people[0])
	free("15:00", people[1])
	if entry(t, w, a).Status != models.WaitlistOffered || entry(t, w, b).Status != models.WaitlistOffered {
		t.Fatalf("not offered: %s and %s", entry(t, w, a).Status, entry(t, w, b).Status)
	}
	if got := w.Reload(&models.Booking{ID: *entry(t, w, b).BookingID}); got.StaffID != people[1].ID {
		t.Error("the offer is with another person")
	}
}

func TestJoiningAWaitlist(t *testing.T) {
	w := testworld.New(t)
	join := func(change func(*booking.WaitInput)) error {
		in := booking.WaitInput{UserID: w.Customer.ID, ProviderID: w.Provider.ID, ServiceID: w.Free.ID, Date: testutil.MustDate(t, testworld.Tomorrow), From: testutil.MustClock(t, "00:00"), To: models.EndOfDayClock}
		change(&in)
		_, err := w.Bookings.JoinWaitlist(w.Ctx, in)
		return err
	}
	same := func(*booking.WaitInput) {}
	testworld.WantErr(t, "a day with free times", join(same), booking.ErrWaitlistNotNeeded)
	// A day off counts as full: the provider may still open it.
	for i := range 6 {
		date := testutil.MustDate(t, testworld.NextWeek).AddDate(0, 0, i)
		if _, err := w.Availability.AddExceptions(w.Ctx, w.Provider, availability.Exception{Date: date.Format("2006-01-02")}); err != nil {
			t.Fatal(err)
		}
		err := join(func(in *booking.WaitInput) { in.Date = date })
		if i < 5 && err != nil {
			t.Fatal(err)
		}
		if i == 5 {
			testworld.WantErr(t, "a sixth wish", err, booking.ErrTooManyWaiting)
		}
	}
	other := testutil.CreateUser(t, w.DB, "user")
	on := func(change func(*booking.WaitInput)) func(*booking.WaitInput) {
		return func(in *booking.WaitInput) {
			in.UserID, in.Date = other.ID, testutil.MustDate(t, testworld.NextWeek)
			change(in)
		}
	}
	if err := join(on(same)); err != nil {
		t.Fatal(err)
	}
	testworld.WantErr(t, "twice", join(on(same)), booking.ErrAlreadyWaiting)
	testworld.WantErr(t, "yesterday", join(on(func(in *booking.WaitInput) { in.Date = in.Date.AddDate(0, 0, -30) })), booking.ErrWaitlistDate)
	testworld.WantErr(t, "too far", join(on(func(in *booking.WaitInput) { in.Date = in.Date.AddDate(0, 0, 90) })), booking.ErrWaitlistDate)
	testworld.WantErr(t, "unknown service", join(on(func(in *booking.WaitInput) { in.ServiceID = w.Provider.ID })), booking.ErrServiceUnavailable)
	testworld.WantErr(t, "unknown person", join(on(func(in *booking.WaitInput) { in.StaffID = w.Provider.ID })), availability.ErrStaffNotFound)
	w.DB.Model(other).Update("is_verified", false)
	testworld.WantErr(t, "unverified", join(on(same)), booking.ErrEmailNotVerified)

	// Opening the day after all is found by the job, without any cancellation.
	w.DB.Exec("DELETE FROM availability_exceptions WHERE date = ?", testworld.NextWeek)
	w.Run(w.Bookings.OfferFreeTimes)
	var offered int64
	w.DB.Model(&models.WaitlistEntry{}).Where("status = ?", models.WaitlistOffered).Count(&offered)
	if offered != 2 {
		t.Errorf("%d offers after the day was opened, want 2", offered)
	}
	w.Clock.Advance(15 * 24 * time.Hour)
	w.Run(w.Bookings.OfferFreeTimes)
	var waiting int64
	if w.DB.Model(&models.WaitlistEntry{}).Where("status = ?", models.WaitlistWaiting).Count(&waiting); waiting != 0 {
		t.Errorf("%d entries still wait for days that have passed", waiting)
	}
}

// Several replicas offer at the same time as others book: every time is given
// once.
func TestOffersUnderLoad(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	for range 6 {
		wait(t, w, testutil.CreateUser(t, w.DB, "user"))
	}
	w.DB.Model(&models.Booking{}).Where("id IN ?", []uint{day[2].ID, day[3].ID, day[4].ID}).Update("status", models.BookingStatusCancelled)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := w.Bookings.OfferFreeTimes(w.Ctx); err != nil {
				t.Error(err)
			}
		})
		u := testutil.CreateUser(t, w.DB, "user")
		wg.Go(func() {
			in := w.Input(w.Free, testworld.Tomorrow, "10:00")
			in.UserID = u.ID
			_, _ = w.Bookings.Create(w.Ctx, in)
		})
	}
	wg.Wait()
	var held int64
	w.DB.Model(&models.Booking{}).Where("booking_date = ? AND status IN ?", testworld.Tomorrow, models.SlotHoldingStatuses).Count(&held)
	if int(held) != len(day) {
		t.Errorf("%d times are taken, want %d", held, len(day))
	}
	var offers, linked int64
	w.DB.Model(&models.Booking{}).Where("is_offer AND status = 'pending'").Count(&offers)
	w.DB.Model(&models.WaitlistEntry{}).Where("status = ?", models.WaitlistOffered).Count(&linked)
	if offers != linked || offers == 0 {
		t.Errorf("%d offers and %d entries with an offer", offers, linked)
	}
}

// Nobody has to answer at three in the morning.
func TestNightOffersStayOpenUntilTheMorning(t *testing.T) {
	w := testworld.New(t)
	fullDay(t, w)
	e := wait(t, w, testutil.CreateUser(t, w.DB, "user"))
	w.Clock.Advance(15 * time.Hour) // 23:00 in Jakarta
	w.DB.Exec("UPDATE bookings SET status = 'cancelled' WHERE start_time >= '12:00'")
	w.Run(w.Bookings.OfferFreeTimes)
	offer := w.Reload(&models.Booking{ID: *entry(t, w, e).BookingID})
	if got := offer.ExpiresAt.Sub(w.Clock.Now()); got != 9*time.Hour {
		t.Errorf("the offer is open for %s, want until 08:00", got)
	}
}

func TestWaitlistEndpoints(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	body := map[string]any{"provider_id": w.Provider.ID, "service_id": w.Free.ID, "date": testworld.Tomorrow, "from_time": "09:00", "to_time": "24:00"}
	for name, bad := range map[string][2]string{"times": {"to_time", "08:00"}, "clock": {"from_time", "x"}, "date": {"date", "besok"}, "provider": {"provider_id", "x"}} {
		in := map[string]any{}
		for k, v := range body {
			in[k] = v
		}
		in[bad[0]] = bad[1]
		if code, _ := w.Call(w.Customer, "POST", "/waitlist", in); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	code, got := w.Call(w.Customer, "POST", "/waitlist", body)
	e, _ := got["entry"].(map[string]any)
	if code != 201 || e["status"] != "waiting" || e["to_time"] != "24:00" || e["provider_slug"] != w.Provider.Slug {
		t.Fatalf("join = %d %v", code, got)
	}
	if code, got := w.Call(w.Owner, "GET", "/providers/"+w.Provider.ID+"/waitlist", nil); code != 200 || got["entries"].([]any)[0].(map[string]any)["customer_name"] != w.Customer.Name {
		t.Errorf("owner's view = %d %v", code, got)
	}
	if code, _ := w.Call(w.Customer, "GET", "/providers/"+w.Provider.ID+"/waitlist", nil); code != 403 {
		t.Errorf("a customer sees who waits: %d", code)
	}
	cancelled(t, w, day[0])
	_, got = w.Call(w.Customer, "GET", "/waitlist", nil)
	id := got["entries"].([]any)[0].(map[string]any)["booking_id"].(float64)
	code, got = w.Call(w.Customer, "POST", fmt.Sprintf("/bookings/%.0f/claim", id), nil)
	if b, _ := got["booking"].(map[string]any); code != 200 || b["status"] != "confirmed" || b["is_offer"] != false {
		t.Errorf("claim = %d %v", code, got)
	}
	for _, id := range []string{"x", "999", strconv.Itoa(int(e["id"].(float64)))} {
		if code, _ := w.Call(w.Customer, "DELETE", "/waitlist/"+id, nil); code != 404 {
			t.Errorf("leave %s = %d, want 404", id, code)
		}
	}
}
