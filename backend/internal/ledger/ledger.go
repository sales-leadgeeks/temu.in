// Package ledger keeps the books between Temu.in and each business: what
// customers paid, what went back to them, the fee of Temu.in, the discounts it
// gives, and what was paid out.
package ledger

import (
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"temu.in/backend/internal/models"
)

// Ledger writes the entries of bookings.
type Ledger struct {
	// FeeBPS is the share of Temu.in in hundredths of a percent.
	FeeBPS int
}

// share is part/whole of an amount, rounded down.
func share(amount, part, whole int64) int64 {
	if whole <= 0 || part <= 0 {
		return 0
	}
	return amount * min(part, whole) / whole
}

// Sync brings the entries of a booking in line with its payments and refunds. It
// adds the difference between what should be there and what is, so calling it
// twice changes nothing, and it does not matter which event led here. Call it in
// the transaction that changes the money, after the change. It locks the booking,
// so it comes after the locks of the customer and the provider.
func (l *Ledger) Sync(tx *gorm.DB, bookingID uint) error {
	var b models.Booking
	if err := tx.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&b, bookingID).Error; err != nil {
		return fmt.Errorf("lock booking for the ledger: %w", err)
	}
	var sums struct{ Paid, Returned int64 }
	if err := tx.Raw(`SELECT
			(SELECT COALESCE(SUM(received_amount), 0) FROM payments WHERE booking_id = @id AND status IN ('succeeded', 'refunded')) AS paid,
			(SELECT COALESCE(SUM(amount), 0) FROM refunds WHERE booking_id = @id AND status <> 'dismissed') AS returned`, map[string]any{"id": bookingID}).Scan(&sums).Error; err != nil {
		return fmt.Errorf("sum the money of a booking: %w", err)
	}
	kept := sums.Paid - sums.Returned
	subsidy, err := subsidy(tx, &b, kept)
	if err != nil {
		return err
	}
	earned := kept + subsidy
	if b.PlatformFeeBPS == nil && earned > 0 {
		b.PlatformFeeBPS = &l.FeeBPS
		// UpdateColumn: for calendars the appointment has not changed.
		if err := tx.Model(&models.Booking{}).Where("id = ?", b.ID).UpdateColumn("platform_fee_bps", l.FeeBPS).Error; err != nil {
			return fmt.Errorf("fix the fee of a booking: %w", err)
		}
	}
	var fee int64
	if b.PlatformFeeBPS != nil {
		fee = share(earned, int64(*b.PlatformFeeBPS), 10_000)
	}

	var rows []struct {
		Kind   string
		Amount int64
	}
	if err := tx.Model(&models.LedgerEntry{}).Select("kind, SUM(amount) AS amount").Where("booking_id = ?", b.ID).Group("kind").Scan(&rows).Error; err != nil {
		return fmt.Errorf("sum ledger entries: %w", err)
	}
	have := map[string]int64{}
	for _, r := range rows {
		have[r.Kind] = r.Amount
	}
	for _, want := range []struct {
		kind   string
		amount int64
	}{{models.LedgerPayment, sums.Paid}, {models.LedgerRefund, -sums.Returned}, {models.LedgerSubsidy, subsidy}, {models.LedgerFee, -fee}} {
		if diff := want.amount - have[want.kind]; diff != 0 {
			if err := tx.Create(&models.LedgerEntry{ProviderID: b.ProviderID, BookingID: &b.ID, Kind: want.kind, Amount: diff}).Error; err != nil {
				return fmt.Errorf("write ledger entry: %w", err)
			}
		}
	}
	return nil
}

// subsidy is what Temu.in adds for its own promo code: the discount, as far as
// the business keeps the price.
func subsidy(tx *gorm.DB, b *models.Booking, kept int64) (int64, error) {
	if b.Discount == 0 || b.PromoCodeID == nil {
		return 0, nil
	}
	var ours int64
	if err := tx.Model(&models.PromoCode{}).Where("id = ? AND provider_id IS NULL", *b.PromoCodeID).Count(&ours).Error; err != nil {
		return 0, fmt.Errorf("find promo code: %w", err)
	}
	switch {
	case ours == 0:
		return 0, nil
	case b.Price > 0:
		return share(b.Discount, kept, b.Price), nil
	case b.Status == models.BookingStatusConfirmed, b.Status == models.BookingStatusCompleted, b.Status == models.BookingStatusNoShow, lateCancellation(b):
		return b.Discount, nil
	}
	return 0, nil
}

// lateCancellation: a booking that cost the customer nothing follows the rule of
// a paid one. After the deadline the business is still compensated.
func lateCancellation(b *models.Booking) bool {
	deadline := b.StartsAt.Add(-time.Duration(b.CancellationCutoffHours) * time.Hour)
	return b.Status == models.BookingStatusCancelled && b.CancelledBy != nil && *b.CancelledBy == models.CancelledByCustomer && b.CancelledAt != nil && !b.CancelledAt.Before(deadline)
}

// Balance is what a business has to come.
type Balance struct {
	// Available can be paid out: its appointments are over. It is negative when a
	// refund came after the payout.
	Available int64 `json:"available"`
	// Pending belongs to appointments that are still ahead and may be refunded.
	Pending int64 `json:"pending"`
}

// settled selects entries whose appointment is over, and payouts.
const settled = "(e.booking_id IS NULL OR b.ends_at <= @now OR b.status NOT IN ('pending', 'confirmed'))"

func balance(db *gorm.DB, providerID string, now time.Time) (Balance, error) {
	var out Balance
	err := db.Raw(`SELECT COALESCE(SUM(e.amount) FILTER (WHERE `+settled+`), 0)::bigint AS available, COALESCE(SUM(e.amount) FILTER (WHERE NOT `+settled+`), 0)::bigint AS pending
		FROM ledger_entries e LEFT JOIN bookings b ON b.id = e.booking_id WHERE e.provider_id = @provider`, map[string]any{"provider": providerID, "now": now}).Scan(&out).Error
	if err != nil {
		return out, fmt.Errorf("sum balance: %w", err)
	}
	return out, nil
}
