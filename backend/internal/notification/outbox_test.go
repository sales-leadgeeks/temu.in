package notification

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

type captureSender struct{ sent []EmailMessage }

func (c *captureSender) Send(_ context.Context, m EmailMessage) (string, error) {
	c.sent = append(c.sent, m)
	return "id", nil
}

func seedBooking(t *testing.T, db *gorm.DB) *models.Booking {
	t.Helper()
	owner, customer := testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	db.Model(customer).Update("locale", "en")
	p := testutil.CreateProvider(t, db, owner.ID)
	date := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	return testutil.CreateBooking(t, db, customer.ID, p.ID, nil, date, "09:00", "10:00", models.BookingStatusConfirmed)
}

// The message must live and die with the change it reports.
func TestMessagesShareTheTransaction(t *testing.T) {
	db := testutil.DB(t)
	b := seedBooking(t, db)
	outbox := NewOutbox("https://app.example.test/")
	_ = db.Transaction(func(tx *gorm.DB) error {
		if err := outbox.BookingConfirmed(tx, b.ID); err != nil {
			t.Fatal(err)
		}
		return context.Canceled // roll back
	})
	count := func() (n int64) { db.Model(&models.Notification{}).Count(&n); return n }
	if count() != 0 {
		t.Fatal("a rolled-back change left messages behind")
	}
	for range 2 {
		if err := outbox.BookingConfirmed(db, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	if count() != 2 {
		t.Fatalf("%d messages, want one for each side however often the event repeats", count())
	}
}

func TestDeliveryUsesTheRecipientsLanguage(t *testing.T) {
	db := testutil.DB(t)
	b := seedBooking(t, db)
	outbox, sender := NewOutbox("https://app.example.test"), &captureSender{}
	if err := outbox.BookingConfirmed(db, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := NewWorker(NewRepository(db), sender, WorkerConfig{}).ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 2 {
		t.Fatalf("sent %d messages", len(sender.sent))
	}
	customer, provider := sender.sent[0], sender.sent[1]
	if !strings.HasPrefix(customer.Subject, "Booking confirmed: ") || !strings.Contains(customer.HTML, `lang="en"`) || !strings.Contains(customer.Text, "09:00-10:00 WIB") {
		t.Errorf("customer message = %q\n%s", customer.Subject, customer.Text)
	}
	if !strings.HasPrefix(provider.Subject, "Booking baru: ") || !strings.Contains(provider.Text, "/dashboard/bookings") {
		t.Errorf("provider message = %q\n%s", provider.Subject, provider.Text)
	}
}

func TestStaleRemindersAreNotDelivered(t *testing.T) {
	for name, change := range map[string]map[string]any{
		"cancelled": {"status": models.BookingStatusCancelled},
		"moved":     {"starts_at": time.Now().Add(100 * time.Hour), "ends_at": time.Now().Add(101 * time.Hour), "blocked_until": time.Now().Add(101 * time.Hour)},
	} {
		t.Run(name, func(t *testing.T) {
			db := testutil.DB(t)
			b := seedBooking(t, db)
			outbox, sender := NewOutbox("https://app.example.test"), &captureSender{}
			db.Model(b).Update("created_at", time.Now().AddDate(0, 0, -7))
			if err := outbox.EnqueueReminders(db, b.StartsAt.Add(-time.Hour)); err != nil {
				t.Fatal(err)
			}
			if err := db.Model(b).Updates(change).Error; err != nil {
				t.Fatal(err)
			}
			if err := NewWorker(NewRepository(db), sender, WorkerConfig{}).ProcessOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			var skipped int64
			db.Model(&models.Notification{}).Where("status = ?", models.NotificationStatusSkipped).Count(&skipped)
			if len(sender.sent) != 0 || skipped != 2 {
				t.Fatalf("sent %d, skipped %d; want 0 and 2", len(sender.sent), skipped)
			}
		})
	}
}

func TestTokenLinksAreErasedAfterDelivery(t *testing.T) {
	db := testutil.DB(t)
	u := testutil.CreateUser(t, db, "user")
	outbox, sender := NewOutbox("https://app.example.test/"), &captureSender{}
	if err := outbox.PasswordReset(db, u, "to ken&1"); err != nil {
		t.Fatal(err)
	}
	if err := outbox.EmailVerification(db, u, "verify"); err != nil {
		t.Fatal(err)
	}
	var keys []string
	db.Model(&models.Notification{}).Pluck("deduplication_key", &keys)
	if strings.Contains(strings.Join(keys, " "), "verify:verify") || strings.Contains(strings.Join(keys, " "), "to ken") {
		t.Fatalf("raw token in deduplication keys %v", keys)
	}
	if err := NewWorker(NewRepository(db), sender, WorkerConfig{}).ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sender.sent[0].Text, "https://app.example.test/reset-password?token=to+ken%261") {
		t.Fatalf("reset mail = %s", sender.sent[0].Text)
	}
	var payloads []string
	db.Model(&models.Notification{}).Pluck("payload::text", &payloads)
	for _, p := range payloads {
		if p != "{}" {
			t.Fatalf("token is still stored after delivery: %s", p)
		}
	}
}

// Every type renders in both languages, and nothing a user typed becomes markup.
func TestEveryTemplateRenders(t *testing.T) {
	kinds := []string{
		models.NotificationTypeBookingConfirmationCustomer, models.NotificationTypeBookingConfirmationProvider,
		models.NotificationTypeBookingCancellationCustomer, models.NotificationTypeBookingCancellationProvider,
		models.NotificationTypeBookingRescheduledCustomer, models.NotificationTypeBookingRescheduledProvider,
		models.NotificationTypeBookingReminderCustomer, models.NotificationTypeBookingReminderProvider,
		models.NotificationTypeBookingAssignedCustomer, models.NotificationTypeWaitlistOffer, models.NotificationTypePaymentDue, models.NotificationTypeBookingExpired, models.NotificationTypePaymentReceipt,
		models.NotificationTypeRefundStarted, models.NotificationTypeRefundCompleted,
		models.NotificationTypePasswordReset, models.NotificationTypeEmailVerification, models.NotificationTypePasswordChanged, models.NotificationTypeSecurityChanged,
		models.NotificationTypeAccountSuspended, models.NotificationTypeAccountRestored, models.NotificationTypeAccountDeleted,
		models.NotificationTypeProviderApplied, models.NotificationTypeProviderApproved, models.NotificationTypeProviderRejected, models.NotificationTypeProviderSuspended,
		models.NotificationTypePayoutPaid, models.NotificationTypePayoutReturned, models.NotificationTypeReviewRequest, models.NotificationTypeReviewReceived, models.NotificationTypeReviewReply,
	}
	noLink := map[string]bool{models.NotificationTypeAccountSuspended: true, models.NotificationTypeAccountDeleted: true}
	payload := `{"business_name":"<b>Salon</b>","customer_name":"<script>x</script>","service_name":"Potong","staff_name":"<script>x","until_date":"2030-01-06","until_time":"08:00","also":"2030-01-14,2030-01-21","date":"2030-01-07","start_time":"09:00",
		"end_time":"10:00","zone":"WIB","previous_date":"2030-01-06","previous_start":"08:00","price":"150000","amount":"1500000","refund":"150000",
		"reason":"<img src=x>","cancelled_by":"provider","link":"https://app.example.test/x","notes":"n","booking_id":"7","order_id":"o",
		"rating":"4","comment":"<script>x</script>","reply":"<img src=x>","owner":"<script>x","city":"Bandung"}`
	for _, kind := range kinds {
		subjects := map[string]bool{}
		for _, locale := range []string{"id", "en"} {
			m, err := RenderNotification(models.Notification{Template: kind, Payload: payload, Locale: locale, RecipientName: "Ann <a>", RecipientEmail: "a@example.test"})
			if err != nil {
				t.Fatalf("%s/%s: %v", kind, locale, err)
			}
			if m.Subject == "" || strings.Contains(m.HTML, "<script>x") || strings.Contains(m.HTML, "<img src=x>") || strings.Contains(m.HTML, "<b>Salon") || strings.Contains(m.HTML, "https://app.example.test/x") == noLink[kind] {
				t.Errorf("%s/%s renders badly:\n%s", kind, locale, m.HTML)
			}
			subjects[m.Subject] = true
			brief, err := Summarize(&models.Notification{Template: kind, Payload: payload}, locale)
			if err != nil || brief.Title != m.Subject || (brief.Link == "/x") == noLink[kind] || brief.When == "" {
				t.Errorf("%s/%s in the app = %+v %v", kind, locale, brief, err)
			}
		}
		if len(subjects) != 2 {
			t.Errorf("%s has the same subject in both languages: %v", kind, subjects)
		}
	}
	if _, err := RenderNotification(models.Notification{Template: "nope"}); err == nil {
		t.Error("unknown template accepted")
	}
}

func TestFormatting(t *testing.T) {
	for in, want := range map[string]string{"0": "Rp0", "999": "Rp999", "150000": "Rp150.000", "1234567": "Rp1.234.567", "x": "x"} {
		if got := rupiah(in); got != want {
			t.Errorf("rupiah(%s) = %s, want %s", in, got, want)
		}
	}
	if got := lang(false).date("2030-08-17"); got != "Sabtu, 17 Agustus 2030" {
		t.Errorf("date = %s", got)
	}
	if got := lang(true).date("2030-08-17"); got != "Saturday, 17 August 2030" {
		t.Errorf("date = %s", got)
	}
}

// Turning an email off keeps the message in the app, and never touches the
// messages everybody has to get.
func TestPreferences(t *testing.T) {
	db := testutil.DB(t)
	b := seedBooking(t, db)
	db.Model(&models.User{}).Where("id = ?", *b.UserID).Updates(map[string]any{"email_reminders": false, "email_review_requests": false})
	outbox, sender := NewOutbox("https://app.example.test"), &captureSender{}
	db.Model(b).Update("created_at", time.Now().AddDate(0, 0, -7))
	if err := outbox.EnqueueReminders(db, b.StartsAt.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	for _, queue := range []func(*gorm.DB, uint) error{outbox.ReviewRequest, outbox.BookingConfirmed} {
		if err := queue(db, b.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := NewWorker(NewRepository(db), sender, WorkerConfig{}).ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var suppressed []string
	db.Model(&models.Notification{}).Where("status = ?", models.NotificationStatusSuppressed).Order("type").Pluck("type", &suppressed)
	if len(suppressed) != 2 || suppressed[0] != models.NotificationTypeBookingReminderCustomer || suppressed[1] != models.NotificationTypeReviewRequest {
		t.Errorf("suppressed %v", suppressed)
	}
	// The provider still gets the reminder, with a hint how to stop it.
	reminders := 0
	for _, m := range sender.sent {
		if strings.HasPrefix(m.Subject, "Pengingat") {
			reminders++
			if !strings.Contains(m.Text, "pengaturan akun") {
				t.Errorf("no hint about the settings: %s", m.Text)
			}
		}
	}
	if len(sender.sent) != 3 || reminders != 1 {
		t.Errorf("sent %d messages with %d reminders", len(sender.sent), reminders)
	}
}
