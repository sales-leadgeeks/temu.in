package payment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/database"
	"temu.in/backend/internal/localtime"
	"temu.in/backend/internal/models"
	"temu.in/backend/internal/promo"
)

// Sync asks the gateway for the current state of an order and applies it to
// the payment and its booking. Webhooks, the customer's return and the
// reconciliation job all end here, so a notification that is lost, repeated or
// out of order cannot produce a different outcome.
func (s *Service) Sync(ctx context.Context, orderID string) (*models.Payment, error) {
	var p models.Payment
	err := s.db.WithContext(ctx).First(&p, "order_id = ?", orderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrPaymentUnknown
	}
	if err != nil {
		return nil, fmt.Errorf("load payment: %w", err)
	}

	remote, err := s.provider.GetTransaction(ctx, orderID)
	if errors.Is(err, ErrTransactionNotFound) {
		// The customer has not chosen a payment method. Past the deadline the
		// page is closed too, so nothing can arrive any more.
		if !p.Open() {
			return &p, s.stopChecking(s.db.WithContext(ctx), &p)
		}
		if p.ExpiresAt != nil && s.now().Before(p.ExpiresAt.Add(expiryGrace)) {
			return &p, nil
		}
		remote, err = &Transaction{OrderID: orderID, Status: models.PaymentStatusExpired, Amount: p.Amount}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query payment status: %w", err)
	}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return s.settle(tx, &p, remote) }); err != nil {
		return nil, fmt.Errorf("settle payment %d: %w", p.ID, err)
	}
	return &p, nil
}

// settle applies the gateway's state. p is replaced with the locked row.
func (s *Service) settle(tx *gorm.DB, p *models.Payment, remote *Transaction) error {
	var booking *models.Booking
	var err error
	if p.BookingID != nil {
		if remote.Status == models.PaymentStatusSucceeded || remote.Status == models.PaymentStatusRefunded {
			// Confirming may have to take the slot again.
			var providerID string
			if err := tx.Model(&models.Booking{}).Where("id = ?", *p.BookingID).Pluck("provider_id", &providerID).Error; err != nil {
				return err
			}
			if _, err := LockProvider(tx, providerID); err != nil {
				return fmt.Errorf("lock provider: %w", err)
			}
		}
		if booking, err = lockRow[models.Booking](tx, *p.BookingID); err != nil {
			return fmt.Errorf("lock booking: %w", err)
		}
	}
	locked, err := lockRow[models.Payment](tx, p.ID)
	if err != nil {
		return fmt.Errorf("lock payment: %w", err)
	}
	*p = *locked

	if remote.DisputedPart {
		slog.ErrorContext(tx.Statement.Context, "a bank took back part of a payment; look up the amount at Midtrans and record it by hand", "payment_id", p.ID)
	}
	switch {
	case remote.Status == models.PaymentStatusSucceeded:
		err = s.applySuccess(tx, booking, p, remote)
	case remote.Status == models.PaymentStatusRefunded:
		err = s.applyRefunded(tx, booking, p, remote)
	case remote.Status == models.PaymentStatusCancelled && p.Status == models.PaymentStatusSucceeded && p.PaymentType == "credit_card":
		// A captured card payment that was voided before it settled: the
		// customer is not charged. No other method goes from paid to cancelled.
		remote.Refunds = []Refunded{{Key: "void", Amount: p.ReceivedAmount}}
		err = s.applyRefunded(tx, booking, p, remote)
	default:
		err = s.applyUnpaid(tx, booking, p, remote)
	}
	if err != nil || p.Open() {
		return err
	}
	if booking != nil {
		if err := s.ledger.Sync(tx, booking.ID, s.now()); err != nil {
			return err
		}
	}
	return s.stopChecking(tx, p)
}

// stopChecking ends reconciliation of a payment whose state is final.
func (s *Service) stopChecking(tx *gorm.DB, p *models.Payment) error {
	if p.NextCheckAt == nil {
		return nil
	}
	p.NextCheckAt = nil
	return tx.Model(&models.Payment{}).Where("id = ?", p.ID).Update("next_check_at", nil).Error
}

