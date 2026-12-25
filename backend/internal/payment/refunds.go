package payment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/apierr"
	"temu.in/backend/internal/models"
)

const (
	refundMaxAttempts = 8
	refundLockTimeout = 5 * time.Minute
)

var (
	ErrRefundNotFound  = apierr.New(404, "refund_not_found", "refund not found")
	ErrRefundNotManual = apierr.New(409, "refund_not_manual", "only a refund that needs manual handling can be changed")
)

// refundableTypes are the payment methods Midtrans documents as refundable
// through its API. Everything else (bank transfer, convenience store) has to be
// paid back by hand.
var refundableTypes = map[string]bool{"credit_card": true, "gopay": true, "shopeepay": true, "dana": true, "ovo": true,
	"qris": true, "kredivo": true, "akulaku": true}

// RefundBooking asks for a full refund of whatever a booking's payments still
// owe, inside the caller's transaction, and returns the total. The caller holds
// the booking lock.
func (s *Service) RefundBooking(tx *gorm.DB, b *models.Booking, reason string) (int64, error) {
	var payments []models.Payment
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("booking_id = ? AND status = ?", b.ID, models.PaymentStatusSucceeded).Order("id").Find(&payments).Error; err != nil {
		return 0, fmt.Errorf("load payments: %w", err)
	}
	var total int64
	for i := range payments {
		refund, err := s.newRefund(tx, &payments[i], b, reason, "")
		if err != nil {
			return 0, err
		}
		if refund != nil {
			total += refund.Amount
		}
	}
	return total, nil
}

// sumRefunds adds up a payment's refunds in the given statuses.
func sumRefunds(tx *gorm.DB, paymentID uint, statuses ...string) (int64, error) {
	var total int64
	err := tx.Model(&models.Refund{}).Where("payment_id = ? AND status IN ?", paymentID, statuses).Select("COALESCE(SUM(amount), 0)").Scan(&total).Error
	if err != nil {
		return 0, fmt.Errorf("sum refunds: %w", err)
	}
	return total, nil
}

// unfinishedRefunds still have to be paid out.
var unfinishedRefunds = []string{models.RefundStatusPending, models.RefundStatusProcessing, models.RefundStatusManualRequired}

// newRefund queues a refund of everything the payment received and has not
// promised back yet, so calling it twice is harmless. The payment row must be
// locked. It returns nil when nothing is owed.
func (s *Service) newRefund(tx *gorm.DB, p *models.Payment, b *models.Booking, reason, status string) (*models.Refund, error) {
	promised, err := sumRefunds(tx, p.ID, append([]string{models.RefundStatusSucceeded}, unfinishedRefunds...)...)
	if err != nil {
		return nil, err
	}
	amount := p.ReceivedAmount - promised
	if amount <= 0 {
		return nil, nil
	}
	if status == "" {
		status = models.RefundStatusPending
		if !refundableTypes[p.PaymentType] {
			status = models.RefundStatusManualRequired
		}
	}
	var sequence int64
	if err := tx.Model(&models.Refund{}).Where("payment_id = ?", p.ID).Count(&sequence).Error; err != nil {
		return nil, fmt.Errorf("count refunds: %w", err)
	}
	refund := &models.Refund{PaymentID: p.ID, RefundKey: fmt.Sprintf("%s_r%d", p.OrderID, sequence+1), Amount: amount, Reason: reason,
		Status: status, NextAttemptAt: s.now()}
	if b != nil {
		refund.BookingID = &b.ID
	}
	if err := tx.Create(refund).Error; err != nil {
		return nil, fmt.Errorf("save refund: %w", err)
	}
	return refund, nil
}

// recordRefund stores a refund the gateway reports as done. Refunds this app
// requested are matched by key. One made in the gateway's dashboard settles an
// unfinished refund of the same amount, so nobody pays the customer twice.
func (s *Service) recordRefund(tx *gorm.DB, p *models.Payment, b *models.Booking, key string, amount int64) error {
	lock := func() *gorm.DB {
		return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("payment_id = ?", p.ID).Order("id")
	}
	var existing models.Refund
	err := lock().First(&existing, "refund_key = ? OR reference = ?", key, key).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = lock().First(&existing, "status IN ? AND amount = ?", unfinishedRefunds, amount).Error
	}
	if err == nil {
		if existing.Status == models.RefundStatusSucceeded {
			return nil
		}
		reference := ""
		if existing.RefundKey != key {
			reference = key
		}
		return s.completeRefund(tx, &existing, nil, reference)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	refund := &models.Refund{PaymentID: p.ID, RefundKey: key, Amount: amount, Reason: models.RefundReasonExternal,
		Status: models.RefundStatusSucceeded, NextAttemptAt: s.now(), CompletedAt: new(s.now())}
	if b != nil {
		refund.BookingID = &b.ID
	}
	return tx.Create(refund).Error
}

