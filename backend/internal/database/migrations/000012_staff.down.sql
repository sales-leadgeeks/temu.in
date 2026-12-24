-- The old schema has one calendar per business. What it cannot hold is put
-- aside and comes back when this migration is applied again.
CREATE TABLE staff_rollback_staff AS SELECT * FROM staff;
CREATE TABLE staff_rollback_services AS SELECT * FROM staff_services;
CREATE TABLE staff_rollback_schedules AS SELECT * FROM availability_schedules;
CREATE TABLE staff_rollback_known_services AS SELECT id FROM services;
-- One person's day off must not close the business: it only stays when that
-- person is the only one who works. "dropped" marks those that go.
CREATE TABLE staff_rollback_exceptions AS
    SELECT e.*, (NOT s.is_active OR s.deleted_at IS NOT NULL OR
        (SELECT COUNT(*) FROM staff o WHERE o.provider_id = e.provider_id AND o.is_active AND o.deleted_at IS NULL) > 1) AS dropped
    FROM availability_exceptions e JOIN staff s ON s.id = e.staff_id;
CREATE TABLE staff_rollback_bookings AS SELECT id, staff_id FROM bookings;

-- The business is open while anybody works.
DELETE FROM availability_schedules a USING staff s WHERE s.id = a.staff_id AND (NOT s.is_active OR s.deleted_at IS NOT NULL);
DELETE FROM availability_exceptions e USING staff_rollback_exceptions r WHERE r.id = e.id AND r.dropped;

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

-- The constraint cannot see exempt appointments, so a trigger keeps new ones
-- (also a revived one) away from them. Exempt rows no longer change, which makes
-- the check safe under concurrency.
CREATE FUNCTION respect_exempt_bookings() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE holding CONSTANT text[] := ARRAY['pending', 'confirmed', 'completed', 'no_show'];
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF NEW.starts_at <> OLD.starts_at OR NEW.blocked_until <> OLD.blocked_until THEN
            NEW.overlap_exempt := FALSE; -- a moved appointment is a new one
        ELSIF OLD.status = ANY (holding) AND OLD.deleted_at IS NULL THEN
            RETURN NEW; -- it had this time already
        END IF;
    END IF;
    IF NOT NEW.overlap_exempt AND NEW.deleted_at IS NULL AND NEW.status = ANY (holding) AND EXISTS (
        SELECT 1 FROM bookings o WHERE o.provider_id = NEW.provider_id AND o.id <> NEW.id AND o.overlap_exempt AND o.deleted_at IS NULL
            AND o.status = ANY (holding) AND tstzrange(o.starts_at, o.blocked_until, '[)') && tstzrange(NEW.starts_at, NEW.blocked_until, '[)'))
    THEN
        RAISE EXCEPTION 'overlaps an appointment kept from before the rollback' USING ERRCODE = 'exclusion_violation';
    END IF;
    RETURN NEW;
END $$;
CREATE TRIGGER bookings_respect_exempt BEFORE INSERT OR UPDATE ON bookings FOR EACH ROW EXECUTE FUNCTION respect_exempt_bookings();

ALTER TABLE availability_exceptions DROP COLUMN staff_id;
ALTER TABLE availability_schedules DROP COLUMN staff_id;
DROP TABLE staff_services;
DROP TABLE staff;
ALTER TABLE services DROP CONSTRAINT services_id_provider_key;
