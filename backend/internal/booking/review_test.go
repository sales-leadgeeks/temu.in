package booking_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

// mail returns the data of the newest message of a kind.
func mail(t *testing.T, w *testworld.World, kind string) map[string]string {
	t.Helper()
	var n models.Notification
	if err := w.DB.Where("type = ?", kind).Order("id DESC").First(&n).Error; err != nil {
		t.Fatalf("%s: %v", kind, err)
	}
	var data map[string]string
	if err := json.Unmarshal([]byte(n.Payload), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// The first payment of a series decides about all of it, even when it is only
// noticed while the hold is being ended.
func TestSeriesPaidInTheLastMoment(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Gateway.SetStatus(first.Payment.OrderID, "settlement", "qris"); err != nil { // no webhook
		t.Fatal(err)
	}
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	want := []string{"01-08 10:00 confirmed", "01-15 10:00 pending", "01-22 10:00 pending", "01-29 10:00 pending"}
	if got := days(series(t, w, first)); !slices.Equal(got, want) {
		t.Errorf("series = %v", got)
	}
}

// Midtrans was unreachable when the hold ended, and one of the later dates has
// gone to somebody else since.
func TestSeriesPaidLateComesBack(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	all := series(t, w, first)
	cancelled(t, w, &all[3]) // the customer drops the last one before paying
	w.Gateway.SetFailures(fakemidtrans.Failures{Status: 500})
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	if got := series(t, w, first)[1]; got.Status != models.BookingStatusExpired {
		t.Fatalf("second = %s", got.Status)
	}
	if m := mail(t, w, models.NotificationTypeBookingExpired); m["also"] != "2030-01-15,2030-01-22" {
		t.Errorf("the message about the end does not name the other dates: %v", m)
	}
	in := w.Input(w.Paid, "2030-01-15", "10:00")
	in.UserID = testutil.CreateUser(t, w.DB, "user").ID
	if _, err := w.Bookings.Create(w.Ctx, in); err != nil {
		t.Fatal(err)
	}
	w.Gateway.SetFailures(fakemidtrans.Failures{})
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	want := []string{"01-08 10:00 confirmed", "01-15 10:00 expired", "01-22 10:00 pending", "01-29 10:00 cancelled"}
	if got := days(series(t, w, first)); !slices.Equal(got, want) {
		t.Errorf("series = %v", got)
	}
	if m := mail(t, w, models.NotificationTypeBookingConfirmationCustomer); m["also"] != "2030-01-22" {
		t.Errorf("the confirmation promises %q", m["also"])
	}
}

func TestPaidUpSeriesLeavesRoomForOtherBookings(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Bookings.Create(w.Ctx, w.Input(w.Paid, testworld.Tomorrow, "12:00")); err != nil {
		t.Fatalf("an unpaid series counts more than once: %v", err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	for _, start := range []string{"13:00", "14:00"} {
		if _, err := w.Bookings.Create(w.Ctx, w.Input(w.Paid, testworld.Tomorrow, start)); err != nil {
			t.Fatalf("at %s: %v", start, err)
		}
	}
	_, err = w.Bookings.Create(w.Ctx, w.Input(w.Paid, testworld.Tomorrow, "15:00"))
	testworld.WantErr(t, "a fourth unpaid booking", err, booking.ErrTooManyHolds)
}

// An offer made at night ends early enough for the business to prepare, and
// nobody can still be paying when the appointment has begun.
func TestOfferForEarlyMorning(t *testing.T) {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.MinNoticeMinutes = 120 })
	day := fullDay(t, w)
	u := testutil.CreateUser(t, w.DB, "user")
	e := wait(t, w, u, func(in *booking.WaitInput) { in.ServiceID = w.Paid.ID })
	w.Clock.Advance(day[0].StartsAt.Add(-10 * time.Hour).Sub(w.Clock.Now())) // 23:00
	cancelled(t, w, day[0])
	cancelled(t, w, day[1])
	got := entry(t, w, e)
	if got.BookingID == nil {
		t.Fatal("not offered")
	}
	offer := w.Reload(&models.Booking{ID: *got.BookingID})
	if latest := offer.StartsAt.Add(-2 * time.Hour); !offer.ExpiresAt.Equal(latest) {
		t.Fatalf("offer until %s, want %s", offer.ExpiresAt, latest)
	}
	w.Clock.Advance(offer.ExpiresAt.Sub(w.Clock.Now()))
	_, err := w.Bookings.Claim(w.Ctx, offer.ID, u.ID)
	testworld.WantErr(t, "accept without notice", err, booking.ErrNotAnOffer)
}

func TestHoldEndsWithTheStart(t *testing.T) {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.MinNoticeMinutes = 0 })
	w.Clock.Advance(testutil.MustDate(t, testworld.Tomorrow).Add(3*time.Hour - 20*time.Minute).Sub(w.Clock.Now())) // 09:40 WIB
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	if !b.ExpiresAt.Equal(b.StartsAt) || !b.Payment.ExpiresAt.Equal(b.StartsAt) {
		t.Errorf("payable until %s and %s, starts %s", b.ExpiresAt, b.Payment.ExpiresAt, b.StartsAt)
	}
}

