package booking_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func seriesWorld(t *testing.T) *testworld.World {
	return testworld.New(t, func(p *models.ServiceProvider) { p.AllowSeries = true })
}

// weekly books Tuesdays from tomorrow, the 8th, on.
func weekly(t *testing.T, w *testworld.World, service *models.Service, start string, weeks ...int) (*models.Booking, error) {
	t.Helper()
	in := w.Input(service, testworld.Tomorrow, start)
	in.Repeat = &booking.Repeat{EveryWeeks: 1}
	for _, n := range weeks {
		in.Repeat.Dates = append(in.Repeat.Dates, in.Date.AddDate(0, 0, 7*n))
	}
	return w.Bookings.Create(w.Ctx, in)
}

func series(t *testing.T, w *testworld.World, b *models.Booking) []models.Booking {
	t.Helper()
	all, err := w.Bookings.SeriesOf(w.Ctx, b.ID, w.Customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func days(all []models.Booking) (out []string) {
	for _, b := range all {
		out = append(out, fmt.Sprintf("%s %s %s", b.BookingDate.Format("01-02"), b.StartTime.Format("15:04"), b.Status))
	}
	return out
}

func conflicts(t *testing.T, err error) []booking.Conflict {
	t.Helper()
	var known *apierr.Error
	if !errors.Is(err, booking.ErrSeriesConflict) || !errors.As(err, &known) {
		t.Fatalf("err = %v, want a series conflict", err)
	}
	return known.Details.([]booking.Conflict)
}

func TestPaidSeries(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if first.Payment == nil || first.Payment.Amount != 150000 || w.Gateway.Creates() != 1 {
		t.Fatal("the first appointment has to be paid now, and only that one")
	}
	hold := w.Clock.Now().Add(30 * time.Minute)
	for _, b := range series(t, w, first) {
		if b.Status != models.BookingStatusPending || !b.ExpiresAt.Equal(hold) {
			t.Fatalf("before the first payment: %s until %s", b.Status, b.ExpiresAt)
		}
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	all := series(t, w, first)
	if want := []string{"01-08 10:00 confirmed", "01-15 10:00 pending", "01-22 10:00 pending"}; !slices.Equal(days(all), want) {
		t.Fatalf("series = %v", days(all))
	}
	second := all[1]
	if due := second.StartsAt.Add(-24 * time.Hour); !second.ExpiresAt.Equal(due) {
		t.Errorf("the second is held until %s, want %s", second.ExpiresAt, due)
	}
	if w.Mails(models.NotificationTypeBookingConfirmationCustomer) != 1 {
		t.Error("one confirmation is enough")
	}

	// The next one is paid later, in more than one try.
	b, err := w.Bookings.Pay(w.Ctx, second.ID, w.Customer.ID)
	if err != nil || !w.Gateway.Order(b.Payment.OrderID).ExpiresAt.Equal(w.Clock.Now().Add(24*time.Hour)) {
		t.Fatalf("pay the second: %v", err)
	}
	w.Pay(b.Payment.OrderID, "expire", "qris")
	if b, err = w.Bookings.Pay(w.Ctx, second.ID, w.Customer.ID); err != nil {
		t.Fatal(err)
	}
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)

	// The third is announced two days before its deadline and then released.
	remind := func() int64 {
		if err := w.Outbox.EnqueuePaymentReminders(w.DB, w.Clock.Now()); err != nil {
			t.Fatal(err)
		}
		return w.Mails(models.NotificationTypePaymentDue)
	}
	if remind() != 0 {
		t.Error("announced too early")
	}
	third := series(t, w, first)[2]
	w.Clock.Advance(third.ExpiresAt.Sub(w.Clock.Now()) - 47*time.Hour)
	if remind(); remind() != 1 {
		t.Errorf("%d messages about the payment, want 1", remind())
	}
	w.Clock.Advance(48 * time.Hour)
	w.Run(w.Bookings.ExpireHolds)
	if got := days(series(t, w, first)); got[2] != "01-22 10:00 expired" || w.Mails(models.NotificationTypeBookingExpired) != 1 {
		t.Errorf("unpaid: %v", got)
	}
}

func TestSeriesNobodyPaysFor(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Outbox.EnqueuePaymentReminders(w.DB, w.Clock.Now()); err != nil || w.Mails(models.NotificationTypePaymentDue) != 0 {
		t.Errorf("a payment reminder in the first half hour: %v", err)
	}
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	for _, b := range series(t, w, first) {
		if b.Status != models.BookingStatusExpired {
			t.Errorf("%s is %s", b.BookingDate, b.Status)
		}
	}
	if n := w.Mails(models.NotificationTypeBookingExpired); n != 1 {
		t.Errorf("%d messages about one series", n)
	}
	// Nothing stays reserved when the payment page cannot be opened either.
	w.Gateway.SetFailures(fakemidtrans.Failures{Create: 500})
	_, err = weekly(t, w, w.Paid, "12:00", 1)
	testworld.WantErr(t, "gateway down", err, payment.ErrUnavailable)
	var held int64
	if w.DB.Model(&models.Booking{}).Where("status = 'pending'").Count(&held); held != 0 {
		t.Errorf("%d appointments are still held", held)
	}
}

func TestFreeSeriesAndConflicts(t *testing.T) {
	w := seriesWorld(t)
	people := team(t, w, "Budi")
	taken := w.Input(w.Free, "2030-01-15", "10:00")
	for _, m := range people {
		taken.StaffID = m.ID
		if _, err := w.Bookings.Create(w.Ctx, taken); err != nil {
			t.Fatal(err)
		}
	}
	only := w.Input(w.Free, "2030-01-22", "10:00")
	only.StaffID = people[0].ID
	if _, err := w.Bookings.Create(w.Ctx, only); err != nil {
		t.Fatal(err)
	}
	mails := w.Mails(models.NotificationTypeBookingConfirmationCustomer)

	in := w.Input(w.Free, testworld.Tomorrow, "10:00")
	in.StaffID = people[0].ID
	seen, err := w.Bookings.PreviewSeries(w.Ctx, in, 1, 12)
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, o := range seen {
		codes = append(codes, o.Code)
	}
	// Sixty days ahead is the limit of the provider.
	if want := []string{"", "slot_taken", "slot_taken", "", "", "", "", "", "", "slot_too_far", "slot_too_far", "slot_too_far"}; !slices.Equal(codes, want) {
		t.Fatalf("preview = %q", codes)
	}
	got := conflicts(t, func() error { _, err := weekly(t, w, w.Free, "10:00", 1, 2); return err }())
	if len(got) != 1 || got[0] != (booking.Conflict{Date: "2030-01-15", Code: "slot_taken"}) {
		t.Fatalf("conflicts = %v", got)
	}
	b, err := weekly(t, w, w.Free, "10:00", 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	all := series(t, w, b)
	if want := []string{"01-08 10:00 confirmed", "01-22 10:00 confirmed", "01-29 10:00 confirmed"}; !slices.Equal(days(all), want) {
		t.Fatalf("series = %v", days(all))
	}
	// The same person as long as that works.
	if all[0].StaffID != all[2].StaffID || w.Mails(models.NotificationTypeBookingConfirmationCustomer) != mails+1 {
		t.Error("the series jumps between people, or sends a message for each date")
	}
}

func TestChangingTheRestOfASeries(t *testing.T) {
	w := seriesWorld(t)
	first, err := weekly(t, w, w.Paid, "10:00", 1, 2, 3)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(first.Payment.OrderID, "settlement", "qris")
	second := series(t, w, first)[1]
	b, err := w.Bookings.Pay(w.Ctx, second.ID, w.Customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(b.Payment.OrderID, "settlement", "qris")

	move := func(date, start, end string) error {
		return w.Bookings.RescheduleFollowing(w.Ctx, second.ID, w.Customer.ID, testutil.MustDate(t, date), testutil.MustClock(t, start), testutil.MustClock(t, end))
	}
	// One week later: each takes the place of the next one.
	if err := move("2030-01-22", "10:00", "11:00"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"01-08 10:00 confirmed", "01-22 10:00 confirmed", "01-29 10:00 pending", "02-05 10:00 pending"}; !slices.Equal(days(series(t, w, first)), want) {
		t.Fatalf("after moving: %v", days(series(t, w, first)))
	}
	if n := w.Mails(models.NotificationTypeBookingRescheduledCustomer); n != 1 {
		t.Errorf("%d messages about one move", n)
	}
	third := series(t, w, first)[2]
	if !third.ExpiresAt.Equal(third.StartsAt.Add(-24 * time.Hour)) {
		t.Error("the deadline did not move along")
	}
	// All or nothing.
	w.Book(w.Free, "2030-01-30", "13:00")
	if got := conflicts(t, move("2030-01-23", "13:00", "14:00")); len(got) != 1 || got[0].Date != "2030-01-30" {
		t.Fatalf("conflicts = %v", got)
	}
	if got := days(series(t, w, first)); got[1] != "01-22 10:00 confirmed" {
		t.Fatalf("a refused move changed something: %v", got)
	}

	if err := w.Bookings.Cancel(w.Ctx, second.ID, models.CancelledByCustomer, "pindah kota", booking.CancelOptions{Following: true}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"01-08 10:00 confirmed", "01-22 10:00 cancelled", "01-29 10:00 cancelled", "02-05 10:00 cancelled"}; !slices.Equal(days(series(t, w, first)), want) {
		t.Fatalf("after cancelling: %v", days(series(t, w, first)))
	}
	refunds := w.RefundsOf(b)
	if len(refunds) != 1 || refunds[0].Amount != 150000 || w.Mails(models.NotificationTypeBookingCancellationCustomer) != 1 {
		t.Errorf("refunds = %+v", refunds)
	}
	w.Expect(first, models.BookingStatusConfirmed, models.BookingPaymentPaid)
}

func TestSeriesRules(t *testing.T) {
	w := seriesWorld(t)
	for name, weeks := range map[string][]int{"nothing repeats": {}, "too many": {12}, "backwards": {2, 1}, "twice": {1, 1}} {
		_, err := weekly(t, w, w.Free, "10:00", weeks...)
		testworld.WantErr(t, name, err, booking.ErrSeriesDates)
	}
	in := w.Input(w.Free, testworld.Tomorrow, "10:00")
	in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 8)}}
	_, err := w.Bookings.Create(w.Ctx, in)
	testworld.WantErr(t, "another weekday", err, booking.ErrSeriesDates)
	in.Repeat = &booking.Repeat{EveryWeeks: 2, Dates: []time.Time{in.Date.AddDate(0, 0, 7)}}
	_, err = w.Bookings.Create(w.Ctx, in)
	testworld.WantErr(t, "a week in between", err, booking.ErrSeriesDates)
	w.DB.Model(w.Provider).Update("allow_series", false)
	_, err = weekly(t, w, w.Free, "10:00", 1)
	testworld.WantErr(t, "switched off", err, booking.ErrSeriesNotAllowed)
	_, err = w.Bookings.PreviewSeries(w.Ctx, in, 1, 3)
	testworld.WantErr(t, "preview when switched off", err, booking.ErrSeriesNotAllowed)
}

func TestSeriesEndpoints(t *testing.T) {
	w := seriesWorld(t)
	slot := map[string]any{"date": testworld.Tomorrow, "start_time": "10:00", "end_time": "10:30"}
	body := map[string]any{"provider_id": w.Provider.ID, "service_id": w.Free.ID, "slot": slot, "every_weeks": 2, "count": 3}
	code, got := w.Call(w.Customer, "POST", "/bookings/series/preview", body)
	if dates, _ := got["occurrences"].([]any); code != 200 || len(dates) != 3 || dates[2].(map[string]any)["date"] != "2030-02-05" || dates[2].(map[string]any)["available"] != true {
		t.Fatalf("preview = %d %v", code, got)
	}
	body["count"] = 13
	if code, _ := w.Call(w.Customer, "POST", "/bookings/series/preview", body); code != 400 {
		t.Errorf("thirteen appointments = %d", code)
	}
	order := map[string]any{"provider_id": w.Provider.ID, "service_id": w.Free.ID, "slot": slot, "customer_name": "Ani", "repeat": map[string]any{"every_weeks": 2, "dates": []string{"2030-01-22", "2030-02-05"}}}
	code, got = w.Call(w.Customer, "POST", "/bookings", order)
	b, _ := got["booking"].(map[string]any)
	if code != 201 || b["series_id"] == nil {
		t.Fatalf("create = %d %v", code, got)
	}
	path := fmt.Sprintf("/bookings/%.0f", b["id"])
	if code, got := w.Call(w.Customer, "GET", path+"/series", nil); code != 200 || len(got["bookings"].([]any)) != 3 {
		t.Errorf("series = %d %v", code, got)
	}
	if code, _ := w.Call(w.Owner, "GET", path+"/series", nil); code != 404 {
		t.Errorf("somebody else reads the series: %d", code)
	}
	if code, got := w.Call(w.Customer, "PUT", path, map[string]any{"scope": "following", "slot": map[string]any{"date": testworld.Tomorrow, "start_time": "11:00", "end_time": "11:30"}}); code != 200 {
		t.Errorf("move all = %d %v", code, got)
	}
	if code, _ := w.Call(w.Customer, "POST", path+"/cancel", map[string]any{"scope": "everything", "reason": "x"}); code != 400 {
		t.Errorf("unknown scope = %d", code)
	}
	// The owner may cancel all of it as well.
	if code, got := w.Call(w.Owner, "POST", path+"/cancel", map[string]any{"scope": "following", "reason": "tutup"}); code != 200 {
		t.Errorf("cancel all = %d %v", code, got)
	}
	var active int64
	if w.DB.Model(&models.Booking{}).Where("status = 'confirmed'").Count(&active); active != 0 {
		t.Errorf("%d appointments are left", active)
	}
}
