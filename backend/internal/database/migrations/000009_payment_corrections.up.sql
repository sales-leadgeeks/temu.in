-- What actually arrived. It differs from amount only when the gateway reports
-- something unexpected, and refunds must follow the money, not the price.
ALTER TABLE payments ADD COLUMN received_amount BIGINT NOT NULL DEFAULT 0 CHECK (received_amount >= 0);
UPDATE payments SET received_amount = amount WHERE status IN ('succeeded', 'refunded');

-- A refund an admin decided is not owed.
ALTER TABLE refunds DROP CONSTRAINT refunds_status_check;
ALTER TABLE refunds ADD CONSTRAINT refunds_status_check
    CHECK (status IN ('pending', 'processing', 'manual_required', 'succeeded', 'dismissed'));

-- The old code ignored a payment that settled after a denied attempt, and could
-- miss one that settled after it had marked the payment expired or cancelled.
-- Ask the gateway once more about each of them.
UPDATE payments SET next_check_at = NOW()
WHERE next_check_at IS NULL AND check_count = 0 AND status IN ('failed', 'expired', 'cancelled')
  AND provider = 'midtrans' AND deleted_at IS NULL;

-- A crash between two transactions of the old code left paid bookings pending.
UPDATE bookings b SET status = 'confirmed', payment_status = 'paid', expires_at = NULL
FROM payments p WHERE p.id = b.payment_id AND p.status = 'succeeded' AND b.status = 'pending';

-- Rolling 000008 down and up again takes a customer's own late cancellation,
-- which is due no refund, for money the old code kept.
DELETE FROM refunds r USING bookings b
WHERE b.id = r.booking_id AND r.reason = 'legacy_unrefunded' AND r.status = 'manual_required' AND b.cancelled_by = 'customer';
UPDATE bookings b SET payment_status = 'paid'
WHERE b.payment_status = 'refund_pending' AND NOT EXISTS (SELECT 1 FROM refunds r WHERE r.booking_id = b.id);