// People who cannot be served hold nobody up, however many they are.
func TestLongWaitlist(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	for i := range 60 {
		u := testutil.CreateUser(t, w.DB, "user")
		wait(t, w, u, func(in *booking.WaitInput) {
			in.From = testutil.MustClock(t, fmt.Sprintf("%d:00", 20+i%2))
		})
	}
	e := wait(t, w, testutil.CreateUser(t, w.DB, "user"))
	cancelled(t, w, day[3])
	if got := entry(t, w, e); got.Status != models.WaitlistOffered {
		t.Errorf("entry 61 = %s", got.Status)
	}
}

func TestSuspendedBusinessGetsNoMoreMoney(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	day := fullDay(t, w)
	u := testutil.CreateUser(t, w.DB, "user")
	e := wait(t, w, u)
	cancelled(t, w, day[3])
	offer := entry(t, w, e).BookingID
	w.DB.Model(&models.ServiceProvider{}).Where("id = ?", w.Provider.ID).Update("status", models.ProviderSuspended)

	_, err = w.Bookings.Claim(w.Ctx, *offer, u.ID)
	testworld.WantErr(t, "accept an offer", err, booking.ErrProviderUnavailable)
	second := series(t, w, first)[1]
	w.Clock.Advance(second.ExpiresAt.Add(-24 * time.Hour).Sub(w.Clock.Now()))
	if err := w.Outbox.EnqueuePaymentReminders(w.DB, w.Clock.Now()); err != nil {
		t.Fatal(err)
	}
	if w.Mails(models.NotificationTypePaymentDue) != 0 {
		t.Error("reminded a customer to pay a suspended business")
	}
	_, err = w.Bookings.Pay(w.Ctx, second.ID, w.Customer.ID)
	testworld.WantErr(t, "pay", err, booking.ErrProviderUnavailable)
}

