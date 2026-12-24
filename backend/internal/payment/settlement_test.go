package payment_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

func TestMain(m *testing.M) { os.Exit(testutil.Main(m)) }

func TestPaidBookingIsConfirmed(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	if b.Status != models.BookingStatusPending || b.Payment.RedirectURL == "" || !b.ExpiresAt.Equal(w.Clock.Now().Add(30*time.Minute)) {
		t.Fatalf("new booking = %+v, payment %+v", b, b.Payment)
	}
	order := w.Gateway.Order(b.Payment.OrderID)
	if order.Amount != 150000 || !order.ExpiresAt.Equal(*b.ExpiresAt) {
		t.Fatalf("gateway order = %+v; it must expire together with the hold at %s", order, b.ExpiresAt)
	}
	if !strings.HasPrefix(order.FinishURL, "https://app.example.test/bookings/") {
		t.Fatalf("return url = %s", order.FinishURL)
	}

	w.Pay(b.Payment.OrderID, "pending", "bank_transfer")
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentPending)
	w.Pay(b.Payment.OrderID, "settlement", "")
	got := w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	if got.Payment.PaidAt == nil || got.Payment.PaymentType != "bank_transfer" || got.ExpiresAt != nil {
		t.Fatalf("payment = %+v", got.Payment)
	}
	for _, kind := range []string{models.NotificationTypeBookingConfirmationCustomer, models.NotificationTypeBookingConfirmationProvider, models.NotificationTypePaymentReceipt} {
		if n := w.Mails(kind); n != 1 {
			t.Errorf("%d messages of type %s, want 1", n, kind)
		}
	}

	// The same notification again, and a stale one that says "pending".
	repeated := w.Gateway.Notification(b.Payment.OrderID)
	for range 3 {
		if code := w.Webhook(repeated); code != 200 {
			t.Fatalf("repeated webhook = %d", code)
		}
	}
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
	if n := w.Mails(models.NotificationTypePaymentReceipt); n != 1 {
		t.Errorf("%d receipts after repeated webhooks", n)
	}
}

func TestOutOfOrderAndForgedWebhooks(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	order := b.Payment.OrderID
	if err := w.Gateway.SetStatus(order, "pending", "qris"); err != nil {
		t.Fatal(err)
	}
	pending := w.Gateway.Notification(order)

	// transaction_status is not signed: turning a real "pending" notification
	// into a "settlement" must not confirm anything.
	var forged map[string]any
	if err := json.Unmarshal(pending, &forged); err != nil {
		t.Fatal(err)
	}
	forged["transaction_status"] = "settlement"
	raw, _ := json.Marshal(forged)
	if code := w.Webhook(raw); code != 200 {
		t.Fatalf("tampered status = %d", code)
	}
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentPending)

	forged["signature_key"] = strings.Repeat("0", 128)
	raw, _ = json.Marshal(forged)
	if code := w.Webhook(raw); code != http.StatusUnauthorized {
		t.Fatalf("bad signature = %d", code)
	}
	if code := w.Webhook([]byte("{")); code != http.StatusBadRequest {
		t.Fatalf("malformed body = %d", code)
	}

	w.Pay(order, "settlement", "qris")
	if code := w.Webhook(pending); code != 200 {
		t.Fatalf("late pending = %d", code)
	}
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
}

func TestWebhookIsRetriedWhenTheGatewayCannotAnswer(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	_ = w.Gateway.SetStatus(b.Payment.OrderID, "settlement", "qris")
	body := w.Gateway.Notification(b.Payment.OrderID)
	w.Gateway.SetFailures(fakemidtrans.Failures{Status: 500})
	if code := w.Webhook(body); code != http.StatusServiceUnavailable {
		t.Fatalf("status API down = %d, want 503 so that Midtrans retries", code)
	}
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentPending)
	w.Gateway.SetFailures(fakemidtrans.Failures{})
	if code := w.Webhook(body); code != 200 {
		t.Fatalf("retry = %d", code)
	}
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
}

func TestWrongAmountIsNeverConfirmed(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	w.DB.Model(&models.Payment{}).Where("id = ?", b.Payment.ID).Update("amount", 200000)
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentPending)
	refunds := w.RefundsOf(b)
	if len(refunds) != 1 || refunds[0].Amount != 150000 || refunds[0].Status != models.RefundStatusManualRequired || refunds[0].Reason != models.RefundReasonAmountMismatch {
		t.Fatalf("refunds = %+v; the money that did arrive needs a human", refunds)
	}
}