func (s *Service) updatePayment(tx *gorm.DB, p *models.Payment, remote *Transaction, status string) error {
	updates := map[string]any{"status": status}
	if remote.TransactionID != "" {
		updates["transaction_id"] = remote.TransactionID
		p.TransactionID = remote.TransactionID
	}
	if remote.PaymentType != "" {
		updates["payment_type"] = remote.PaymentType
		p.PaymentType = remote.PaymentType
	}
	if status == models.PaymentStatusSucceeded && p.PaidAt == nil {
		p.PaidAt = new(s.now())
		p.ReceivedAmount = remote.Amount
		updates["paid_at"], updates["received_amount"] = p.PaidAt, p.ReceivedAmount
	}
	p.Status = status
	return tx.Model(&models.Payment{}).Where("id = ?", p.ID).Updates(updates).Error
}

// applyUnpaid handles pending, failed, expired and cancelled.
func (s *Service) applyUnpaid(tx *gorm.DB, b *models.Booking, p *models.Payment, remote *Transaction) error {
	if !p.Open() || (p.Status == remote.Status && p.PaymentType == remote.PaymentType) {
		return nil
	}
	if err := s.updatePayment(tx, p, remote, remote.Status); err != nil {
		return err
	}
	if b == nil || b.Status != models.BookingStatusPending || b.PaymentID == nil || *b.PaymentID != p.ID {
		return nil
	}
	// The hold is not touched: until it ends the customer can pay again, and
	// the expiry job ends it.
	status := models.BookingPaymentFailed
	if remote.Status == models.PaymentStatusPending {
		status = models.BookingPaymentPending
	}
	return tx.Model(&models.Booking{}).Where("id = ?", b.ID).Update("payment_status", status).Error
}

func (s *Service) applySuccess(tx *gorm.DB, b *models.Booking, p *models.Payment, remote *Transaction) error {
	if p.Status == models.PaymentStatusSucceeded || p.Status == models.PaymentStatusRefunded {
		return nil
	}
	if err := s.updatePayment(tx, p, remote, models.PaymentStatusSucceeded); err != nil {
		return err
	}
	if remote.Amount != p.Amount {
		// Never confirm on the wrong amount, and never keep it either.
		slog.ErrorContext(tx.Statement.Context, "gateway reports a different amount", "payment_id", p.ID, "expected", p.Amount, "paid", remote.Amount)
		_, err := s.newRefund(tx, p, b, models.RefundReasonAmountMismatch, models.RefundStatusManualRequired)
		return err
	}
	if b == nil {
		_, err := s.newRefund(tx, p, nil, models.RefundReasonOrphanPayment, "")
		return err
	}

	switch {
	case b.PaymentStatus == models.BookingPaymentPaid:
		// Two attempts were both paid.
		return s.refundUnusable(tx, p, b, models.RefundReasonDuplicatePayment)
	case b.Status == models.BookingStatusPending:
		return s.confirm(tx, b, p)
	case b.Status == models.BookingStatusExpired && b.StartsAt.After(s.now()) && bookable(tx, b):
		// Paid after the hold ended: take the slot again if nobody else did, and if
		// the discount was not given to somebody else.
		fits, err := promo.StillFits(tx, b)
		if err != nil {
			return err
		}
		if !fits {
			return s.refundUnusable(tx, p, b, models.RefundReasonLatePayment)
		}
		err = s.confirm(tx, b, p)
		if database.IsOverlap(err) {
			return s.refundUnusable(tx, p, b, models.RefundReasonLatePayment)
		}
		return err
	default:
		// Expired in the past, or cancelled by a person: a payment does not
		// overrule that decision.
		return s.refundUnusable(tx, p, b, models.RefundReasonLatePayment)
	}
}

// bookable is false for a business that is suspended, removed or closed for
// bookings, and for a person who no longer works there: no new appointments,
// not even a revived one.
func bookable(tx *gorm.DB, b *models.Booking) bool {
	var p models.ServiceProvider
	var person models.Staff
	return tx.First(&p, "id = ?", b.ProviderID).Error == nil && p.Bookable() &&
		tx.First(&person, "id = ?", b.StaffID).Error == nil && person.IsActive
}

