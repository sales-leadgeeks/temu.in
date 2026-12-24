DELETE FROM notifications WHERE status = 'skipped';
ALTER TABLE notifications DROP CONSTRAINT notifications_status_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_status_check
    CHECK (status IN ('pending', 'processing', 'retry', 'sent', 'dead_letter'));

DROP TABLE idempotency_keys;

ALTER TABLE bookings DROP CONSTRAINT bookings_payment_status_check;
UPDATE bookings SET payment_status = 'paid' WHERE payment_status IN ('refund_pending', 'refunded');

DROP TABLE refunds;

DROP INDEX idx_payments_one_open_per_booking;
DROP INDEX idx_payments_next_check;
DROP INDEX idx_payments_booking_id;
DROP INDEX idx_payments_order_id;
ALTER TABLE payments
    DROP CONSTRAINT payments_status_check,
    ALTER COLUMN transaction_id DROP NOT NULL, ALTER COLUMN transaction_id DROP DEFAULT,
    ALTER COLUMN redirect_url DROP NOT NULL, ALTER COLUMN redirect_url DROP DEFAULT,
    ALTER COLUMN snap_token DROP NOT NULL, ALTER COLUMN snap_token DROP DEFAULT,
    ALTER COLUMN order_id DROP NOT NULL,
    ADD COLUMN intent_id VARCHAR(255) UNIQUE;
UPDATE payments SET snap_token = NULL WHERE snap_token = '';
UPDATE payments SET intent_id = order_id;
ALTER TABLE payments RENAME COLUMN snap_token TO client_secret;
ALTER TABLE payments
    ADD CONSTRAINT payments_client_secret_key UNIQUE (client_secret),
    DROP COLUMN check_count,
    DROP COLUMN next_check_at,
    DROP COLUMN locked_until,
    DROP COLUMN paid_at,
    DROP COLUMN expires_at,
    DROP COLUMN payment_type,
    DROP COLUMN booking_id;
CREATE UNIQUE INDEX idx_payments_order_id ON payments (order_id) WHERE order_id IS NOT NULL;
CREATE INDEX idx_payments_intent_id ON payments (intent_id);
CREATE INDEX idx_payments_client_secret ON payments (client_secret);
ALTER TABLE notifications DROP COLUMN locale;
ALTER TABLE users DROP COLUMN locale;