// A cancelled time is offered before anything slow happens.
func TestOfferDoesNotWaitForMidtrans(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	if _, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID); err != nil {
		t.Fatal(err)
	}
	fullDay(t, w)
	e := wait(t, w, testutil.CreateUser(t, w.DB, "user"))
	w.Gateway.SetHang(700 * time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x") }()
	time.Sleep(350 * time.Millisecond)
	if got := entry(t, w, e); got.Status != models.WaitlistOffered {
		t.Errorf("while Midtrans is slow the entry is %s", got.Status)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestFailedBookingKeepsThePlaceInLine(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	u := w.Customer
	e := wait(t, w, u, func(in *booking.WaitInput) { in.ServiceID = w.Paid.ID; in.To = testutil.MustClock(t, "12:00") })
	w.DB.Model(&models.Booking{}).Where("id IN ?", []uint{day[14].ID, day[15].ID}).Update("status", models.BookingStatusCancelled) // 16:00, too late for them
	last := w.Book(w.Paid, testworld.Tomorrow, "16:00")
	cancelled(t, w, day[0])
	cancelled(t, w, day[1])
	if got := entry(t, w, e); got.Status != models.WaitlistWaiting {
		t.Fatalf("while another time is being paid the entry is %s", got.Status)
	}
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	if got := entry(t, w, e); got.Status != models.WaitlistOffered {
		t.Fatalf("after the payment failed the entry is %s", got.Status)
	}
	// A booking that is paid ends the wait.
	other := testutil.CreateUser(t, w.DB, "user")
	e = wait(t, w, other, func(in *booking.WaitInput) { in.ServiceID = w.Paid.ID; in.To = testutil.MustClock(t, "12:00") })
	in := w.Input(w.Paid, testworld.Tomorrow, "16:00")
	in.UserID = other.ID
	b, err := w.Bookings.Create(w.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	if got := entry(t, w, e); got.Status != models.WaitlistAccepted {
		t.Errorf("with an appointment the entry is %s", got.Status)
	}
	w.Expect(last, models.BookingStatusExpired, models.BookingPaymentPending)
}

// Paying once and taking the money back must not keep a calendar full.
func TestCancellingThePaidPartReleasesTheRest(t *testing.T) {
	for _, by := range []string{models.CancelledByCustomer, models.CancelledByProvider} {
		w := seriesWorld(t)
		in := w.Input(w.Paid, "2030-01-15", "10:00")
		in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 7), in.Date.AddDate(0, 0, 14)}}
		first, err := w.Bookings.Create(w.Ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		w.Pay(first.Payment.OrderID, "settlement", "qris")
		if err := w.Bookings.Cancel(w.Ctx, first.ID, by, "x"); err != nil {
			t.Fatal(err)
		}
		w.Clock.Advance(31 * time.Minute)
		w.Run(w.Bookings.ExpireHolds)
		want := models.BookingStatusExpired
		if by == models.CancelledByProvider {
			want = models.BookingStatusPending // not the customer's doing
		}
		for _, b := range series(t, w, first)[1:] {
			if b.Status != want {
				t.Errorf("cancelled by %s: %s is %s, want %s", by, b.BookingDate.Format("01-02"), b.Status, want)
			}
		}
		if told := mail(t, w, models.NotificationTypeBookingCancellationCustomer)["released"] != ""; told != (by == models.CancelledByCustomer) {
			t.Errorf("cancelled by %s: told about the others = %v", by, told)
		}
	}
}

func TestOwnerSeesNoPhoneBeforeAnOfferIsAccepted(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	u := testutil.CreateUser(t, w.DB, "user")
	w.DB.Model(u).Update("phone", "081234567890")
	e := wait(t, w, u)
	cancelled(t, w, day[3])
	id := *entry(t, w, e).BookingID
	if b := w.Reload(&models.Booking{ID: id}); b.CustomerPhone != "" || b.CustomerName == "" {
		t.Errorf("offer shows %q %q", b.CustomerName, b.CustomerPhone)
	}
	if b, err := w.Bookings.Claim(w.Ctx, id, u.ID); err != nil || b.CustomerPhone != "081234567890" {
		t.Errorf("after accepting: %+v %v", b, err)
	}
}

// A payment attempt that is over does not send the customer to a dead page while
// the booking is still held.
func TestNewAttemptRightAfterTheOldOne(t *testing.T) {
	w := seriesWorld(t)
	in := w.Input(w.Paid, testworld.Tomorrow, "10:00")
	in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 21)}}
	first, err := w.Bookings.Create(w.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	second := series(t, w, first)[1]
	one, err := w.Bookings.Pay(w.Ctx, second.ID, w.Customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(24*time.Hour + time.Second)
	two, err := w.Bookings.Pay(w.Ctx, second.ID, w.Customer.ID)
	if err != nil || two.Payment.OrderID == one.Payment.OrderID || !two.Payment.ExpiresAt.After(w.Clock.Now()) {
		t.Fatalf("second attempt = %+v %v", two.Payment, err)
	}
	// Both are paid: one counts, the other goes back.
	w.Pay(two.Payment.OrderID, "settlement", "qris")
	w.Pay(one.Payment.OrderID, "settlement", "qris")
	w.Expect(two, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	if r := w.RefundsOf(two); len(r) != 1 || r[0].Amount != 150000 {
		t.Errorf("refunds = %+v", r)
	}
}

func TestProviderWhoCannotCome(t *testing.T) {
	w := testworld.New(t)
	day := fullDay(t, w)
	e := wait(t, w, testutil.CreateUser(t, w.DB, "user"))
	if err := w.Bookings.Cancel(w.Ctx, day[3].ID, models.CancelledByProvider, "sakit", booking.CancelOptions{CloseTime: true}); err != nil {
		t.Fatal(err)
	}
	if got := entry(t, w, e); got.Status != models.WaitlistWaiting || len(w.Slots(w.Free, testworld.Tomorrow)) != 0 {
		t.Fatalf("a closed time was given away: %s", got.Status)
	}
	// Taking back an offer keeps the customer's place and closes the time too.
	cancelled(t, w, day[4])
	if err := w.Bookings.Cancel(w.Ctx, *entry(t, w, e).BookingID, models.CancelledByProvider, "sakit"); err != nil {
		t.Fatal(err)
	}
	if got := entry(t, w, e); got.Status != models.WaitlistWaiting || got.BookingID != nil {
		t.Fatalf("after the offer was taken back: %+v", got)
	}
	cancelled(t, w, day[5])
	if got := entry(t, w, e); got.Status != models.WaitlistOffered {
		t.Errorf("the next time was not offered: %s", got.Status)
	}
}

func TestMoveLeavesTimeToPay(t *testing.T) {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.AllowSeries = true; p.CancellationCutoffHours = 72 })
	in := w.Input(w.Paid, "2030-01-15", "10:00")
	in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 7)}}
	first, err := w.Bookings.Create(w.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	clock := testutil.MustClock
	if err := w.Bookings.Reschedule(w.Ctx, first.ID, w.Customer.ID, testutil.MustDate(t, "2030-01-21"), clock(t, "10:00"), clock(t, "11:00")); err != nil {
		t.Fatal(err)
	}
	// The second would be on the 9th, and due before today.
	err = w.Bookings.RescheduleFollowing(w.Ctx, first.ID, w.Customer.ID, testutil.MustDate(t, "2030-01-08"), clock(t, "10:00"), clock(t, "11:00"))
	if got := conflicts(t, err); len(got) != 1 || got[0].Date != "2030-01-09" || got[0].Code != availability.ErrSlotTooSoon.Code {
		t.Errorf("conflicts = %+v", got)
	}
}

