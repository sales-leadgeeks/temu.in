package account_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/account"
	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/testutil"
)

func TestMain(m *testing.M) {
	auth.HashCost = 4
	os.Exit(testutil.Main(m))
}

var ctx = context.Background()

const password = "kucing terbang tinggi"

type removed struct{ providers []string }

func (r *removed) DeleteAll(_ context.Context, id string) error {
	r.providers = append(r.providers, id)
	return nil
}

type env struct {
	db       *gorm.DB
	accounts *auth.Service
	service  *account.Service
	photos   *removed
}

func newEnv(t *testing.T) *env {
	db, outbox := testutil.DB(t), notification.NewOutbox("https://app.example.test")
	e := &env{db: db, photos: &removed{}, accounts: auth.NewService(db, outbox, auth.Config{Secret: "account-test"})}
	e.service = account.NewService(db, e.accounts, outbox, e.photos)
	return e
}

func (e *env) user(t *testing.T, name string) *models.User {
	t.Helper()
	u := testutil.CreateUser(t, e.db, "user")
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.Model(u).Updates(map[string]any{"password": hash, "name": name, "phone": "081299998888"}).Error; err != nil {
		t.Fatal(err)
	}
	return u
}

func TestChangePassword(t *testing.T) {
	e := newEnv(t)
	u := e.user(t, "Budi")
	here, err := e.accounts.StartSession(ctx, u, auth.Device{})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere, _ := e.accounts.StartSession(ctx, u, auth.Device{})
	claims, _ := e.accounts.Authenticate(ctx, here.Access)
	change := func(current, next string) error {
		return e.service.ChangePassword(ctx, u.ID, claims.SessionID, current, next)
	}
	if err := change("salah-sekali-1", "burung-hantu-malam"); !errors.Is(err, auth.ErrWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	if err := change(password, "pendek"); !errors.Is(err, auth.ErrPasswordShort) {
		t.Errorf("weak password: %v", err)
	}
	if _, err := e.accounts.Authenticate(ctx, elsewhere.Access); err != nil {
		t.Errorf("a failed change ended a session: %v", err)
	}
	if err := change(password, "burung-hantu-malam"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.accounts.Authenticate(ctx, here.Access); err != nil {
		t.Errorf("the device that changed it was signed out: %v", err)
	}
	if _, err := e.accounts.Authenticate(ctx, elsewhere.Access); err == nil {
		t.Error("another device is still signed in")
	}
	if _, err := e.accounts.Login(ctx, auth.Credentials{Email: u.Email, Password: "burung-hantu-malam"}, auth.Device{}); err != nil {
		t.Errorf("the new password does not work: %v", err)
	}
}

// everything returns the whole database as text, so a test can look for
// personal data that should be gone.
func everything(t *testing.T, db *gorm.DB) string {
	t.Helper()
	var tables []string
	if err := db.Raw(`SELECT tablename FROM pg_tables WHERE schemaname = 'public'`).Scan(&tables).Error; err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, table := range tables {
		var rows []string
		if err := db.Raw(`SELECT ROW_TO_JSON(t)::text FROM "` + table + `" t`).Scan(&rows).Error; err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			out.WriteString(table + ": " + row + "\n")
		}
	}
	return out.String()
}

func TestDeleteCustomer(t *testing.T) {
	e := newEnv(t)
	u, owner := e.user(t, "Rahmat Hidayat"), testutil.CreateUser(t, e.db, "user")
	p := testutil.CreateProvider(t, e.db, owner.ID)
	b := testutil.CreateBooking(t, e.db, u.ID, p.ID, nil, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	e.db.Model(b).Updates(map[string]any{"customer_name": "Rahmat Hidayat", "customer_phone": "081299998888", "customer_notes": "alergi kacang", "price": 150000})
	payment := &models.Payment{UserID: &u.ID, BookingID: &b.ID, OrderID: "o1", Amount: 150000, ReceivedAmount: 150000, Currency: "IDR", Status: models.PaymentStatusSucceeded}
	if err := e.db.Create(payment).Error; err != nil {
		t.Fatal(err)
	}
	e.db.Create(&models.AdminAudit{ActorID: owner.ID, Action: "promote_user", Target: "user:" + strings.ToUpper(u.Email[:1]) + u.Email[1:]})
	// Somebody took the address that deleted accounts used to get.
	e.db.Create(&models.User{Email: fmt.Sprintf("deleted-%d@deleted.invalid", u.ID), Password: "x"})
	e.db.Exec("INSERT INTO favorites (user_id, provider_id) VALUES (?, ?)", u.ID, p.ID)
	if err := notification.NewOutbox("https://x").BookingConfirmed(e.db, b.ID); err != nil {
		t.Fatal(err)
	}
	tokens, err := e.accounts.StartSession(ctx, u, auth.Device{IP: "203.0.113.9", UserAgent: "Ponsel Rahmat"})
	if err != nil {
		t.Fatal(err)
	}

	if err := e.service.Delete(ctx, u.ID, "salah"); !errors.Is(err, auth.ErrWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	if err := e.service.Delete(ctx, u.ID, password); !errors.Is(err, account.ErrOpenBookings) {
		t.Errorf("with an upcoming booking: %v", err)
	}
	e.db.Model(b).Updates(map[string]any{"status": models.BookingStatusCancelled, "payment_status": models.BookingPaymentRefundPending})
	refund := &models.Refund{PaymentID: payment.ID, BookingID: &b.ID, RefundKey: "r1", Amount: 150000, Reason: models.RefundReasonCustomerCancelled, Status: models.RefundStatusManualRequired, NextAttemptAt: time.Now()}
	if err := e.db.Create(refund).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.service.Delete(ctx, u.ID, password); !errors.Is(err, account.ErrOpenRefunds) {
		t.Errorf("while a refund is open: %v", err)
	}
	// Money owed for a payment without a booking counts as well.
	orphan := &models.Refund{PaymentID: payment.ID, RefundKey: "r2", Amount: 1, Reason: models.RefundReasonOrphanPayment, Status: models.RefundStatusManualRequired, NextAttemptAt: time.Now()}
	if err := e.db.Create(orphan).Error; err != nil {
		t.Fatal(err)
	}
	if err := e.db.Model(refund).Updates(map[string]any{"status": models.RefundStatusSucceeded, "completed_at": time.Now()}).Error; err != nil {
		t.Fatal(err)
	}

	if err := e.service.Delete(ctx, u.ID, password); !errors.Is(err, account.ErrOpenRefunds) {
		t.Errorf("while an orphan refund is open: %v", err)
	}
	e.db.Model(orphan).Update("status", models.RefundStatusDismissed)
	e.db.Model(b).Update("cancellation_reason", "Rahmat sakit")
	if err := notification.NewOutbox("https://x").BookingCancelled(e.db, b.ID, 0, nil, false); err != nil {
		t.Fatal(err)
	}

	if err := e.service.Delete(ctx, u.ID, password); err != nil {
		t.Fatal(err)
	}
	if _, err := e.accounts.Authenticate(ctx, tokens.Access); err == nil {
		t.Error("the deleted account is still signed in")
	}
	if _, err := e.accounts.Login(ctx, auth.Credentials{Email: u.Email, Password: password}, auth.Device{}); !errors.Is(err, auth.ErrBadCredentials) {
		t.Errorf("login: %v", err)
	}
	// The books are intact.
	if err := e.db.First(payment, payment.ID).Error; err != nil || payment.Amount != 150000 || *payment.BookingID != b.ID {
		t.Errorf("payment = %+v %v", payment, err)
	}
	// The goodbye message still needs the address until it is sent; delivering
	// it erases the last trace.
	repo := notification.NewRepository(e.db)
	sent := 0
	claimed, err := repo.ClaimBatch(ctx, time.Now().Add(time.Minute), 10)
	for _, n := range claimed {
		if n.Type == models.NotificationTypeAccountDeleted && n.RecipientEmail == u.Email {
			sent++
		}
		if err := repo.MarkSent(ctx, n, "id"); err != nil {
			t.Fatal(err)
		}
	}
	if err != nil || sent != 1 {
		t.Errorf("%d goodbye messages, %v", sent, err)
	}
	for line := range strings.Lines(everything(t, e.db)) {
		for _, secret := range []string{u.Email, "Rahmat", "081299998888", "kacang", "203.0.113.9"} {
			if strings.Contains(line, secret) {
				t.Errorf("%q survived in %s", secret, line)
			}
		}
	}
	// The address is free for a new account.
	if _, err := e.accounts.Register(ctx, auth.Registration{Email: u.Email, Password: password, Name: "Baru"}, auth.Device{}); err != nil {
		t.Errorf("registering again: %v", err)
	}
}

func TestDeleteProvider(t *testing.T) {
	e := newEnv(t)
	owner, customer := e.user(t, "Sari"), testutil.CreateUser(t, e.db, "user")
	p := testutil.CreateProvider(t, e.db, owner.ID)
	e.db.Model(p).Updates(map[string]any{"business_name": "Salon Sari", "phone": "0215550199"})
	s := testutil.CreateService(t, e.db, p.ID, 60, 0)
	testutil.CreateSchedule(t, e.db, p.ID, 1, "09:00", "17:00")
	b := testutil.CreateBooking(t, e.db, customer.ID, p.ID, &s.ID, "2035-01-07", "09:00", "10:00", models.BookingStatusConfirmed)
	walkIn := testutil.CreateBooking(t, e.db, customer.ID, p.ID, &s.ID, "2030-01-07", "09:00", "10:00", models.BookingStatusCompleted)
	e.db.Model(walkIn).Updates(map[string]any{"user_id": nil, "source": "manual", "customer_name": "Tetangga", "customer_phone": "0811"})

	// The rule also covers a business that was archived earlier.
	e.db.Delete(p)
	if err := e.service.Delete(ctx, owner.ID, password); !errors.Is(err, account.ErrOpenBookings) {
		t.Fatalf("with customers waiting: %v", err)
	}
	e.db.Model(b).Update("status", models.BookingStatusCompleted)
	if err := notification.NewOutbox("https://x").BookingConfirmed(e.db, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.service.Delete(ctx, owner.ID, password); err != nil {
		t.Fatal(err)
	}
	var stored models.ServiceProvider
	if err := e.db.Unscoped().First(&stored, "id = ?", p.ID).Error; err != nil || !stored.DeletedAt.Valid || stored.Bookable() || stored.BusinessName != "Salon Sari" || stored.Phone != "" {
		t.Errorf("provider = %+v %v", stored, err)
	}
	if err := e.db.First(b, b.ID).Error; err != nil || b.CustomerName == "" {
		t.Errorf("the customer's own booking lost data: %+v %v", b, err)
	}
	if err := e.db.First(walkIn, walkIn.ID).Error; err != nil || walkIn.CustomerName != "" || walkIn.CustomerPhone != "" {
		t.Errorf("walk-in data survived: %+v %v", walkIn, err)
	}
	if left := everything(t, e.db); strings.Contains(left, "Jl. Test No. 1") || strings.Contains(left, "0215550199") {
		t.Error("the address or phone number of the business survived")
	}
	if len(e.photos.providers) != 1 || e.photos.providers[0] != p.ID {
		t.Errorf("photos removed for %v", e.photos.providers)
	}

	boss := e.user(t, "Bos")
	e.db.Model(boss).Update("role", "admin")
	if err := e.service.Delete(ctx, boss.ID, password); !errors.Is(err, account.ErrAdminAccount) {
		t.Errorf("deleting an administrator: %v", err)
	}
}

func TestExport(t *testing.T) {
	e := newEnv(t)
	u, other := e.user(t, "Budi"), e.user(t, "Orang Lain")
	p := testutil.CreateProvider(t, e.db, u.ID)
	testutil.CreateBooking(t, e.db, u.ID, p.ID, nil, "2030-01-07", "09:00", "10:00", models.BookingStatusCompleted)
	testutil.CreateBooking(t, e.db, other.ID, p.ID, nil, "2030-01-07", "11:00", "12:00", models.BookingStatusCompleted)
	var buf bytes.Buffer
	if err := e.service.Export(ctx, u.ID, &buf); err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out["bookings"].([]any)) != 1 || len(out["provider"].([]any)) != 1 || len(out["account"].([]any)) != 1 {
		t.Errorf("export = %s", buf.String())
	}
	if strings.Contains(buf.String(), "$2a$") || strings.Contains(buf.String(), other.Email) {
		t.Error("the export contains a password hash or somebody else's data")
	}
}

func TestWhatsAppConsent(t *testing.T) {
	e := newEnv(t)
	u := e.user(t, "Budi")
	save := func(phone string, wanted *bool) error {
		_, err := e.service.Update(ctx, u.ID, account.Settings{Name: "Budi", Phone: phone, Locale: "id", EmailReminders: new(true), EmailReviewRequests: new(true), WhatsAppReminders: wanted})
		return err
	}
	consent := func() *time.Time {
		t.Helper()
		got, err := e.service.Get(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.WhatsAppConsentAt
	}
	if consent() != nil {
		t.Fatal("reminders are on without consent")
	}
	if err := save("021 5550100", new(true)); !errors.Is(err, account.ErrWhatsAppNumber) {
		t.Errorf("a landline: %v", err)
	}
	if err := save("0812 3456 7890", new(true)); err != nil {
		t.Fatal(err)
	}
	first := consent()
	if first == nil {
		t.Fatal("consent was not recorded")
	}
	if err := save("0812 3456 7890", nil); err != nil || consent() == nil || !consent().Equal(*first) {
		t.Errorf("saving something else changes the consent: %v %v", consent(), err)
	}
	if err := save("0812 0000 0000", new(true)); err != nil || !consent().After(*first) {
		t.Errorf("agreeing for a new number keeps the old date: %v %v", consent(), err)
	}
	if err := save("0813 0000 0000", nil); err != nil || consent() != nil {
		t.Errorf("the consent moved to another number: %v %v", consent(), err)
	}
	if err := save("0812 3456 7890", new(true)); err != nil {
		t.Fatal(err)
	}
	if err := save("0812 3456 7890", new(false)); err != nil || consent() != nil {
		t.Errorf("after switching it off: %v %v", consent(), err)
	}
}

func TestBusinessWithABalanceStays(t *testing.T) {
	e := newEnv(t)
	u := e.user(t, "Rahmat")
	p := testutil.CreateProvider(t, e.db, u.ID)
	customer := testutil.CreateUser(t, e.db, "user")
	b := testutil.CreateBooking(t, e.db, customer.ID, p.ID, nil, time.Now().AddDate(0, 0, -3).Format("2006-01-02"), "09:00", "10:00", models.BookingStatusCompleted)
	entry := func(row *models.LedgerEntry) {
		t.Helper()
		row.ProviderID = p.ID
		if err := e.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	entry(&models.LedgerEntry{BookingID: &b.ID, Kind: models.LedgerPayment, Amount: 150000})
	if err := e.service.Delete(ctx, u.ID, password); !errors.Is(err, account.ErrOpenBalance) {
		t.Fatalf("with money to come: %v", err)
	}
	payout := &models.Payout{ProviderID: p.ID, Amount: 150000, Status: models.PayoutPending, BankName: "BCA", AccountHolder: "Rahmat", AccountNumber: []byte("x"), Last4: "7890"}
	if err := e.db.Omit("Provider").Create(payout).Error; err != nil {
		t.Fatal(err)
	}
	entry(&models.LedgerEntry{PayoutID: &payout.ID, Kind: models.LedgerPayout, Amount: -150000})
	if err := e.service.Delete(ctx, u.ID, password); !errors.Is(err, account.ErrOpenBalance) {
		t.Fatalf("with a transfer on its way: %v", err)
	}
	e.db.Model(payout).Updates(map[string]any{"status": models.PayoutPaid, "closed_at": time.Now()})
	if err := e.service.Delete(ctx, u.ID, password); err != nil {
		t.Fatal(err)
	}
	// The amount stays for the books, the person does not.
	var left models.Payout
	if err := e.db.First(&left, payout.ID).Error; err != nil || left.Amount != 150000 || left.AccountHolder != "" || left.AccountNumber != nil {
		t.Errorf("payout = %+v %v", left, err)
	}
}
