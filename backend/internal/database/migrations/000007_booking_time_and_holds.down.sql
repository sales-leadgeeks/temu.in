DROP INDEX IF EXISTS idx_bookings_confirmed_starts_at;
DROP INDEX IF EXISTS idx_bookings_user_starts_at;
DROP INDEX IF EXISTS idx_bookings_provider_starts_at;
DROP INDEX IF EXISTS idx_bookings_hold_expiry;

ALTER TABLE bookings
    DROP CONSTRAINT bookings_no_overlap,
    DROP CONSTRAINT bookings_instants_check,
    DROP CONSTRAINT bookings_hold_check,
    DROP CONSTRAINT bookings_status_check,
    DROP CONSTRAINT bookings_customer_check;

-- The old schema knows neither these statuses nor bookings without an account.
UPDATE bookings SET status = 'cancelled', cancellation_reason = COALESCE(NULLIF(cancellation_reason, ''), 'expired')
    WHERE status = 'expired';
UPDATE bookings SET status = 'completed' WHERE status = 'no_show';
UPDATE bookings b SET user_id = p.user_id FROM service_providers p WHERE p.id = b.provider_id AND b.user_id IS NULL;

ALTER TABLE bookings
    ALTER COLUMN user_id SET NOT NULL,
    DROP COLUMN rescheduled_at,
    DROP COLUMN reschedule_count,
    DROP COLUMN completed_at,
    DROP COLUMN cancelled_at,
    DROP COLUMN cancelled_by,
    DROP COLUMN source,
    DROP COLUMN cancellation_cutoff_hours,
    DROP COLUMN price,
    DROP COLUMN service_name,
    DROP COLUMN expires_at,
    DROP COLUMN blocked_until,
    DROP COLUMN ends_at,
    DROP COLUMN starts_at,
    ADD CONSTRAINT bookings_no_provider_time_overlap EXCLUDE USING gist (
        provider_id WITH =,
        tsrange(booking_date + start_time, booking_date + end_time, '[)') WITH &&
    ) WHERE (deleted_at IS NULL AND status <> 'cancelled');

ALTER TABLE service_providers
    DROP COLUMN cancellation_cutoff_hours,
    DROP COLUMN buffer_minutes,
    DROP COLUMN max_advance_days,
    DROP COLUMN min_notice_minutes,
    DROP COLUMN timezone;
