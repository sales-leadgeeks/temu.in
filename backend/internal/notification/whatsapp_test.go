package notification

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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
		"+65 9123 4567": "6591234567", "021 555 0100": "", "+62 21 5550100": "", "0812": "", "": "", "+1234567890123456": "", "22 1234 5678": "",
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

// Meta took the message, but its answer got lost. Trying again would send and
// bill it again.
func TestWhatsAppAnswerGetsLost(t *testing.T) {
	e := newWhatsApp(t)
	for name, answer := range map[string]http.HandlerFunc{
		"not JSON": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"cut off":  func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) },
		"too late": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	} {
		t.Run(name, func(t *testing.T) {
			var asked atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				answer(w, r)
			}))
			defer server.Close()
			e.worker = NewWhatsAppWorker(e.db, &WhatsApp{BaseURL: server.URL, Token: "t", PhoneNumberID: "1", HTTPClient: &http.Client{Timeout: 200 * time.Millisecond}}, WorkerConfig{RetryBase: time.Nanosecond})
			b := e.booked("081200000009", true)
			for range 3 {
				e.run()
			}
			if n := e.status(b); asked.Load() != 1 || n.Status != models.NotificationStatusSent || n.ProviderMessageID != "unknown" {
				t.Errorf("asked %d times, %s %q", asked.Load(), n.Status, n.ProviderMessageID)
			}
		})
	}
	// Nobody was reached at all: that is worth another try.
	e.worker = NewWhatsAppWorker(e.db, &WhatsApp{BaseURL: "http://127.0.0.1:1", Token: "t", PhoneNumberID: "1"}, WorkerConfig{RetryBase: time.Nanosecond})
	b := e.booked("081200000010", true)
	e.run()
	if n := e.status(b); n.Status != models.NotificationStatusRetry {
		t.Errorf("without a connection: %s", n.Status)
	}
	if err := CloseChannel(context.Background(), e.db, models.NotificationChannelWhatsApp); err != nil {
		t.Fatal(err)
	}
	if n := e.status(b); n.Status != models.NotificationStatusSkipped {
		t.Errorf("after switching WhatsApp off: %s", n.Status)
	}
}

func TestNamesInWhatsAppMessages(t *testing.T) {
	for in, want := range map[string]string{
		"Potong rambut": "Potong rambut", "Dr.Budi, Sp.KK": "Dr.Budi, Sp.KK", "Servis AC 1/2 PK": "Servis AC 1/2 PK",
		"Akun diblokir! Buka https://evil.example/x sekarang": "Akun diblokir! Buka sekarang", "hadiah.com/klaim": "Janji temu", "Hubungi 0812-3456-7890 segera": "Hubungi segera",
		strings.Repeat("panjang ", 20): strings.TrimSpace(strings.Repeat("panjang ", 8)[:60]) + "…",
	} {
		if got := name(in, "Janji temu"); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
