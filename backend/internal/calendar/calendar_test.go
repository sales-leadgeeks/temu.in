package calendar_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/calendar"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

const base = "https://temu.example"

type fixture struct {
	*testworld.World
	engine *gin.Engine
}

func setup(t *testing.T) *fixture {
	w := testworld.New(t, func(p *models.ServiceProvider) { p.AllowSeries = true })
	engine := gin.New()
	calendar.NewHandlers(calendar.NewService(w.DB, base+"/").WithClock(w.Clock.Now)).Register(engine.Group("/api"), engine.Group("/api", authtest.Stub()))
	return &fixture{w, engine}
}

// address asks for a new feed and returns its path.
func (f *fixture) address(u *models.User, kind string) string {
	f.T.Helper()
	status, body := authtest.Call(f.T, f.engine, u, "POST", "/me/calendar-feeds/"+kind, nil)
	url, _ := body["url"].(string)
	if status != 201 || !strings.HasPrefix(url, base+"/api/calendar/") || !strings.HasSuffix(url, ".ics") {
		f.T.Fatalf("new address = %d %v", status, body)
	}
	return strings.TrimPrefix(url, base)
}

func (f *fixture) read(path string) (int, string) {
	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code == 200 && rec.Header().Get("Content-Type") != "text/calendar; charset=utf-8" {
		f.T.Errorf("content type %q", rec.Header().Get("Content-Type"))
	}
	return rec.Code, strings.ReplaceAll(rec.Body.String(), "\r\n ", "")
}