// confirm marks a booking paid and confirmed. The update runs in a savepoint,
// so an overlap error leaves tx usable.
func (s *Service) confirm(tx *gorm.DB, b *models.Booking, p *models.Payment) error {
	err := tx.Transaction(func(sp *gorm.DB) error {
		return sp.Model(&models.Booking{}).Where("id = ?", b.ID).Updates(map[string]any{
			"status": models.BookingStatusConfirmed, "payment_status": models.BookingPaymentPaid, "payment_id": p.ID, "expires_at": nil,
		}).Error
	})
	if err != nil {
		return err
	}
	b.Status, b.PaymentStatus = models.BookingStatusConfirmed, models.BookingPaymentPaid
	if err := s.keepSeries(tx, b, b.ExpiresAt); err != nil {
		return err
	}
	if err := StopWaiting(tx, b); err != nil {
		return err
	}
	if err := s.outbox.BookingConfirmed(tx, b.ID); err != nil {
		return err
	}
	return s.outbox.PaymentReceipt(tx, b.ID, p)
}

// keepSeries gives the later appointments of a series their real deadline once an
// earlier one is paid. Until then they are only held as long as the first one.
// heldUntil is when that hold ended: appointments that ended with it come back
// if the payment was only noticed afterwards and their time is still free.
func (s *Service) keepSeries(tx *gorm.DB, b *models.Booking, heldUntil *time.Time) error {
	if b.SeriesID == nil {
		return nil
	}
	var later []models.Booking
	q := tx.Where("series_id = ? AND id > ? AND NOT is_offer", *b.SeriesID, b.ID)
	if heldUntil != nil {
		q = q.Where("status = ? OR (status = ? AND expires_at = ?)", models.BookingStatusPending, models.BookingStatusExpired, *heldUntil)
	} else {
		q = q.Where("status = ?", models.BookingStatusPending)
	}
	if err := q.Order("id").Find(&later).Error; err != nil {
		return fmt.Errorf("load series: %w", err)
	}
	for i := range later {
		one := &later[i]
		due := one.PaymentDue()
		if one.Status == models.BookingStatusExpired && (!due.After(s.now()) || !bookable(tx, one)) {
			continue
		}
		err := tx.Transaction(func(sp *gorm.DB) error {
			return sp.Model(&models.Booking{}).Where("id = ? AND status = ? AND expires_at < ?", one.ID, one.Status, due).
				Updates(map[string]any{"status": models.BookingStatusPending, "expires_at": due}).Error
		})
		if err != nil && !database.IsOverlap(err) {
			return fmt.Errorf("extend series: %w", err)
		}
	}
	return nil
}

// StopWaiting closes the waitlist entry of a customer who now has an appointment
// for that service and day.
func StopWaiting(tx *gorm.DB, b *models.Booking) error {
	if b.UserID == nil || b.ServiceID == nil {
		return nil
	}
	if err := tx.Model(&models.WaitlistEntry{}).Where("user_id = ? AND service_id = ? AND date = ? AND status = ?", *b.UserID, *b.ServiceID, b.BookingDate.Format(localtime.DateLayout), models.WaitlistWaiting).
		Update("status", models.WaitlistAccepted).Error; err != nil {
		return fmt.Errorf("leave waitlist: %w", err)
	}
	return nil
}

// refundUnusable returns a payment its booking cannot use and tells the
// customer.
func (s *Service) refundUnusable(tx *gorm.DB, p *models.Payment, b *models.Booking, reason string) error {
	refund, err := s.newRefund(tx, p, b, reason, "")
	if err != nil || refund == nil {
		return err
	}
	if b.PaymentStatus != models.BookingPaymentPaid {
		if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).
			Updates(map[string]any{"payment_status": models.BookingPaymentRefundPending, "payment_id": p.ID}).Error; err != nil {
			return err
		}
	}
	return s.outbox.RefundStarted(tx, refund)
}