// trimRefunds lowers what is still queued to what is still owed, after money
// went back some other way. What is no longer owed at all is dismissed.
func (s *Service) trimRefunds(tx *gorm.DB, p *models.Payment) error {
	done, err := sumRefunds(tx, p.ID, models.RefundStatusSucceeded)
	if err != nil {
		return err
	}
	owed := max(0, p.ReceivedAmount-done)
	var queued []models.Refund
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("payment_id = ? AND status IN ?", p.ID, unfinishedRefunds).Order("id").Find(&queued).Error; err != nil {
		return fmt.Errorf("load queued refunds: %w", err)
	}
	for _, r := range queued {
		if r.Amount <= owed {
			owed -= r.Amount
			continue
		}
		updates := map[string]any{"amount": owed}
		if owed == 0 {
			updates = map[string]any{"status": models.RefundStatusDismissed, "locked_at": nil, "last_error": "already returned by another refund"}
		}
		if err := tx.Model(&models.Refund{}).Where("id = ?", r.ID).Updates(updates).Error; err != nil {
			return fmt.Errorf("trim refund %d: %w", r.ID, err)
		}
		owed = 0
	}
	return nil
}

func (s *Service) completeRefund(tx *gorm.DB, r *models.Refund, adminID *uint, reference string) error {
	r.Status, r.CompletedAt, r.CompletedBy, r.Reference = models.RefundStatusSucceeded, new(s.now()), adminID, reference
	if err := tx.Model(&models.Refund{}).Where("id = ?", r.ID).Updates(map[string]any{
		"status": r.Status, "completed_at": r.CompletedAt, "completed_by": adminID, "reference": reference, "locked_at": nil, "last_error": "",
	}).Error; err != nil {
		return fmt.Errorf("complete refund: %w", err)
	}
	return s.outbox.RefundCompleted(tx, r)
}

// finishRefunds updates the payment and booking once everything has been paid
// back, and reports whether it has.
func (s *Service) finishRefunds(tx *gorm.DB, p *models.Payment, b *models.Booking) (bool, error) {
	done, err := sumRefunds(tx, p.ID, models.RefundStatusSucceeded)
	if err != nil {
		return false, err
	}
	if done < p.ReceivedAmount {
		return false, nil
	}
	p.Status = models.PaymentStatusRefunded
	if err := tx.Model(&models.Payment{}).Where("id = ?", p.ID).Update("status", p.Status).Error; err != nil {
		return false, err
	}
	if b != nil && b.PaymentID != nil && *b.PaymentID == p.ID {
		b.PaymentStatus = models.BookingPaymentRefunded
		if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).Update("payment_status", b.PaymentStatus).Error; err != nil {
			return false, err
		}
	}
	return true, nil
}

// withRefund locks a refund with its booking and payment, in lock order.
func (s *Service) withRefund(ctx context.Context, id uint, fn func(tx *gorm.DB, r *models.Refund, p *models.Payment, b *models.Booking) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ids models.Refund
		err := tx.Select("id", "payment_id", "booking_id").First(&ids, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrRefundNotFound
		}
		if err != nil {
			return err
		}
		var b *models.Booking
		if ids.BookingID != nil {
			if b, err = lockRow[models.Booking](tx, *ids.BookingID); err != nil {
				return err
			}
		}
		p, err := lockRow[models.Payment](tx, ids.PaymentID)
		if err != nil {
			return err
		}
		r, err := lockRow[models.Refund](tx, id)
		if err != nil {
			return err
		}
		if err := fn(tx, r, p, b); err != nil || b == nil {
			return err
		}
		return s.ledger.Sync(tx, b.ID, s.now())
	})
}

