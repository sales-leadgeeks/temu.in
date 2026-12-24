package booking_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"temu.in/backend/internal/booking"
	"temu.in/backend/internal/fakemidtrans"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/payment"
	"temu.in/backend/internal/testutil"
	"temu.in/backend/internal/testworld"
)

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

// A request that read the payment before another one opened its page must use
// that page and not ask the gateway again.
func TestPayAfterAnotherRequestOpenedThePage(t *testing.T) {
	w := testworld.New(t)
	b := w.Book(w.Paid, testworld.Tomorrow, "10:00")
	testworld.WantErr(t, "lock an open payment", w.Payments.Lock(w.Ctx, b.Payment.ID), payment.ErrInProgress)
	for range 3 {
		var wg sync.WaitGroup
		w.DB.Model(b.Payment).Updates(map[string]any{"status": models.PaymentStatusCreated, "redirect_url": ""})
		before := w.Gateway.Creates()
		for range 20 {
			wg.Go(func() {
				got, err := w.Bookings.Pay(w.Ctx, b.ID, w.Customer.ID)
				if err != nil && !errors.Is(err, payment.ErrInProgress) {
					t.Errorf("pay: %v", err)
				}
				if err == nil && got.Payment.RedirectURL == "" {
					t.Error("no page to pay on")
				}
			})
		}
		wg.Wait()
		if n := w.Gateway.Creates() - before; n != 1 {
			t.Fatalf("the gateway was asked %d times for one page", n)
		}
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