func TestDeniedPaymentCanBeRetried(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	w.Pay(b.Payment.OrderID, "deny", "credit_card")
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentFailed)
	again, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID)
	if err != nil || again.Payment.OrderID != b.Payment.OrderID || again.Payment.RedirectURL == "" {
		t.Fatalf("pay again = %+v, %v; the hosted page of the same order accepts another try", again, err)
	}
	w.Pay(b.Payment.OrderID, "settlement", "credit_card")
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
}

func TestPayAgainAfterTheAttemptEnded(t *testing.T) {
	for _, status := range []string{"expire", "cancel"} {
		t.Run(status, func(t *testing.T) {
			w := testworld.New(t)
			b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
			w.Pay(b.Payment.OrderID, status, "bank_transfer")
			w.Expect(b, models.BookingStatusPending, models.BookingPaymentFailed)
			w.Clock.Advance(10 * time.Minute)

			again, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID)
			if err != nil || again.Payment.OrderID == b.Payment.OrderID || again.Payment.RedirectURL == "" {
				t.Fatalf("pay again = %+v, %v", again, err)
			}
			if got := w.Gateway.Order(again.Payment.OrderID); !got.ExpiresAt.Equal(*b.ExpiresAt) {
				t.Fatalf("new attempt expires at %s, want the end of the hold %s", got.ExpiresAt, b.ExpiresAt)
			}
			w.Pay(again.Payment.OrderID, "settlement", "qris")
			w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)

			// The first attempt is paid after all: the customer gets it back.
			w.Pay(b.Payment.OrderID, "settlement", "qris")
			w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
			refunds := w.RefundsOf(b)
			if len(refunds) != 1 || refunds[0].Reason != models.RefundReasonDuplicatePayment || refunds[0].Amount != 150000 {
				t.Fatalf("refunds = %+v", refunds)
			}
			w.Run(w.Payments.ProcessRefunds)
			w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
			if n := w.Mails(models.NotificationTypeRefundStarted); n != 1 {
				t.Errorf("customer was told %d times about the second payment", n)
			}
		})
	}
}

func TestPayFindsOutAboutALostNotification(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	_ = w.Gateway.SetStatus(b.Payment.OrderID, "settlement", "qris")
	got, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID)
	if err != nil || got.Status != models.BookingStatusConfirmed || w.Gateway.Creates() != 1 {
		t.Fatalf("pay on a paid booking = %+v, %v; it must not open a second payment", got, err)
	}
}

func TestConcurrentPayOpensOnePage(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	w.Pay(b.Payment.OrderID, "expire", "qris")
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if _, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID); err != nil && !errors.Is(err, payment.ErrInProgress) {
				t.Errorf("pay: %v", err)
			}
		})
	}
	wg.Wait()
	var open int64
	w.DB.Model(&models.Payment{}).Where("booking_id = ? AND status IN ?", b.ID, models.OpenPaymentStatuses).Count(&open)
	if open != 1 || w.Gateway.Creates() != 2 {
		t.Fatalf("%d open payments and %d gateway transactions, want 1 and 2", open, w.Gateway.Creates())
	}
}

func TestGatewayFailureReleasesTheSlot(t *testing.T) {
	w := testworld.New(t)
	w.Gateway.SetFailures(fakemidtrans.Failures{Create: 500})
	in := w.Input(w.Paid, testworld.Tomorrow, "10:00")
	in.IdempotencyKey = "k"
	_, err := w.Bookings.Create(w.Ctx, in)
	testworld.WantErr(t, "gateway down", err, payment.ErrUnavailable)
	if got := w.Slots(w.Paid, testworld.Tomorrow); got[1] != "10:00" {
		t.Fatalf("slot is still held: %v", got)
	}
	var open int64
	w.DB.Model(&models.Payment{}).Where("status IN ?", models.OpenPaymentStatuses).Count(&open)
	if open != 0 {
		t.Fatalf("%d open payments without a page", open)
	}
	// The client retries with the same key once the gateway is back.
	w.Gateway.SetFailures(fakemidtrans.Failures{})
	if _, err := w.Bookings.Create(w.Ctx, in); err != nil {
		t.Fatalf("retry with the same key: %v", err)
	}
}

func TestSlotConflictNeverReachesTheGateway(t *testing.T) {
	w := testworld.New(t)
	w.Book(w.Free, testworld.Tomorrow, "10:00")
	_, err := w.Bookings.Create(w.Ctx, w.Input(w.Paid, testworld.Tomorrow, "10:00"))
	testworld.WantErr(t, "conflict", err, booking.ErrSlotTaken)
	if n := w.Gateway.Creates(); n != 0 {
		t.Fatalf("%d payable transactions were left behind", n)
	}
}

