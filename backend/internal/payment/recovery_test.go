package payment_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func describe(w *testworld.World, b *models.Booking) string {
	g := w.Reload(b)
	s := fmt.Sprintf("booking %s/%s", g.Status, g.PaymentStatus)
	var payments []models.Payment
	w.DB.Order("id").Find(&payments, "booking_id = ?", b.ID)
	for _, p := range payments {
		s += fmt.Sprintf(" | payment %d (received %d) %s", p.Amount, p.ReceivedAmount, p.Status)
	}
	for _, r := range w.RefundsOf(b) {
		s += fmt.Sprintf(" | refund %d %s %s", r.Amount, r.Status, r.Reason)
	}
	return s
}

// dashboardRefund refunds at the gateway without telling the app.
func dashboardRefund(t *testing.T, w *testworld.World, order string, amount int64) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v2/"+order+"/refund", strings.NewReader(fmt.Sprintf(`{"refund_key":"dashboard-1","amount":%d}`, amount)))
	req.SetBasicAuth("sk", "")
	res := httptest.NewRecorder()
	w.Gateway.ServeHTTP(res, req)
	if !strings.Contains(res.Body.String(), `"status_code":"200"`) {
		t.Fatalf("dashboard refund: %s", res.Body)
	}
}

func cancel(t *testing.T, w *testworld.World, b *models.Booking, by string) {
	t.Helper()
	if err := w.Bookings.Cancel(w.Ctx, b.ID, by, "x"); err != nil {
		t.Fatal(err)
	}
}

// owed sums what the app still wants to pay out or has paid out.
func owed(w *testworld.World, b *models.Booking) (total int64) {
	for _, r := range w.RefundsOf(b) {
		if r.Status != models.RefundStatusDismissed {
			total += r.Amount
		}
	}
	return total
}

func TestDashboardRefundIsNeverPaidTwice(t *testing.T) {
	for name, tt := range map[string]struct {
		amount  int64
		webhook bool
	}{"full, webhook lost": {150000, false}, "full, webhook": {150000, true}, "partial, webhook lost": {100000, false}, "partial, webhook": {100000, true}} {
		t.Run(name, func(t *testing.T) {
			w := testworld.New(t)
			b := w.BookPaid(testworld.NextWeek, "10:00")
			cancel(t, w, b, models.CancelledByProvider)
			dashboardRefund(t, w, b.Payment.OrderID, tt.amount)
			if tt.webhook {
				if err := w.Gateway.Notify(w.Ctx, b.Payment.OrderID); err != nil {
					t.Fatal(err)
				}
			}
			for range 3 {
				w.Clock.Advance(3 * time.Hour)
				w.Run(w.Payments.ProcessRefunds)
			}
			w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
			var paidOut int64
			for _, r := range w.Gateway.Order(b.Payment.OrderID).Refunds {
				paidOut += r.Amount
			}
			if owed(w, b) != 150000 || paidOut != 150000 {
				t.Fatalf("paid out %d; %s", paidOut, describe(w, b))
			}
		})
	}
}

func TestUnsettledCardPayments(t *testing.T) {
	t.Run("refund becomes a void", func(t *testing.T) {
		w := testworld.New(t)
		b := w.Book(w.Paid, testworld.NextWeek, "10:00")
		w.Pay(b.Payment.OrderID, "capture", "credit_card")
		cancel(t, w, b, models.CancelledByProvider)
		w.Run(w.Payments.ProcessRefunds)
		w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
		if got := w.Gateway.Order(b.Payment.OrderID).Status; got != "cancel" {
			t.Fatalf("gateway status = %s", got)
		}
		// Hearing about our own void must not change anything.
		if err := w.Gateway.Notify(w.Ctx, b.Payment.OrderID); err != nil {
			t.Fatal(err)
		}
		if owed(w, b) != 150000 {
			t.Fatal(describe(w, b))
		}
	})
	t.Run("voided in the dashboard", func(t *testing.T) {
		w := testworld.New(t)
		b := w.Book(w.Paid, testworld.NextWeek, "10:00")
		w.Pay(b.Payment.OrderID, "capture", "credit_card")
		w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
		w.Pay(b.Payment.OrderID, "cancel", "credit_card")
		w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
		if owed(w, b) != 150000 {
			t.Fatal(describe(w, b))
		}
	})
	t.Run("a stale answer does not undo another method", func(t *testing.T) {
		w := testworld.New(t)
		b := w.BookPaid(testworld.NextWeek, "10:00")
		for _, status := range []string{"cancel", "expire", "pending", "deny"} {
			w.Pay(b.Payment.OrderID, status, "qris")
			w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
		}
	})
}

