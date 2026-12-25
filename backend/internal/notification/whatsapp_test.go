package notification

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/fakewhatsapp"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestWhatsAppNumber(t *testing.T) {
	for in, want := range map[string]string{
		"0812-3456-7890": "6281234567890", "+62 812 3456 7890": "6281234567890", "62812.3456.7890": "6281234567890", "81234567890": "6281234567890",
		"+65 9123 4567": "6591234567", "021 555 0100": "", "+62 21 5550100": "", "0812": "", "": "", "+1234567890123456": "",
	} {
		if got := WhatsAppNumber(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}

type whatsappEnv struct {
	t      *testing.T
	db     *gorm.DB
	fake   *fakewhatsapp.Server
	worker *Worker
	outbox *Outbox
}

func newWhatsApp(t *testing.T) *whatsappEnv {
	fake := fakewhatsapp.New("token", "1001")
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	e := &whatsappEnv{t: t, db: testutil.DB(t), fake: fake, outbox: NewOutbox("https://app.example.test")}
	e.outbox.WhatsApp = true
	e.worker = NewWhatsAppWorker(e.db, &WhatsApp{BaseURL: server.URL + "/v26.0/", Token: "token", PhoneNumberID: "1001", Template: "pengingat"}, WorkerConfig{RetryBase: time.Nanosecond})
	return e
}

// booked makes a confirmed appointment for tomorrow whose reminder is due, for
// somebody with a phone number.
func (e *whatsappEnv) booked(phone string, consent bool) *models.Booking {
	e.t.Helper()
	b := seedBooking(e.t, e.db)
	start := time.Now().Add(23 * time.Hour).Truncate(time.Second)
	e.db.Model(b).Updates(map[string]any{"service_name": "Potong rambut", "starts_at": start, "ends_at": start.Add(time.Hour), "blocked_until": start.Add(time.Hour), "created_at": time.Now().Add(-72 * time.Hour)})
	user := map[string]any{"phone": phone, "whatsapp_consent_at": nil}
	if consent {
		user["whatsapp_consent_at"] = time.Now()
	}
	e.db.Model(&models.User{}).Where("id = ?", b.UserID).Updates(user)
	if err := e.outbox.EnqueueReminders(e.db, time.Now()); err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *whatsappEnv) run() {
	e.t.Helper()
	if err := e.worker.ProcessOnce(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *whatsappEnv) status(b *models.Booking) (n models.Notification) {
	e.t.Helper()
	if err := e.db.Where("booking_id = ? AND channel = ?", b.ID, models.NotificationChannelWhatsApp).Limit(1).Find(&n).Error; err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestWhatsAppReminder(t *testing.T) {
	e := newWhatsApp(t)
	silent := e.booked("081200000001", false)
	b := e.booked("0812 0000 0002", true)
	if err := e.outbox.EnqueueReminders(e.db, time.Now()); err != nil { // the job runs every minute
		t.Fatal(err)
	}
	if n := e.status(silent); n.ID != 0 {
		t.Error("somebody who did not agree gets a message")
	}
	e.run()
	e.run()
	sent := e.fake.Sent()
	if len(sent) != 1 || sent[0].To != "6281200000002" || sent[0].Template != "pengingat" || sent[0].Language != "en" || sent[0].Values["service"] != "Potong rambut" ||
		sent[0].Values["business"] == "" || !strings.HasSuffix(sent[0].Values["when"], " WIB") {
		t.Fatalf("sent = %+v", sent)
	}
	if n := e.status(b); n.Status != models.NotificationStatusSent || !strings.HasPrefix(n.ProviderMessageID, "wamid.") {
		t.Errorf("message = %+v", n)
	}
	// The email goes its own way.
	var emails int64
	e.db.Model(&models.Notification{}).Where("booking_id = ? AND channel = ? AND status = ?", b.ID, models.NotificationChannelEmail, models.NotificationStatusPending).Count(&emails)
	if emails != 2 {
		t.Errorf("%d reminder emails wait, want one for each side", emails)
	}
}

func TestWhatsAppReminderThatNoLongerApplies(t *testing.T) {
	e := newWhatsApp(t)
	withdrawn, cancelled, moved := e.booked("081200000001", true), e.booked("081200000002", true), e.booked("081200000003", true)
	later := time.Now().Add(100 * time.Hour)
	if err := errors.Join(
		e.db.Model(&models.User{}).Where("id = ?", withdrawn.UserID).Update("whatsapp_consent_at", nil).Error,
		e.db.Model(cancelled).Update("status", models.BookingStatusCancelled).Error,
		e.db.Model(moved).Updates(map[string]any{"starts_at": later, "ends_at": later.Add(time.Hour), "blocked_until": later.Add(time.Hour)}).Error,
	); err != nil {
		t.Fatal(err)
	}
	e.run()
	if sent := e.fake.Sent(); len(sent) != 0 {
		t.Errorf("sent = %+v", sent)
	}
	if e.status(withdrawn).Status != models.NotificationStatusSuppressed || e.status(cancelled).Status != models.NotificationStatusSkipped || e.status(moved).Status != models.NotificationStatusSkipped {
		t.Error("wrong final status")
	}
}

func TestWhatsAppFailures(t *testing.T) {
	e := newWhatsApp(t)
	// A problem at Meta passes by.
	b := e.booked("081200000001", true)
	e.fake.Fail(2)
	for range 3 {
		e.run()
		time.Sleep(5 * time.Millisecond)
	}
	if n := e.status(b); n.Status != models.NotificationStatusSent || n.Attempts != 3 {
		t.Errorf("after two failures: %s, %d tries, %s", n.Status, n.Attempts, n.LastError)
	}
	// A number that is not on WhatsApp, or no mobile number at all, is not tried
	// again, and the number is not kept in the error.
	for _, phone := range []string{"+" + fakewhatsapp.Undeliverable, "021 5550100"} {
		b := e.booked(phone, true)
		e.run()
		e.run()
		if n := e.status(b); n.Status != models.NotificationStatusDeadLetter || n.Attempts != 1 || strings.Contains(n.LastError, "0000000") || n.LastError == "" {
			t.Errorf("%s: %s, %d tries, %q", phone, n.Status, n.Attempts, n.LastError)
		}
	}
}
