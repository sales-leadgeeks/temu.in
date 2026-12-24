-- Provider-local time and booking rules.
ALTER TABLE service_providers
    ADD COLUMN timezone VARCHAR(40) NOT NULL DEFAULT 'Asia/Jakarta'
        CONSTRAINT service_providers_timezone_check CHECK (timezone IN ('Asia/Jakarta', 'Asia/Makassar', 'Asia/Jayapura')),
    ADD COLUMN min_notice_minutes INTEGER NOT NULL DEFAULT 120
        CONSTRAINT service_providers_min_notice_check CHECK (min_notice_minutes BETWEEN 0 AND 43200),
    ADD COLUMN max_advance_days INTEGER NOT NULL DEFAULT 60
        CONSTRAINT service_providers_max_advance_check CHECK (max_advance_days BETWEEN 1 AND 365),
    ADD COLUMN buffer_minutes INTEGER NOT NULL DEFAULT 0
        CONSTRAINT service_providers_buffer_check CHECK (buffer_minutes BETWEEN 0 AND 240),
    ADD COLUMN cancellation_cutoff_hours INTEGER NOT NULL DEFAULT 24
        CONSTRAINT service_providers_cutoff_check CHECK (cancellation_cutoff_hours BETWEEN 0 AND 720);

-- booking_date/start_time/end_time stay the provider's wall clock. The instants
-- below are derived from them and are what the database compares. blocked_until
-- is ends_at plus the buffer that applied when the booking was made.
ALTER TABLE bookings
    ADD COLUMN starts_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN ends_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN blocked_until TIMESTAMP WITH TIME ZONE,
    ADD COLUMN expires_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN service_name VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN price BIGINT NOT NULL DEFAULT 0 CONSTRAINT bookings_price_check CHECK (price >= 0),
    -- The customer's terms: a later change of the provider's rule does not apply.
    ADD COLUMN cancellation_cutoff_hours INTEGER NOT NULL DEFAULT 24,
    ADD COLUMN source VARCHAR(20) NOT NULL DEFAULT 'online'
        CONSTRAINT bookings_source_check CHECK (source IN ('online', 'manual')),
    ADD COLUMN cancelled_by VARCHAR(20)
        CONSTRAINT bookings_cancelled_by_check CHECK (cancelled_by IN ('customer', 'provider', 'admin', 'system')),
    ADD COLUMN cancelled_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN completed_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN reschedule_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN rescheduled_at TIMESTAMP WITH TIME ZONE,
    ALTER COLUMN user_id DROP NOT NULL,
    ADD CONSTRAINT bookings_customer_check CHECK (user_id IS NOT NULL OR source = 'manual');

UPDATE bookings b SET
    starts_at = (b.booking_date + b.start_time) AT TIME ZONE p.timezone,
    ends_at = (b.booking_date + b.end_time) AT TIME ZONE p.timezone,
    blocked_until = (b.booking_date + b.end_time) AT TIME ZONE p.timezone,
    service_name = COALESCE((SELECT s.name FROM services s WHERE s.id = b.service_id), ''),
    price = COALESCE((SELECT pay.amount FROM payments pay WHERE pay.id = b.payment_id), 0),
    cancelled_at = CASE WHEN b.status = 'cancelled' THEN b.updated_at END,
    completed_at = CASE WHEN b.status = 'completed' THEN b.updated_at END,
    -- Bookings already waiting for payment get one full hold from now on.
    expires_at = CASE WHEN b.status = 'pending' THEN NOW() + INTERVAL '30 minutes' END
FROM service_providers p WHERE p.id = b.provider_id;

ALTER TABLE bookings DROP CONSTRAINT bookings_no_provider_time_overlap;

-- payment_failed is gone: a failed attempt keeps the hold until it expires, so
-- the customer can pay again, and an ended hold is 'expired'.
UPDATE bookings SET status = 'expired' WHERE status = 'payment_failed';

ALTER TABLE bookings
    ALTER COLUMN starts_at SET NOT NULL,
    ALTER COLUMN ends_at SET NOT NULL,
    ALTER COLUMN blocked_until SET NOT NULL,
    ADD CONSTRAINT bookings_status_check
        CHECK (status IN ('pending', 'confirmed', 'completed', 'cancelled', 'expired', 'no_show')),
    ADD CONSTRAINT bookings_hold_check CHECK (status <> 'pending' OR expires_at IS NOT NULL),
    ADD CONSTRAINT bookings_instants_check CHECK (starts_at < ends_at AND ends_at <= blocked_until),
    -- Only statuses that hold the time take part. Keep this list equal to
    -- models.SlotHoldingStatuses.
    ADD CONSTRAINT bookings_no_overlap EXCLUDE USING gist (
        provider_id WITH =,
        tstzrange(starts_at, blocked_until, '[)') WITH &&
    ) WHERE (deleted_at IS NULL AND status IN ('pending', 'confirmed', 'completed', 'no_show'));

CREATE INDEX idx_bookings_hold_expiry ON bookings (expires_at) WHERE status = 'pending' AND deleted_at IS NULL;
CREATE INDEX idx_bookings_provider_starts_at ON bookings (provider_id, starts_at);
CREATE INDEX idx_bookings_user_starts_at ON bookings (user_id, starts_at);
CREATE INDEX idx_bookings_confirmed_starts_at ON bookings (starts_at) WHERE status = 'confirmed' AND deleted_at IS NULL;