func TestWhereASeriesCanMove(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1)
	if err != nil {
		t.Fatal(err)
	}
	free := func(following bool) string {
		p, q, err := w.Bookings.WhereTo(w.Ctx, first.ID, w.Customer.ID, following)
		if err != nil {
			t.Fatal(err)
		}
		slots, err := w.Availability.Slots(w.Ctx, p, q, testutil.MustDate(t, "2030-01-15"))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range slots {
			out = append(out, s.StartTime)
		}
		return strings.Join(out, " ")
	}
	if one, all := free(false), free(true); strings.Contains(one, "10:00") || !strings.Contains(all, "10:00") {
		t.Errorf("a week later: alone %q, together %q", one, all)
	}
	_, _, err = w.Bookings.WhereTo(w.Ctx, first.ID, w.Owner.ID, true)
	testworld.WantErr(t, "somebody else's booking", err, booking.ErrNotFound)
	// The person has left: anyone who does the service will do.
	person := testutil.FirstStaff(t, w.DB, w.Provider.ID)
	w.DB.Model(&models.Staff{}).Where("id = ?", person.ID).Update("is_active", false)
	if _, q, err := w.Bookings.WhereTo(w.Ctx, first.ID, w.Customer.ID, false); err != nil || q.StaffID != "" || q.ServiceID != w.Paid.ID {
		t.Errorf("query = %+v %v", q, err)
	}
}

// Only taking back money that was paid releases the rest of a series.
func TestDroppingAnUnpaidDateKeepsTheOthers(t *testing.T) {
	w := seriesWorld(t)
	in := w.Input(w.Paid, "2030-01-15", "10:00")
	in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 7), in.Date.AddDate(0, 0, 14)}}
	first, err := w.Bookings.Create(w.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	if err := w.Bookings.Cancel(w.Ctx, first.ID, models.CancelledByProvider, "sakit"); err != nil {
		t.Fatal(err)
	}
	all := series(t, w, first)
	cancelled(t, w, &all[1])
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	if got := series(t, w, first)[2]; got.Status != models.BookingStatusPending {
		t.Errorf("the third appointment is %s", got.Status)
	}
}

// Paying for one date while the paid first one is cancelled: whichever comes
// first, a series with something paid keeps its reservations.
func TestCancelWhileAnotherDateIsPaid(t *testing.T) {
	for range 8 {
		w := seriesWorld(t)
		in := w.Input(w.Paid, "2030-01-15", "10:00")
		in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 7), in.Date.AddDate(0, 0, 14)}}
		first, err := w.Bookings.Create(w.Ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		w.Pay(first.Payment.OrderID, "settlement", "qris")
		all := series(t, w, first)
		second, err := w.Bookings.Pay(w.Ctx, all[1].ID, w.Customer.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.Gateway.SetStatus(second.Payment.OrderID, "settlement", "qris"); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 2)
		go func() { done <- w.Bookings.Cancel(w.Ctx, first.ID, models.CancelledByCustomer, "x") }()
		go func() { _, err := w.Payments.Sync(w.Ctx, second.Payment.OrderID); done <- err }()
		if err := errors.Join(<-done, <-done); err != nil {
			t.Fatal(err)
		}
		third := series(t, w, first)[2]
		if third.Status != models.BookingStatusPending || !third.ExpiresAt.Equal(third.PaymentDue()) {
			t.Fatalf("the third appointment is %s until %s", third.Status, third.ExpiresAt)
		}
	}
}

func TestMessagesSayWhatHappenedToTheOtherDates(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	if state := mail(t, w, models.NotificationTypeBookingConfirmationProvider)["also_state"]; state != "reserved" {
		t.Errorf("a new series says %q", state)
	}
	w.Clock.Advance(-24 * time.Hour) // early enough for a refund
	if err := w.Bookings.Cancel(w.Ctx, first.ID, models.CancelledByCustomer, "x", booking.CancelOptions{Following: true}); err != nil {
		t.Fatal(err)
	}
	if state := mail(t, w, models.NotificationTypeBookingCancellationProvider)["also_state"]; state != "cancelled" {
		t.Errorf("a cancelled series says %q", state)
	}
	single := w.Book(w.Free, testworld.Tomorrow, "12:00")
	if m := mail(t, w, models.NotificationTypeBookingConfirmationCustomer); m["booking_id"] != fmt.Sprint(single.ID) || m["also_state"] != "" {
		t.Errorf("a single appointment says %v", m)
	}
}