func TestUnpaidBookingExpires(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	w.Clock.Advance(29 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentPending)

	w.Clock.Advance(time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	w.Run(w.Bookings.ExpireHolds)
	w.Expect(b, models.BookingStatusExpired, models.BookingPaymentPending)
	if got := w.Slots(w.Paid, testworld.Tomorrow); got[1] != "10:00" {
		t.Fatalf("slot is still held: %v", got)
	}
	if n := w.Mails(models.NotificationTypeBookingExpired); n != 1 {
		t.Errorf("%d expiry messages, want 1", n)
	}
	_, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID)
	testworld.WantErr(t, "pay after expiry", err, booking.ErrNotPayable)
}

func TestExpiryChecksTheGatewayFirst(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	_ = w.Gateway.SetStatus(b.Payment.OrderID, "settlement", "qris") // webhook lost
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)

	// With the gateway down the slot is still freed on time.
	other := w.Book(w.Paid, testworld.Tomorrow, "12:00")
	w.Gateway.SetFailures(fakemidtrans.Failures{Status: 500})
	w.Clock.Advance(31 * time.Minute)
	w.Run(w.Bookings.ExpireHolds)
	w.Expect(other, models.BookingStatusExpired, models.BookingPaymentPending)
}

func TestLatePayment(t *testing.T) {
	expire := func(w *testworld.World) *models.Booking {
		b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
		w.Pay(b.Payment.OrderID, "pending", "qris")
		w.Clock.Advance(31 * time.Minute)
		w.DB.Model(&models.Booking{}).Where("id = ?", b.ID).Update("status", models.BookingStatusExpired)
		return b
	}
	t.Run("slot still free", func(t *testing.T) {
		w := testworld.New(t)
		b := expire(w)
		w.Pay(b.Payment.OrderID, "settlement", "qris")
		w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)
		if n := len(w.RefundsOf(b)); n != 0 {
			t.Fatalf("%d refunds for a revived booking", n)
		}
	})
	t.Run("slot taken", func(t *testing.T) {
		w := testworld.New(t)
		b := expire(w)
		winner := w.Book(w.Free, testworld.Tomorrow, "10:30")
		w.Pay(b.Payment.OrderID, "settlement", "qris")
		w.Expect(winner, models.BookingStatusConfirmed, models.BookingPaymentNotRequired)
		w.Expect(b, models.BookingStatusExpired, models.BookingPaymentRefundPending)
		w.Run(w.Payments.ProcessRefunds)
		w.Expect(b, models.BookingStatusExpired, models.BookingPaymentRefunded)
		refunds := w.RefundsOf(b)
		if len(refunds) != 1 || refunds[0].Amount != 150000 || refunds[0].Reason != models.RefundReasonLatePayment || refunds[0].Status != models.RefundStatusSucceeded {
			t.Fatalf("refunds = %+v", refunds)
		}
		if w.Gateway.Order(b.Payment.OrderID).Status != "refund" {
			t.Fatal("the gateway did not pay it back")
		}
	})
	t.Run("appointment already over", func(t *testing.T) {
		w := testworld.New(t)
		b := expire(w)
		w.Clock.Advance(72 * time.Hour)
		w.Pay(b.Payment.OrderID, "settlement", "qris")
		w.Expect(b, models.BookingStatusExpired, models.BookingPaymentRefundPending)
	})
	t.Run("cancelled by the customer", func(t *testing.T) {
		w := testworld.New(t)
		b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
		w.Pay(b.Payment.OrderID, "pending", "qris")
		if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "batal"); err != nil {
			t.Fatal(err)
		}
		if got := w.Gateway.Order(b.Payment.OrderID).Status; got != "expire" {
			t.Fatalf("gateway status after cancelling = %s; the page must stop accepting money", got)
		}
		w.Pay(b.Payment.OrderID, "settlement", "qris")
		w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefundPending)
	})
}

