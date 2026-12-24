-- Every payment belongs to a booking; a booking can have several attempts.
ALTER TABLE payments
    ADD COLUMN booking_id INTEGER REFERENCES bookings(id),
    ADD COLUMN payment_type VARCHAR(50) NOT NULL DEFAULT '',
    ADD COLUMN expires_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN paid_at TIMESTAMP WITH TIME ZONE,
    -- Set while one request talks to the gateway about this payment.
    ADD COLUMN locked_until TIMESTAMP WITH TIME ZONE,
    -- When reconciliation should ask the gateway about it next; NULL = never.
    ADD COLUMN next_check_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN check_count INTEGER NOT NULL DEFAULT 0;

UPDATE payments p SET booking_id = b.id FROM bookings b WHERE b.payment_id = p.id;
UPDATE payments SET order_id = COALESCE(NULLIF(intent_id, ''), 'legacy_' || id) WHERE COALESCE(order_id, '') = '';
UPDATE payments SET paid_at = updated_at WHERE status IN ('succeeded', 'refunded');
UPDATE payments SET next_check_at = NOW() WHERE status IN ('created', 'pending');

-- intent_id was an alias of order_id; client_secret held the Snap token.
DROP INDEX idx_payments_order_id;
DROP INDEX IF EXISTS idx_payments_intent_id;
DROP INDEX IF EXISTS idx_payments_client_secret;
ALTER TABLE payments
    DROP COLUMN intent_id,
    DROP CONSTRAINT payments_client_secret_key,
    ALTER COLUMN order_id SET NOT NULL;
ALTER TABLE payments RENAME COLUMN client_secret TO snap_token;
UPDATE payments SET snap_token = '' WHERE snap_token IS NULL;
UPDATE payments SET redirect_url = '' WHERE redirect_url IS NULL;
UPDATE payments SET transaction_id = '' WHERE transaction_id IS NULL;
ALTER TABLE payments
    ALTER COLUMN snap_token SET DEFAULT '', ALTER COLUMN snap_token SET NOT NULL,
    ALTER COLUMN redirect_url SET DEFAULT '', ALTER COLUMN redirect_url SET NOT NULL,
    ALTER COLUMN transaction_id SET DEFAULT '', ALTER COLUMN transaction_id SET NOT NULL,
    ADD CONSTRAINT payments_status_check
        CHECK (status IN ('created', 'pending', 'failed', 'expired', 'cancelled', 'succeeded', 'refunded'));

CREATE UNIQUE INDEX idx_payments_order_id ON payments (order_id);
CREATE INDEX idx_payments_booking_id ON payments (booking_id);
CREATE INDEX idx_payments_next_check ON payments (next_check_at) WHERE next_check_at IS NOT NULL;
-- At most one attempt per booking can still turn into money. 'failed' counts:
-- the customer may retry a denied payment on the same order.
CREATE UNIQUE INDEX idx_payments_one_open_per_booking ON payments (booking_id)
    WHERE status IN ('created', 'pending', 'failed');

CREATE TABLE refunds (
    id BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    payment_id INTEGER NOT NULL REFERENCES payments(id),
    booking_id INTEGER REFERENCES bookings(id),
    -- Sent to the gateway, which rejects a repeated key: retries are safe.
    refund_key VARCHAR(100) NOT NULL UNIQUE,
    amount BIGINT NOT NULL CHECK (amount > 0),
    reason VARCHAR(40) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'processing', 'manual_required', 'succeeded')),
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    locked_at TIMESTAMP WITH TIME ZONE,
    last_error TEXT NOT NULL DEFAULT '',
    completed_at TIMESTAMP WITH TIME ZONE,
    -- Filled when an admin settles a manual refund.
    completed_by INTEGER REFERENCES users(id),
    reference VARCHAR(255) NOT NULL DEFAULT '',
    CHECK (status <> 'succeeded' OR completed_at IS NOT NULL)
);
CREATE INDEX idx_refunds_payment_id ON refunds (payment_id);
CREATE INDEX idx_refunds_booking_id ON refunds (booking_id);
CREATE INDEX idx_refunds_queue ON refunds (status, next_attempt_at);

-- Money the old code kept: paid bookings that were cancelled or lost, and
-- payments that never belonged to a booking. An admin has to look at each one.
INSERT INTO refunds (payment_id, booking_id, refund_key, amount, reason, status)
SELECT p.id, b.id, 'legacy_' || p.id, p.amount, 'legacy_unrefunded', 'manual_required'
FROM payments p LEFT JOIN bookings b ON b.id = p.booking_id
WHERE p.status = 'succeeded' AND p.amount > 0 AND p.deleted_at IS NULL
  AND (b.id IS NULL OR b.status IN ('cancelled', 'expired'));

UPDATE bookings b SET payment_status = 'refund_pending'
FROM refunds r WHERE r.booking_id = b.id AND r.status = 'manual_required';
-- A refund webhook used to update only the payment.
UPDATE bookings b SET payment_status = 'refunded'
FROM payments p WHERE p.id = b.payment_id AND p.status = 'refunded';

ALTER TABLE bookings ADD CONSTRAINT bookings_payment_status_check
    CHECK (payment_status IN ('unpaid', 'pending', 'paid', 'failed', 'not_required', 'refund_pending', 'refunded'));

-- A repeated key returns the booking the first request created.
CREATE TABLE idempotency_keys (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    key VARCHAR(200) NOT NULL,
    request_hash CHAR(64) NOT NULL,
    booking_id INTEGER REFERENCES bookings(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, key)
);
CREATE INDEX idx_idempotency_keys_created_at ON idempotency_keys (created_at);

ALTER TABLE notifications DROP CONSTRAINT notifications_status_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_status_check
    CHECK (status IN ('pending', 'processing', 'retry', 'sent', 'dead_letter', 'skipped'));
-- Delivered reset and verification emails do not need their links any more.
UPDATE notifications SET payload = '{}'::jsonb
    WHERE type IN ('password_reset', 'email_verification') AND status = 'sent';
ALTER TABLE users ADD COLUMN locale VARCHAR(5) NOT NULL DEFAULT 'id'
    CONSTRAINT users_locale_check CHECK (locale IN ('id', 'en'));
ALTER TABLE notifications ADD COLUMN locale VARCHAR(5) NOT NULL DEFAULT 'id';