func TestPartialRefundOfAnUnseenPayment(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.NextWeek, "10:00")
	_ = w.Gateway.SetStatus(b.Payment.OrderID, "settlement", "qris") // notification lost
	dashboardRefund(t, w, b.Payment.OrderID, 50000)
	if err := w.Gateway.Notify(w.Ctx, b.Payment.OrderID); err != nil {
		t.Fatal(err)
	}
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	cancel(t, w, b, models.CancelledByProvider)
	w.Run(w.Payments.ProcessRefunds)
	w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
	if owed(w, b) != 150000 {
		t.Fatal(describe(w, b))
	}
}

func TestRefundsFollowTheMoneyReceived(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.NextWeek, "10:00")
	w.DB.Model(&models.Payment{}).Where("id = ?", b.Payment.ID).Update("amount", 200000)
	w.Pay(b.Payment.OrderID, "settlement", "qris") // 150,000 arrives
	again, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Pay(again.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	cancel(t, w, b, models.CancelledByProvider)
	if owed(w, b) != 300000 {
		t.Fatalf("300,000 arrived: %s", describe(w, b))
	}
}

func TestHoldLimitAcrossProviders(t *testing.T) {
	w := testworld.New(t)
	var wg sync.WaitGroup
	for range 12 {
		p := testutil.CreateProvider(t, w.DB, testutil.CreateUser(t, w.DB, "user").ID)
		s := testutil.CreateService(t, w.DB, p.ID, 60, 150000)
		for day := range 7 {
			testutil.CreateSchedule(t, w.DB, p.ID, day, "09:00", "17:00")
		}
		in := w.Input(s, testworld.Tomorrow, "10:00")
		in.ProviderID = p.ID
		wg.Go(func() { _, _ = w.Bookings.Create(w.Ctx, in) })
	}
	wg.Wait()
	var n int64
	w.DB.Model(&models.Booking{}).Where("user_id = ? AND status = 'pending'", w.Customer.ID).Count(&n)
	if n != 3 {
		t.Fatalf("%d holds, want 3", n)
	}
}

func TestHangingGatewayDoesNotKeepSlots(t *testing.T) {
	w := testworld.New(t)
	for i := range 10 {
		in := w.Input(w.Paid, []string{testworld.Tomorrow, testworld.NextWeek}[i/8], fmt.Sprintf("%02d:00", 9+i%8))
		in.UserID = testutil.CreateUser(t, w.DB, "user").ID
		if _, err := w.Bookings.Create(w.Ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	w.Clock.Advance(31 * time.Minute)
	w.Gateway.SetHang(time.Minute)
	defer w.Gateway.SetHang(0)
	start := time.Now()
	w.Run(w.Bookings.ExpireHolds)
	var left int64
	w.DB.Model(&models.Booking{}).Where("status = 'pending'").Count(&left)
	if left != 0 || time.Since(start) > 10*time.Second {
		t.Fatalf("%d slots still held after %s", left, time.Since(start))
	}
}

// Payments the old code gave up on are asked about once more.
func TestLegacyPaymentsAreCheckedAgain(t *testing.T) {
	for _, status := range []string{models.PaymentStatusFailed, models.PaymentStatusExpired, models.PaymentStatusCancelled} {
		w := testworld.New(t)
		paid, unpaid := w.Book(w.Paid, testworld.NextWeek, "10:00"), w.Book(w.Paid, testworld.NextWeek, "11:00")
		w.Book(w.Free, testworld.NextWeek, "12:00")
		w.DB.Exec("UPDATE bookings SET status = 'expired', payment_status = 'failed' WHERE id IN ?", []uint{paid.ID, unpaid.ID})
		w.DB.Exec("UPDATE payments SET status = ?, next_check_at = ?", status, w.Clock.Now()) // what migration 000009 does
		_ = w.Gateway.SetStatus(paid.Payment.OrderID, "settlement", "qris")
		w.Run(w.Payments.Reconcile)
		w.Expect(paid, models.BookingStatusConfirmed, models.BookingPaymentPaid)
		for range 60 {
			w.Clock.Advance(2 * time.Hour)
			w.Run(w.Payments.Reconcile)
		}
		var scheduled int64
		w.DB.Model(&models.Payment{}).Where("next_check_at IS NOT NULL").Count(&scheduled)
		if scheduled != 0 {
			t.Errorf("%s: %d payments are still being checked", status, scheduled)
		}
	}
}

func TestDismissedRefund(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.NextWeek, "10:00")
	w.Pay(b.Payment.OrderID, "settlement", "bank_transfer")
	cancel(t, w, b, models.CancelledByCustomer)
	admin := testutil.CreateUser(t, w.DB, "admin")
	path := fmt.Sprintf("/admin/refunds/%d/dismiss", w.RefundsOf(b)[0].ID)
	if status, _ := w.Call(admin, "POST", path, map[string]any{}); status != 400 {
		t.Fatalf("without a note: %d", status)
	}
	if status, out := w.Call(admin, "POST", path, map[string]any{"note": "sudah ditransfer kasir"}); status != 200 {
		t.Fatalf("dismiss: %d %v", status, out)
	}
	w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentPaid)
	if n := w.Mails(models.NotificationTypeRefundCompleted); n != 0 {
		t.Errorf("customer was told about a refund that did not happen")
	}
	noAudit := func(*gorm.DB, *models.Refund) error { return nil }
	testworld.WantErr(t, "dismiss twice", w.Payments.DismissRefund(w.Ctx, w.RefundsOf(b)[0].ID, admin.ID, "x", noAudit), payment.ErrRefundNotManual)
}