// applyRefunded records refunds the gateway knows about, whether this app
// asked for them or somebody used the gateway's dashboard.
func (s *Service) applyRefunded(tx *gorm.DB, b *models.Booking, p *models.Payment, remote *Transaction) error {
	if p.Status == models.PaymentStatusRefunded {
		if !remote.Chargeback {
			return nil
		}
		var known int64
		if err := tx.Model(&models.Refund{}).Where("payment_id = ? AND refund_key = ?", p.ID, chargebackKey(p)).Count(&known).Error; err != nil {
			return fmt.Errorf("look for a chargeback: %w", err)
		}
		if known == 0 {
			slog.ErrorContext(tx.Statement.Context, "a payment was taken back after it was refunded; contest it at Midtrans", "payment_id", p.ID)
		}
		return nil
	}
	refunds := remote.Refunds
	// Midtrans lists refunds, but not what a bank took back.
	everything := remote.Chargeback || len(refunds) == 0
	if p.Status != models.PaymentStatusSucceeded {
		// The payment notification was lost; a refund implies it was paid. When
		// money is left the booking gets it, exactly as if the notification had
		// arrived first.
		var returned int64
		for _, r := range refunds {
			returned += r.Amount
		}
		if everything {
			returned = remote.Amount
		}
		var err error
		if returned < remote.Amount {
			err = s.applySuccess(tx, b, p, remote)
		} else {
			err = s.updatePayment(tx, p, remote, models.PaymentStatusSucceeded)
		}
		if err != nil {
			return err
		}
	}
	for i, r := range refunds {
		key := r.Key
		if key == "" || key == "void" {
			key = fmt.Sprintf("external_%s_%d", p.OrderID, i)
		}
		if err := s.recordRefund(tx, p, b, key, r.Amount); err != nil {
			return err
		}
	}
	if everything {
		done, err := sumRefunds(tx, p.ID, models.RefundStatusSucceeded)
		if err != nil {
			return err
		}
		if rest := p.ReceivedAmount - done; rest > 0 {
			if err := s.recordRefund(tx, p, b, chargebackKey(p), rest); err != nil {
				return err
			}
		}
	}
	if err := s.trimRefunds(tx, p); err != nil {
		return err
	}
	full, err := s.finishRefunds(tx, p, b)
	if err != nil || !full || b == nil {
		return err
	}
	if b.PaymentID == nil || *b.PaymentID != p.ID {
		return nil // a duplicate went back; the payment of the booking is still there
	}
	// Money for an upcoming appointment is gone: do not keep the slot.
	if (b.Status == models.BookingStatusConfirmed || b.Status == models.BookingStatusPending) && b.StartsAt.After(s.now()) {
		if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).Updates(map[string]any{
			"status": models.BookingStatusCancelled, "cancelled_by": models.CancelledBySystem, "cancelled_at": s.now(), "expires_at": nil,
		}).Error; err != nil {
			return err
		}
		return s.outbox.BookingCancelled(tx, b.ID, 0, nil, false)
	}
	return nil
}

func chargebackKey(p *models.Payment) string { return "chargeback_" + p.OrderID }

// checkDelay spaces out reconciliation: often while a customer may be paying,
// rarely after that.
func checkDelay(count int) time.Duration {
	delays := []time.Duration{2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute, time.Hour, 6 * time.Hour}
	return delays[min(count, len(delays)-1)]
}

// maxChecks gives up after about a week; the payment window is long over.
const maxChecks = 30

// Reconcile queries the gateway for open payments whose notification may have
// been lost. Rows are claimed by moving next_check_at forward, so replicas do
// not repeat each other's work and a failed query is retried later.
func (s *Service) Reconcile(ctx context.Context) error {
	now := s.now()
	var due []models.Payment
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("next_check_at <= ?", now).
			Order("next_check_at").Limit(50).Find(&due).Error; err != nil {
			return err
		}
		for _, p := range due {
			var next *time.Time
			if p.CheckCount < maxChecks {
				next = new(now.Add(checkDelay(p.CheckCount)))
			} else {
				slog.WarnContext(ctx, "giving up on reconciling a payment", "payment_id", p.ID, "status", p.Status)
			}
			if err := tx.Model(&models.Payment{}).Where("id = ?", p.ID).
				Updates(map[string]any{"next_check_at": next, "check_count": gorm.Expr("check_count + 1")}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("claim payments to reconcile: %w", err)
	}
	var errs error
	for _, p := range due {
		if _, err := s.Sync(ctx, p.OrderID); err != nil {
			errs = errors.Join(errs, fmt.Errorf("payment %d: %w", p.ID, err))
		}
	}
	return errs
}