func TestReconciliationFindsLostNotifications(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	_ = w.Gateway.SetStatus(b.Payment.OrderID, "settlement", "qris")
	w.Run(w.Payments.Reconcile)
	w.Expect(b, models.BookingStatusPending, models.BookingPaymentPending) // not due yet
	w.Clock.Advance(3 * time.Minute)
	w.Gateway.SetFailures(fakemidtrans.Failures{Status: 503})
	if err := w.Payments.Reconcile(w.Ctx); err == nil {
		t.Fatal("a failed query must be reported")
	}
	w.Gateway.SetFailures(fakemidtrans.Failures{})
	w.Clock.Advance(6 * time.Minute)
	w.Run(w.Payments.Reconcile)
	w.Expect(b, models.BookingStatusConfirmed, models.BookingPaymentPaid)

	// Nobody ever opened this one. Once it cannot be paid any more it is closed.
	other := w.Book(w.Paid, testworld.Tomorrow, "12:00")
	for range 12 {
		w.Clock.Advance(10 * time.Minute)
		w.Run(w.Payments.Reconcile)
	}
	if got := w.Reload(other).Payment; got.Status != models.PaymentStatusExpired || got.NextCheckAt != nil {
		t.Fatalf("abandoned payment = %+v", got)
	}
}

func TestCancellationRefunds(t *testing.T) {
	tests := []struct {
		name    string
		by      string
		advance time.Duration
		refund  int64
		status  string
	}{
		{"customer before the cutoff", models.CancelledByCustomer, 0, 150000, models.BookingPaymentRefunded},
		{"customer after the cutoff", models.CancelledByCustomer, 7 * time.Hour, 0, models.BookingPaymentPaid},
		{"provider after the cutoff", models.CancelledByProvider, 7 * time.Hour, 150000, models.BookingPaymentRefunded},
		{"admin after the cutoff", models.CancelledByAdmin, 7 * time.Hour, 150000, models.BookingPaymentRefunded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := testworld.New(t)
			b := w.BookPaid(testworld.Tomorrow, "14:00") // cutoff: today 14:00, in six hours
			w.Clock.Advance(tt.advance)
			if got := booking.TermsFor(b, w.Clock.Now()).RefundAmount; tt.by == models.CancelledByCustomer && got != tt.refund {
				t.Fatalf("the customer is promised %d, want %d", got, tt.refund)
			}
			// Tightening the rule later does not change this customer's terms.
			w.DB.Model(w.Provider).Update("cancellation_cutoff_hours", 720)
			for range 2 {
				if err := w.Bookings.Cancel(w.Ctx, b.ID, tt.by, "alasan"); err != nil {
					t.Fatal(err)
				}
			}
			w.Run(w.Payments.ProcessRefunds)
			w.Run(w.Payments.ProcessRefunds)
			w.Expect(b, models.BookingStatusCancelled, tt.status)
			var total int64
			for _, r := range w.RefundsOf(b) {
				total += r.Amount
			}
			if total != tt.refund || w.Gateway.RefundsAccepted() != len(w.RefundsOf(b)) {
				t.Fatalf("refunded %d in %d gateway calls, want %d", total, w.Gateway.RefundsAccepted(), tt.refund)
			}
			if n := w.Mails(models.NotificationTypeBookingCancellationCustomer); n != 1 {
				t.Errorf("%d cancellation messages", n)
			}
			if got := w.Slots(w.Paid, testworld.Tomorrow); got[5] != "14:00" {
				t.Errorf("slot not freed: %v", got)
			}
		})
	}
}

func TestConcurrentCancellationsRefundOnce(t *testing.T) {
	w := testworld.New(t)
	b := w.BookPaid(testworld.NextWeek, "10:00")
	var wg sync.WaitGroup
	for i := range 20 {
		by := models.CancelledByCustomer
		if i%2 == 0 {
			by = models.CancelledByProvider
		}
		wg.Go(func() {
			if err := w.Bookings.Cancel(w.Ctx, b.ID, by, "x"); err != nil {
				t.Errorf("cancel: %v", err)
			}
		})
	}
	wg.Wait()
	for range 5 {
		wg.Go(func() {
			if err := w.Payments.ProcessRefunds(w.Ctx); err != nil {
				t.Errorf("process: %v", err)
			}
		})
	}
	wg.Wait()
	if n := len(w.RefundsOf(b)); n != 1 || w.Gateway.RefundsAccepted() != 1 {
		t.Fatalf("%d refunds, %d paid out; want 1 and 1", n, w.Gateway.RefundsAccepted())
	}
}

