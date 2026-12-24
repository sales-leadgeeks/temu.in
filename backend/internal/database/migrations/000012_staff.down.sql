-- The old schema has one calendar per business. What it cannot hold is put
-- aside and comes back when this migration is applied again.
CREATE TABLE staff_rollback_staff AS SELECT * FROM staff;
CREATE TABLE staff_rollback_services AS SELECT * FROM staff_services;
CREATE TABLE staff_rollback_schedules AS SELECT * FROM availability_schedules;
CREATE TABLE staff_rollback_exceptions AS SELECT * FROM availability_exceptions WHERE staff_id IS NOT NULL;
CREATE TABLE staff_rollback_bookings AS SELECT id, staff_id FROM bookings;

-- The business is open while anybody works. One person's day off must not close
-- it for everybody.
DELETE FROM availability_schedules a USING staff s WHERE s.id = a.staff_id AND (NOT s.is_active OR s.deleted_at IS NOT NULL);
DELETE FROM availability_exceptions e WHERE e.staff_id IS NOT NULL AND
    (SELECT COUNT(*) FROM staff s WHERE s.provider_id = e.provider_id AND s.is_active AND s.deleted_at IS NULL) > 1;

-- Appointments two people had at the same time are kept. They are exempt from
-- the rule of the old schema, which still applies to every new appointment.
ALTER TABLE bookings DROP CONSTRAINT bookings_no_overlap,
    ADD COLUMN overlap_exempt BOOLEAN NOT NULL DEFAULT FALSE;
UPDATE bookings b SET overlap_exempt = TRUE WHERE b.deleted_at IS NULL AND b.status IN ('pending', 'confirmed', 'completed', 'no_show')
    AND EXISTS (SELECT 1 FROM bookings o WHERE o.provider_id = b.provider_id AND o.id < b.id AND o.deleted_at IS NULL
        AND o.status IN ('pending', 'confirmed', 'completed', 'no_show')
        AND tstzrange(o.starts_at, o.blocked_until, '[)') && tstzrange(b.starts_at, b.blocked_until, '[)'));
DROP INDEX idx_bookings_staff_starts_at;
ALTER TABLE bookings DROP CONSTRAINT bookings_staff_fkey,
    DROP COLUMN staff_id,
    ADD CONSTRAINT bookings_no_overlap EXCLUDE USING gist (
        provider_id WITH =,
        tstzrange(starts_at, blocked_until, '[)') WITH &&
    ) WHERE (deleted_at IS NULL AND NOT overlap_exempt AND status IN ('pending', 'confirmed', 'completed', 'no_show'));

ALTER TABLE availability_exceptions DROP COLUMN staff_id;
ALTER TABLE availability_schedules DROP COLUMN staff_id;
DROP TABLE staff_services;
DROP TABLE staff;
ALTER TABLE services DROP CONSTRAINT services_id_provider_key;