// ProcessRefunds sends due refunds to the gateway.
func (s *Service) ProcessRefunds(ctx context.Context) error {
	now := s.now()
	var due []models.Refund
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("(status = ? AND next_attempt_at <= ?) OR (status = ? AND locked_at < ?)",
				models.RefundStatusPending, now, models.RefundStatusProcessing, now.Add(-refundLockTimeout)).
			Order("id").Limit(20).Find(&due).Error; err != nil {
			return err
		}
		for i := range due {
			due[i].Attempts++
			if err := tx.Model(&models.Refund{}).Where("id = ?", due[i].ID).
				Updates(map[string]any{"status": models.RefundStatusProcessing, "locked_at": now, "attempts": due[i].Attempts}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("claim refunds: %w", err)
	}
	var errs error
	for i := range due {
		if err := s.processRefund(ctx, &due[i]); err != nil {
			errs = errors.Join(errs, fmt.Errorf("refund %d: %w", due[i].ID, err))
		}
	}
	return errs
}

func (s *Service) processRefund(ctx context.Context, r *models.Refund) error {
	var p models.Payment
	if err := s.db.WithContext(ctx).First(&p, r.PaymentID).Error; err != nil {
		return err
	}
	callErr := s.provider.Refund(ctx, RefundRequest{OrderID: p.OrderID, Key: r.RefundKey, Amount: r.Amount, Reason: r.Reason, Full: r.Amount == p.ReceivedAmount})
	giveUp := errors.Is(callErr, ErrRefundNotPossible) || errors.Is(callErr, ErrRefundDuplicate) || r.Attempts >= refundMaxAttempts
	if callErr != nil && giveUp {
		// Before asking a human to send money, take over what the gateway has
		// already done: an earlier attempt whose answer never reached us, or a
		// refund somebody made in its dashboard.
		remote, err := s.provider.GetTransaction(ctx, p.OrderID)
		if err == nil && (len(remote.Refunds) > 0 || remote.Status == models.PaymentStatusCancelled) {
			err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return s.settle(tx, &p, remote) })
		}
		if err != nil {
			callErr, giveUp = errors.Join(callErr, err), false
		}
	}
	asked := r.Amount
	return s.withRefund(ctx, r.ID, func(tx *gorm.DB, r *models.Refund, p *models.Payment, b *models.Booking) error {
		if r.Status != models.RefundStatusProcessing {
			return nil // settled in the meantime
		}
		if callErr == nil {
			if err := s.completeRefund(tx, r, nil, ""); err != nil {
				return err
			}
			_, err := s.finishRefunds(tx, p, b)
			return err
		}
		updates := map[string]any{"status": models.RefundStatusPending, "locked_at": nil, "last_error": callErr.Error(),
			"next_attempt_at": s.now().Add(refundDelay(r.Attempts))}
		if r.Amount != asked {
			// Part of it came back another way, so the gateway refused the
			// original amount. Ask again for the rest.
			updates["next_attempt_at"], updates["attempts"] = s.now(), 0
		} else if giveUp {
			updates["status"] = models.RefundStatusManualRequired
			slog.WarnContext(ctx, "refund needs manual handling", "refund_id", r.ID, "payment_id", p.ID, "error", callErr)
		}
		return tx.Model(&models.Refund{}).Where("id = ?", r.ID).Updates(updates).Error
	})
}

func refundDelay(attempt int) time.Duration {
	return min(30*time.Second<<max(0, attempt-1), 2*time.Hour)
}

// RefundFilter selects refunds for the admin queue.
type RefundFilter struct {
	Status      string
	Page, Limit int
}

func (s *Service) ListRefunds(ctx context.Context, f RefundFilter) ([]models.Refund, int64, error) {
	q := s.db.WithContext(ctx).Model(&models.Refund{})
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var out []models.Refund
	err := q.Preload("Payment").Preload("Booking").Preload("Booking.User").Order("id DESC").Offset((f.Page - 1) * f.Limit).Limit(f.Limit).Find(&out).Error
	return out, total, err
}

// SettleRefund records that an admin paid a manual refund outside the gateway.
// audit runs in the same transaction.
func (s *Service) SettleRefund(ctx context.Context, id, adminID uint, reference string, audit func(tx *gorm.DB, r *models.Refund) error) error {
	return s.withRefund(ctx, id, func(tx *gorm.DB, r *models.Refund, p *models.Payment, b *models.Booking) error {
		if r.Status != models.RefundStatusManualRequired {
			return ErrRefundNotManual
		}
		if err := s.completeRefund(tx, r, &adminID, reference); err != nil {
			return err
		}
		if _, err := s.finishRefunds(tx, p, b); err != nil {
			return err
		}
		return audit(tx, r)
	})
}

// RetryRefund sends a manual refund back to the gateway queue.
func (s *Service) RetryRefund(ctx context.Context, id uint, audit func(tx *gorm.DB, r *models.Refund) error) error {
	return s.withRefund(ctx, id, func(tx *gorm.DB, r *models.Refund, _ *models.Payment, _ *models.Booking) error {
		if r.Status != models.RefundStatusManualRequired {
			return ErrRefundNotManual
		}
		if err := tx.Model(&models.Refund{}).Where("id = ?", r.ID).
			Updates(map[string]any{"status": models.RefundStatusPending, "attempts": 0, "next_attempt_at": s.now()}).Error; err != nil {
			return err
		}
		return audit(tx, r)
	})
}

// DismissRefund closes a manual refund that is not owed.
func (s *Service) DismissRefund(ctx context.Context, id, adminID uint, note string, audit func(tx *gorm.DB, r *models.Refund) error) error {
	return s.withRefund(ctx, id, func(tx *gorm.DB, r *models.Refund, p *models.Payment, b *models.Booking) error {
		if r.Status != models.RefundStatusManualRequired {
			return ErrRefundNotManual
		}
		if err := tx.Model(&models.Refund{}).Where("id = ?", r.ID).
			Updates(map[string]any{"status": models.RefundStatusDismissed, "completed_by": adminID, "completed_at": s.now(), "reference": note}).Error; err != nil {
			return err
		}
		if b != nil && b.PaymentStatus == models.BookingPaymentRefundPending && b.PaymentID != nil && *b.PaymentID == p.ID {
			if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).Update("payment_status", models.BookingPaymentPaid).Error; err != nil {
				return err
			}
		}
		return audit(tx, r)
	})
}
