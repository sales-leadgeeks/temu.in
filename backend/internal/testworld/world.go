// Package testworld wires the real services to the fake gateway and a movable
// clock, for scenario tests of bookings, payments and everything built on them.
package testworld

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"temu.in/backend/internal/auth"
	"temu.in/backend/internal/authtest"
	"temu.in/backend/internal/availability"
	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/notification"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/ratelimit"
	"temu.in/backend/internal/testutil"
)

type Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// World is a provider with one paid and one free service, open every day from
// 09:00 to 17:00, a customer, and the real services wired to the fake gateway.
// It is Monday 7 January 2030, 08:00 in Jakarta.
type World struct {
	T            *testing.T
	Ctx          context.Context
	DB           *gorm.DB
	Clock        *Clock
	Gateway      *fakemidtrans.Server
	Payments     *payment.Service
	Bookings     *booking.Service
	Availability *availability.Service
	Outbox       *notification.Outbox
	Owner        *models.User
	Customer     *models.User
	Provider     *models.ServiceProvider
	Paid         *models.Service
	Free         *models.Service
	app          *gin.Engine
}

// Dates as the provider sees them.
const (
	Today    = "2030-01-07"
	Tomorrow = "2030-01-08"
	NextWeek = "2030-01-14"
)

func New(t *testing.T, rules ...func(*models.ServiceProvider)) *World {
	t.Helper()
	db := testutil.DB(t)
	clock := &Clock{t: time.Date(2030, 1, 7, 1, 0, 0, 0, time.UTC)}
	w := &World{T: t, Ctx: context.Background(), DB: db, Clock: clock}
	w.Owner, w.Customer = testutil.CreateUser(t, db, "user"), testutil.CreateUser(t, db, "user")
	w.Provider = testutil.CreateProvider(t, db, w.Owner.ID)
	for _, rule := range rules {
		rule(w.Provider)
	}
	if err := db.Omit("User").Save(w.Provider).Error; err != nil {
		t.Fatal(err)
	}
	w.Paid = testutil.CreateService(t, db, w.Provider.ID, 60, 150000)
	w.Free = testutil.CreateService(t, db, w.Provider.ID, 30, 0)
	for day := range 7 {
		testutil.CreateSchedule(t, db, w.Provider.ID, day, "09:00", "17:00")
	}

	w.Gateway = fakemidtrans.New(fakemidtrans.Config{ServerKey: "sk", SignatureKey: "sig", Now: clock.Now})
	gatewayServer := httptest.NewServer(w.Gateway)
	t.Cleanup(gatewayServer.Close)
	midtrans := payment.NewMidtransProvider(payment.MidtransConfig{ServerKey: "sk", SignatureKeys: []string{"sig"}, BaseURL: gatewayServer.URL})

	w.Outbox = notification.NewOutbox("https://app.example.test")
	w.Payments = payment.NewService(db, midtrans, w.Outbox, "https://app.example.test").WithClock(clock.Now)
	w.Availability = availability.NewService(db).WithClock(clock.Now)
	w.Bookings = booking.NewService(db, w.Availability, w.Payments, w.Outbox, 30*time.Minute).WithClock(clock.Now)

	gin.SetMode(gin.TestMode)
	app := gin.New()
	api := app.Group("/api")
	authn := authtest.Stub()
	payments := payment.NewHandlers(w.Payments)
	payments.RegisterWebhook(api)
	payments.RegisterAdmin(api.Group("/admin", authn, auth.RequireRole("admin")))
	booking.NewHandlers(w.Bookings, authtest.Providers{DB: db}, ratelimit.New(nil)).Register(api.Group("/", authn))
	w.app = app
	appServer := httptest.NewServer(app)
	t.Cleanup(appServer.Close)
	w.Gateway.SetURLs(gatewayServer.URL, appServer.URL+"/api/payments/webhook")
	t.Cleanup(w.CheckLedger)
	return w
}

func (w *World) Input(service *models.Service, date, start string) booking.CreateInput {
	w.T.Helper()
	from := testutil.MustClock(w.T, start)
	return booking.CreateInput{UserID: w.Customer.ID, ProviderID: w.Provider.ID, ServiceID: service.ID, CustomerName: "Budi",
		Date: testutil.MustDate(w.T, date), Start: from, End: from.Add(time.Duration(service.Duration) * time.Minute)}
}