func TestRefundThatTheGatewayCannotMake(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.NextWeek, "10:00")
	w.Pay(b.Payment.OrderID, "settlement", "bank_transfer")
	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	r := w.RefundsOf(b)[0]
	if r.Status != models.RefundStatusManualRequired {
		t.Fatalf("bank transfer refund is %s, want manual_required", r.Status)
	}
	w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefundPending)
	admin := testutil.CreateUser(t, w.DB, "admin")
	audited := 0
	audit := func(*gorm.DB, *models.Refund) error { audited++; return nil }
	if err := w.Payments.SettleRefund(w.Ctx, r.ID, admin.ID, "BCA 0099", audit); err != nil {
		t.Fatal(err)
	}
	testworld.WantErr(t, "settling twice", w.Payments.SettleRefund(w.Ctx, r.ID, admin.ID, "again", audit), payment.ErrRefundNotManual)
	w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
	r = w.RefundsOf(b)[0]
	if r.Reference != "BCA 0099" || r.CompletedBy == nil || *r.CompletedBy != admin.ID || audited != 1 {
		t.Fatalf("settled refund = %+v, audited %d", r, audited)
	}
	if n := w.Mails(models.NotificationTypeRefundCompleted); n != 1 {
		t.Errorf("%d completion messages", n)
	}
}

func TestRefundRetries(t *testing.T) {
	w := testworld.New(t)
	b := w.BookPaid(testworld.NextWeek, "10:00")
	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	w.Gateway.SetFailures(fakemidtrans.Failures{Refund: 500})
	w.Run(w.Payments.ProcessRefunds)
	r := w.RefundsOf(b)[0]
	if r.Status != models.RefundStatusPending || r.Attempts != 1 || r.LastError == "" {
		t.Fatalf("after a temporary failure: %+v", r)
	}
	w.Run(w.Payments.ProcessRefunds) // backing off
	if got := w.RefundsOf(b)[0].Attempts; got != 1 {
		t.Fatalf("retried immediately (%d attempts)", got)
	}
	for range 10 {
		w.Clock.Advance(3 * time.Hour)
		w.Run(w.Payments.ProcessRefunds)
	}
	if got := w.RefundsOf(b)[0]; got.Status != models.RefundStatusManualRequired {
		t.Fatalf("after many failures: %+v", got)
	}
	w.Gateway.SetFailures(fakemidtrans.Failures{})
	if err := w.Payments.RetryRefund(w.Ctx, r.ID, func(*gorm.DB, *models.Refund) error { return nil }); err != nil {
		t.Fatal(err)
	}
	w.Run(w.Payments.ProcessRefunds)
	w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
}

// The gateway accepted a refund but its answer was lost. The retry is rejected
// as a duplicate key, which must count as success and not as a second refund.
func TestRefundWhoseAnswerWasLost(t *testing.T) {
	w := testworld.New(t)
	b := w.BookPaid(testworld.NextWeek, "10:00")
	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	w.Run(w.Payments.ProcessRefunds)
	w.DB.Model(&models.Refund{}).Where("booking_id = ?", b.ID).Updates(map[string]any{"status": models.RefundStatusProcessing, "completed_at": nil, "locked_at": w.Clock.Now()})
	w.DB.Model(&models.Payment{}).Where("id = ?", b.Payment.ID).Update("status", models.PaymentStatusSucceeded)
	w.Clock.Advance(10 * time.Minute)
	w.Run(w.Payments.ProcessRefunds)
	if r := w.RefundsOf(b)[0]; r.Status != models.RefundStatusSucceeded || w.Gateway.RefundsAccepted() != 1 {
		t.Fatalf("refund = %+v after %d payouts", r, w.Gateway.RefundsAccepted())
	}
}

func TestRefundMadeInTheGatewayDashboard(t *testing.T) {
	t.Run("upcoming booking", func(t *testing.T) {
		w := testworld.New(t)
		b := w.BookPaid(testworld.NextWeek, "10:00")
		w.Pay(b.Payment.OrderID, "refund", "")
		w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
		if r := w.RefundsOf(b); len(r) != 1 || r[0].Reason != models.RefundReasonExternal || r[0].Amount != 150000 {
			t.Fatalf("refunds = %+v", r)
		}
		if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByProvider, "x"); err != nil {
			t.Fatal(err)
		}
		if n := len(w.RefundsOf(b)); n != 1 {
			t.Fatalf("cancelling afterwards added a refund (%d)", n)
		}
	})
	t.Run("settles a refund waiting for a human", func(t *testing.T) {
		w := testworld.New(t)
		b := w.Book(w.Paid, testworld.NextWeek, "10:00")
		w.Pay(b.Payment.OrderID, "settlement", "bank_transfer")
		if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
			t.Fatal(err)
		}
		w.Pay(b.Payment.OrderID, "refund", "")
		if r := w.RefundsOf(b); len(r) != 1 || r[0].Status != models.RefundStatusSucceeded {
			t.Fatalf("refunds = %+v; the queue must not ask for a second transfer", r)
		}
		w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
	})
}