func TestFeeds(t *testing.T) {
	f := setup(t)
	f.DB.Model(f.Customer).Update("name", "Ani, Budi")
	unpaid := f.Book(f.Paid, testworld.Tomorrow, "10:00")
	sure := f.Book(f.Free, testworld.Tomorrow, "12:00")
	gone := f.Book(f.Free, testworld.Tomorrow, "13:00")
	if err := f.Bookings.Cancel(f.Ctx, gone.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	other := testutil.CreateUser(t, f.DB, "user")
	in := f.Input(f.Free, testworld.Tomorrow, "15:00")
	in.UserID, in.CustomerName = other.ID, "Citra"
	if _, err := f.Bookings.Create(f.Ctx, in); err != nil {
		t.Fatal(err)
	}

	mine := f.address(f.Customer, "customer")
	status, body := f.read(mine)
	if status != 200 || strings.Count(body, "BEGIN:VEVENT") != 2 || !strings.Contains(body, "STATUS:TENTATIVE") || !strings.Contains(body, "DTSTART:20300108T050000Z") ||
		!strings.Contains(body, "belum dibayar") || strings.Contains(body, "Citra") {
		t.Errorf("customer calendar = %d\n%s", status, body)
	}
	for _, b := range []*models.Booking{unpaid, sure} {
		if !strings.Contains(body, base+"/bookings/"+strconv.FormatUint(uint64(b.ID), 10)+"\r\n") {
			t.Errorf("no link to booking %d", b.ID)
		}
	}
	shop := f.address(f.Owner, "business")
	if status, body := f.read(shop); status != 200 || strings.Count(body, "BEGIN:VEVENT") != 2 || !strings.Contains(body, "SUMMARY:Citra") {
		t.Errorf("business calendar = %d\n%s", status, body)
	}

	// Three months later it is empty.
	f.Clock.Advance(100 * 24 * time.Hour)
	if _, body := f.read(mine); strings.Contains(body, "VEVENT") {
		t.Error("old appointments stay forever")
	}
	_, list := authtest.Call(t, f.engine, f.Customer, "GET", "/me/calendar-feeds", nil)
	if feeds := list["calendar_feeds"].([]any); len(feeds) != 1 || feeds[0].(map[string]any)["last_used_at"] == nil {
		t.Errorf("feeds = %v", list)
	}
}

func TestAddressesStopWorking(t *testing.T) {
	f := setup(t)
	accounts := auth.NewService(f.DB, notification.NewOutbox(base), auth.Config{Secret: "test-secret-that-is-long-enough", AccessTTL: time.Minute, RefreshTTL: time.Hour})
	gone := func(what, path string) {
		t.Helper()
		if status, body := f.read(path); status != http.StatusNotFound || !strings.Contains(body, "calendar_feed_not_found") {
			t.Errorf("%s: %d %s", what, status, body)
		}
	}
	gone("an invented address", "/api/calendar/abc.ics")
	first := f.address(f.Customer, "customer")
	second := f.address(f.Customer, "customer")
	gone("a replaced address", first)
	if status, _ := f.read(second); status != 200 {
		t.Fatalf("the new address = %d", status)
	}
	if status, _ := authtest.Call(t, f.engine, f.Customer, "DELETE", "/me/calendar-feeds/customer", nil); status != 204 {
		t.Errorf("revoke = %d", status)
	}
	gone("a revoked address", second)
	if status, _ := authtest.Call(t, f.engine, f.Customer, "DELETE", "/me/calendar-feeds/customer", nil); status != 404 {
		t.Errorf("revoke twice = %d", status)
	}

	third := f.address(f.Customer, "customer")
	if err := accounts.RevokeAll(f.DB, f.Customer.ID, auth.RevokedPassword, ""); err != nil {
		t.Fatal(err)
	}
	gone("after a new password", third)
	third = f.address(f.Customer, "customer")
	if err := accounts.EndOtherSessions(f.Ctx, f.Customer.ID, "00000000-0000-0000-0000-000000000000"); err != nil {
		t.Fatal(err)
	}
	gone("after signing all other devices out", third)
	fourth := f.address(f.Customer, "customer")
	f.DB.Model(f.Customer).Update("suspended_at", time.Now())
	gone("of a suspended account", fourth)

	for path, want := range map[string]int{"/me/calendar-feeds/business": 409, "/me/calendar-feeds/x": 404} {
		if status, _ := authtest.Call(t, f.engine, f.Customer, "POST", path, nil); status != want {
			t.Errorf("POST %s = %d, want %d", path, status, want)
		}
	}
}

// The files in emails and the feed talk about the same calendar entry.
func TestEmailsCarryTheAppointment(t *testing.T) {
	f := setup(t)
	in := f.Input(f.Free, testworld.Tomorrow, "10:00")
	in.Repeat = &booking.Repeat{EveryWeeks: 1, Dates: []time.Time{in.Date.AddDate(0, 0, 7)}}
	b, err := f.Bookings.Create(f.Ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	file := func(kind string) string {
		t.Helper()
		var n models.Notification
		if err := f.DB.Where("type = ?", kind).Order("id DESC").First(&n).Error; err != nil {
			t.Fatal(err)
		}
		m, err := notification.RenderNotification(n)
		if err != nil || len(m.Attachments) != 1 {
			t.Fatalf("%s: %d files, %v", kind, len(m.Attachments), err)
		}
		return strings.ReplaceAll(string(m.Attachments[0].Content), "\r\n ", "")
	}
	made := file(models.NotificationTypeBookingConfirmationCustomer)
	if strings.Count(made, "BEGIN:VEVENT") != 2 || !strings.Contains(made, "DTSTART:20300115T030000Z") || !strings.Contains(made, "SEQUENCE:0") {
		t.Errorf("confirmation:\n%s", made)
	}
	f.DB.Exec("UPDATE bookings SET created_at = created_at - INTERVAL '1 hour'")
	clock := testutil.MustClock
	if err := f.Bookings.RescheduleFollowing(f.Ctx, b.ID, f.Customer.ID, testutil.MustDate(t, "2030-01-09"), clock(t, "11:00"), clock(t, "11:30")); err != nil {
		t.Fatal(err)
	}
	moved := file(models.NotificationTypeBookingRescheduledProvider)
	if strings.Count(moved, "BEGIN:VEVENT") != 2 || !strings.Contains(moved, "DTSTART:20300116T040000Z") || strings.Contains(moved, "SEQUENCE:0") || !strings.Contains(moved, "/dashboard/bookings/") {
		t.Errorf("move:\n%s", moved)
	}
	if err := f.Bookings.Cancel(f.Ctx, b.ID, models.CancelledByCustomer, "x", booking.CancelOptions{Following: true}); err != nil {
		t.Fatal(err)
	}
	if off := file(models.NotificationTypeBookingCancellationCustomer); strings.Count(off, "STATUS:CANCELLED") != 2 || strings.Contains(off, "SEQUENCE:0") || !strings.Contains(off, "UID:booking-") {
		t.Errorf("cancellation:\n%s", off)
	}

	// What was never confirmed is in nobody's calendar.
	unpaid := f.Book(f.Paid, testworld.Tomorrow, "14:00")
	if err := f.Bookings.Cancel(f.Ctx, unpaid.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	var n models.Notification
	f.DB.Where("type = ?", models.NotificationTypeBookingCancellationCustomer).Order("id DESC").First(&n)
	if m, err := notification.RenderNotification(n); err != nil || len(m.Attachments) != 0 {
		t.Errorf("an unpaid booking sends a file: %v %v", m.Attachments, err)
	}
}