func (w *World) Book(service *models.Service, date, start string) *models.Booking {
	w.T.Helper()
	b, err := w.Bookings.Create(w.Ctx, w.Input(service, date, start))
	if err != nil {
		w.T.Fatalf("book %s %s: %v", date, start, err)
	}
	return b
}

// bookPaid books and pays with a method the gateway can refund.
func (w *World) BookPaid(date, start string) *models.Booking {
	w.T.Helper()
	b := w.Book(w.Paid, date, start)
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	return w.Reload(b)
}

func (w *World) Pay(orderID, status, paymentType string) {
	w.T.Helper()
	if err := w.Gateway.Pay(w.Ctx, orderID, status, paymentType); err != nil {
		w.T.Fatalf("pay %s: %v", orderID, err)
	}
}

func (w *World) Reload(b *models.Booking) *models.Booking {
	w.T.Helper()
	out, err := w.Bookings.Get(w.Ctx, b.ID)
	if err != nil {
		w.T.Fatal(err)
	}
	return out
}

func (w *World) Expect(b *models.Booking, status, paymentStatus string) *models.Booking {
	w.T.Helper()
	got := w.Reload(b)
	if got.Status != status || got.PaymentStatus != paymentStatus {
		w.T.Fatalf("booking %d is %s/%s, want %s/%s", b.ID, got.Status, got.PaymentStatus, status, paymentStatus)
	}
	return got
}

func (w *World) RefundsOf(b *models.Booking) []models.Refund {
	w.T.Helper()
	var out []models.Refund
	if err := w.DB.Order("id").Find(&out, "booking_id = ?", b.ID).Error; err != nil {
		w.T.Fatal(err)
	}
	return out
}

// mails counts queued messages of a type.
func (w *World) Mails(kind string) int64 {
	w.T.Helper()
	var n int64
	if err := w.DB.Model(&models.Notification{}).Where("type = ?", kind).Count(&n).Error; err != nil {
		w.T.Fatal(err)
	}
	return n
}

func (w *World) Slots(service *models.Service, date string) []string {
	w.T.Helper()
	got, err := w.Availability.Slots(w.Ctx, w.Provider, availability.Query{Minutes: service.Duration, ServiceID: service.ID}, testutil.MustDate(w.T, date))
	if err != nil {
		w.T.Fatal(err)
	}
	out := []string{}
	for _, s := range got {
		out = append(out, s.StartTime)
	}
	return out
}

func (w *World) Run(job func(context.Context) error) {
	w.T.Helper()
	if err := job(w.Ctx); err != nil {
		w.T.Fatal(err)
	}
}

// WantErr fails the test unless err matches want.
func WantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: err = %v, want %v", what, err, want)
	}
}

// Call sends a JSON request to the booking and payment endpoints as user (nil
// is anonymous).
func (w *World) Call(user *models.User, method, path string, payload any) (int, map[string]any) {
	w.T.Helper()
	return authtest.Call(w.T, w.app, user, method, path, payload)
}

// Webhook posts a raw notification to the public endpoint.
func (w *World) Webhook(body []byte) int {
	res := httptest.NewRecorder()
	w.app.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/api/payments/webhook", bytes.NewReader(body)))
	return res.Code
}

// CheckLedger compares the books with the payments and refunds they are made of.
// It runs after every test with a World.
func (w *World) CheckLedger() {
	w.T.Helper()
	var wrong []struct {
		ID                              uint
		Paid, Returned, Payment, Refund int64
	}
	if err := w.DB.Raw(`SELECT * FROM (SELECT b.id,
			COALESCE((SELECT SUM(received_amount) FROM payments p WHERE p.booking_id = b.id AND p.status IN ('succeeded', 'refunded')), 0) AS paid,
			COALESCE((SELECT SUM(amount) FROM refunds r WHERE r.booking_id = b.id AND r.status <> 'dismissed'), 0) AS returned,
			COALESCE((SELECT SUM(amount) FROM ledger_entries e WHERE e.booking_id = b.id AND e.kind = 'payment'), 0) AS payment,
			COALESCE((SELECT SUM(amount) FROM ledger_entries e WHERE e.booking_id = b.id AND e.kind = 'refund'), 0) AS refund
		FROM bookings b) t WHERE paid <> payment OR returned <> -refund`).Scan(&wrong).Error; err != nil {
		w.T.Errorf("check ledger: %v", err)
	}
	for _, b := range wrong {
		w.T.Errorf("booking %d: received %d and gave back %d, but the ledger says %d and %d", b.ID, b.Paid, b.Returned, b.Payment, b.Refund)
	}
}