func TestPaymentWithoutABookingIsReturned(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	w.DB.Exec("UPDATE bookings SET payment_id = NULL WHERE id = ?", b.ID)
	w.DB.Exec("UPDATE payments SET booking_id = NULL WHERE id = ?", b.Payment.ID)
	w.Pay(b.Payment.OrderID, "settlement", "qris")
	var r models.Refund
	if err := w.DB.First(&r, "payment_id = ?", b.Payment.ID).Error; err != nil || r.Reason != models.RefundReasonOrphanPayment || r.Amount != 150000 {
		t.Fatalf("refund = %+v, %v", r, err)
	}
}

func TestRefundQueueEndpoints(t *testing.T) {
	w := testworld.New(t)
	admin := testutil.CreateUser(t, w.DB, "admin")
	b := w.Book(w.Paid, testworld.NextWeek, "10:00")
	w.Pay(b.Payment.OrderID, "settlement", "bank_transfer")
	if err := w.Bookings.Cancel(w.Ctx, b.ID, models.CancelledByCustomer, "x"); err != nil {
		t.Fatal(err)
	}
	status, out := w.Call(admin, "GET", "/admin/refunds?status=manual_required", nil)
	list, _ := out["refunds"].([]any)
	if status != 200 || len(list) != 1 || list[0].(map[string]any)["customer_email"] != w.Customer.Email {
		t.Fatalf("queue = %d %v", status, out)
	}
	path := fmt.Sprintf("/admin/refunds/%d", w.RefundsOf(b)[0].ID)
	for _, tt := range []struct {
		user    *models.User
		method  string
		path    string
		payload any
		want    int
	}{
		{w.Customer, "GET", "/admin/refunds", nil, 403}, {nil, "GET", "/admin/refunds", nil, 401}, {admin, "GET", "/admin/refunds?status=nope", nil, 400},
		{admin, "POST", path + "/settle", map[string]any{"reference": " "}, 400}, {admin, "POST", "/admin/refunds/x/settle", nil, 404}, {admin, "POST", "/admin/refunds/999/retry", nil, 404},
		{admin, "POST", path + "/retry", nil, 200}, {admin, "POST", path + "/settle", map[string]any{"reference": "BCA"}, 409},
	} {
		if status, out := w.Call(tt.user, tt.method, tt.path, tt.payload); status != tt.want {
			t.Errorf("%s %s = %d %v, want %d", tt.method, tt.path, status, out, tt.want)
		}
	}
	w.Run(w.Payments.ProcessRefunds) // the gateway refuses a bank transfer again
	if status, out := w.Call(admin, "POST", path+"/settle", map[string]any{"reference": "BCA 123"}); status != 200 {
		t.Fatalf("settle = %d %v", status, out)
	}
	w.Expect(b, models.BookingStatusCancelled, models.BookingPaymentRefunded)
	var actions []string
	w.DB.Model(&models.AdminAudit{}).Order("id").Pluck("action", &actions)
	if len(actions) != 2 || actions[0] != "refund.retry" || actions[1] != "refund.settle" {
		t.Fatalf("audit log = %v", actions)
	}
}

// A business that was suspended or removed gets no new appointments, so money
// that arrives late for it goes back even though the slot is free.
func TestLatePaymentForAnUnavailableProvider(t *testing.T) {
	for name, change := range map[string]func(w *testworld.World) error{
		"suspended": func(w *testworld.World) error {
			return w.DB.Model(w.Provider).Update("status", models.ProviderSuspended).Error
		},
		"closed":  func(w *testworld.World) error { return w.DB.Model(w.Provider).Update("is_active", false).Error },
		"removed": func(w *testworld.World) error { return w.DB.Delete(w.Provider).Error },
	} {
		t.Run(name, func(t *testing.T) {
			w := testworld.New(t)
			b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
			w.Clock.Advance(31 * time.Minute)
			w.Run(w.Bookings.ExpireHolds)
			if err := change(w); err != nil {
				t.Fatal(err)
			}
			w.Pay(b.Payment.OrderID, "settlement", "qris")
			w.Expect(b, models.BookingStatusExpired, models.BookingPaymentRefundPending)
			if refunds := w.RefundsOf(b); len(refunds) != 1 || refunds[0].Amount != 150000 {
				t.Fatalf("refunds = %+v", refunds)
			}
		})
	}
}
