-- The old code would ask for a payment for a time nobody accepted.
UPDATE bookings SET status = 'cancelled', cancelled_by = 'system', cancelled_at = NOW(), cancellation_reason = 'waitlist', expires_at = NULL
    WHERE is_offer AND status = 'pending';
ALTER TABLE bookings DROP CONSTRAINT bookings_offer_check, DROP COLUMN is_offer;
DROP TABLE waitlist_entries;