// Four replicas run every job while customers pay, move and cancel. Whatever
// the interleaving, each booking must end with the money its state implies.
func TestMoneyMatchesEveryOutcome(t *testing.T) {
	starts := []string{"09:00", "10:00", "11:00", "12:00", "13:00", "14:00", "15:00", "16:00"}
	for round := range 3 {
		w := testworld.New(t)
		var bookings []*models.Booking
		var customers []uint
		for i, start := range starts {
			customer := testutil.CreateUser(t, w.DB, "user").ID
			in := w.Input(w.Paid, testworld.NextWeek, start)
			in.UserID = customer
			b, err := w.Bookings.Create(w.Ctx, in)
			if err != nil {
				t.Fatal(err)
			}
			_ = w.Gateway.SetStatus(b.Payment.OrderID, []string{"settlement", "pending"}[i%2], "qris")
			bookings, customers = append(bookings, b), append(customers, customer)
		}
		w.Clock.Advance([]time.Duration{3 * time.Minute, 31 * time.Minute, 3 * time.Minute}[round])

		var wg sync.WaitGroup
		for replica := range 4 {
			wg.Go(func() {
				for range 3 {
					for _, job := range []func(context.Context) error{w.Bookings.ExpireHolds, w.Payments.Reconcile, w.Payments.ProcessRefunds, w.Bookings.Housekeep} {
						if err := job(w.Ctx); err != nil {
							t.Errorf("job: %v", err)
						}
					}
				}
			})
			for i, b := range bookings {
				wg.Go(func() { _, _ = w.Bookings.Pay(w.Ctx, b.ID, customers[i]) })
				wg.Go(func() { _ = w.Gateway.Notify(w.Ctx, b.Payment.OrderID) })
				wg.Go(func() {
					in := w.Input(w.Paid, "2030-01-15", starts[(i+replica)%len(starts)])
					_ = w.Bookings.Reschedule(w.Ctx, b.ID, customers[i], in.Date, in.Start, in.End)
				})
				if (i+replica)%3 == 0 {
					wg.Go(func() { _ = w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x") })
				}
			}
		}
		wg.Wait()
		for range 4 {
			w.Clock.Advance(time.Hour)
			w.Run(w.Bookings.ExpireHolds)
			w.Run(w.Payments.Reconcile)
			w.Run(w.Payments.ProcessRefunds)
		}
		for _, b := range bookings {
			var orders []string
			w.DB.Model(&models.Payment{}).Where("booking_id = ?", b.ID).Pluck("order_id", &orders)
			var kept int64
			for _, id := range orders {
				if o := w.Gateway.Order(id); o != nil && (o.Status == "settlement" || o.Status == "refund") {
					kept += o.Amount
					for _, r := range o.Refunds {
						kept -= r.Amount
					}
				}
			}
			want := int64(0)
			if w.Reload(b).Status == models.BookingStatusConfirmed {
				want = 150000
			}
			if kept != want {
				t.Errorf("round %d: kept %d, want %d: %s", round, kept, want, describe(w, b))
			}
		}
	}
}
