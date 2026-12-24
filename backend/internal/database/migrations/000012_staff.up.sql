-- People who take appointments. Every business has at least one; a business of
-- one person leaves the name empty and appears only under its own name.
CREATE TABLE staff (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL REFERENCES service_providers(id) ON DELETE CASCADE,
    name VARCHAR(80) NOT NULL DEFAULT '',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    deleted_at TIMESTAMP WITH TIME ZONE,
    -- Lets other tables prove that a person belongs to the same business.
    CONSTRAINT staff_id_provider_key UNIQUE (id, provider_id)
);
CREATE INDEX idx_staff_provider ON staff (provider_id, sort_order);
ALTER TABLE services ADD CONSTRAINT services_id_provider_key UNIQUE (id, provider_id);

-- What each person does.
CREATE TABLE staff_services (
    staff_id UUID NOT NULL,
    service_id UUID NOT NULL,
    provider_id UUID NOT NULL,
    PRIMARY KEY (staff_id, service_id),
    FOREIGN KEY (staff_id, provider_id) REFERENCES staff (id, provider_id) ON DELETE CASCADE,
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id) ON DELETE CASCADE
);
CREATE INDEX idx_staff_services_service ON staff_services (service_id);

ALTER TABLE availability_schedules ADD COLUMN staff_id UUID;
-- An exception without a person applies to the whole business.
ALTER TABLE availability_exceptions ADD COLUMN staff_id UUID;
ALTER TABLE bookings ADD COLUMN staff_id UUID;

-- People an earlier rollback of this migration put aside come back first; see
-- the down script.
DO $$ BEGIN
    IF TO_REGCLASS('staff_rollback_staff') IS NOT NULL THEN
        -- A business that was removed in the meantime keeps its people only for
        -- old bookings, without their names.
        INSERT INTO staff (id, provider_id, name, is_active, sort_order, created_at, updated_at, deleted_at)
            SELECT r.id, r.provider_id, CASE WHEN p.deleted_at IS NULL THEN r.name ELSE '' END, r.is_active AND p.deleted_at IS NULL, r.sort_order,
                r.created_at, r.updated_at, COALESCE(r.deleted_at, p.deleted_at)
            FROM staff_rollback_staff r JOIN service_providers p ON p.id = r.provider_id;
        UPDATE notifications n SET payload = n.payload - 'staff_name' FROM service_providers p
            WHERE p.id = n.provider_id AND p.deleted_at IS NOT NULL AND n.payload ? 'staff_name';
        INSERT INTO staff_services (staff_id, service_id, provider_id)
            SELECT r.staff_id, r.service_id, r.provider_id FROM staff_rollback_services r
            JOIN staff s ON s.id = r.staff_id JOIN services v ON v.id = r.service_id;
        -- The old schema had one week per business, so an edit made there cannot
        -- be told apart by person. A business with several people gets everybody's
        -- own week back; with one person the edit counts.
        DELETE FROM availability_schedules a WHERE
            (SELECT COUNT(*) FROM staff s WHERE s.provider_id = a.provider_id AND s.is_active AND s.deleted_at IS NULL) > 1;
        UPDATE bookings b SET staff_id = r.staff_id FROM staff_rollback_bookings r WHERE r.id = b.id;
        INSERT INTO availability_schedules (id, created_at, updated_at, provider_id, day_of_week, start_time, end_time, is_available, staff_id)
            SELECT r.id, r.created_at, r.updated_at, r.provider_id, r.day_of_week, r.start_time, r.end_time, r.is_available, r.staff_id
            FROM staff_rollback_schedules r JOIN staff s ON s.id = r.staff_id WHERE NOT s.is_active OR s.deleted_at IS NOT NULL
                OR (SELECT COUNT(*) FROM staff o WHERE o.provider_id = s.provider_id AND o.is_active AND o.deleted_at IS NULL) > 1;
        -- Exceptions of one person: those the old schema kept get their person
        -- back, those it could not hold return. One the owner deleted stays gone.
        UPDATE availability_exceptions e SET staff_id = r.staff_id FROM staff_rollback_exceptions r WHERE r.id = e.id;
        INSERT INTO availability_exceptions (id, created_at, updated_at, provider_id, date, start_time, end_time, is_available, reason, staff_id)
            SELECT r.id, r.created_at, r.updated_at, r.provider_id, r.date, r.start_time, r.end_time, r.is_available, r.reason, r.staff_id
            FROM staff_rollback_exceptions r JOIN staff s ON s.id = r.staff_id WHERE r.dropped;
        DROP TRIGGER bookings_respect_exempt ON bookings;
        DROP FUNCTION respect_exempt_bookings();
        DROP TABLE staff_rollback_staff, staff_rollback_services, staff_rollback_schedules, staff_rollback_exceptions, staff_rollback_bookings;
    END IF;
END $$;

-- One person per business, who does everything the business did so far. After a
-- rollback only new services are handed out: one that nobody did stays so.
CREATE TABLE IF NOT EXISTS staff_rollback_known_services (id UUID);
INSERT INTO staff (provider_id, created_at)
    SELECT p.id, p.created_at FROM service_providers p WHERE NOT EXISTS (SELECT 1 FROM staff s WHERE s.provider_id = p.id);
INSERT INTO staff_services (staff_id, service_id, provider_id)
    SELECT s.id, v.id, v.provider_id FROM services v JOIN staff s ON s.provider_id = v.provider_id
    WHERE NOT EXISTS (SELECT 1 FROM staff_services x WHERE x.service_id = v.id)
        AND s.deleted_at IS NULL AND v.deleted_at IS NULL AND v.id NOT IN (SELECT id FROM staff_rollback_known_services);
DROP TABLE staff_rollback_known_services;

-- Rows without a person belong to the first one of the business.
CREATE TEMPORARY TABLE first_staff ON COMMIT DROP AS
    SELECT DISTINCT ON (provider_id) provider_id, id FROM staff ORDER BY provider_id, (deleted_at IS NOT NULL), NOT is_active, sort_order, created_at, id;
UPDATE availability_schedules a SET staff_id = f.id FROM first_staff f WHERE f.provider_id = a.provider_id AND a.staff_id IS NULL;
UPDATE bookings b SET staff_id = f.id FROM first_staff f WHERE f.provider_id = b.provider_id AND b.staff_id IS NULL;

ALTER TABLE availability_schedules ALTER COLUMN staff_id SET NOT NULL,
    ADD CONSTRAINT availability_schedules_staff_fkey FOREIGN KEY (staff_id, provider_id) REFERENCES staff (id, provider_id) ON DELETE CASCADE;
ALTER TABLE availability_exceptions
    ADD CONSTRAINT availability_exceptions_staff_fkey FOREIGN KEY (staff_id, provider_id) REFERENCES staff (id, provider_id) ON DELETE CASCADE;

-- Two people can work at the same time; one person cannot. Keep the list equal
-- to models.SlotHoldingStatuses.
ALTER TABLE bookings DROP CONSTRAINT bookings_no_overlap,
    DROP COLUMN IF EXISTS overlap_exempt;
ALTER TABLE bookings ALTER COLUMN staff_id SET NOT NULL,
    ADD CONSTRAINT bookings_staff_fkey FOREIGN KEY (staff_id, provider_id) REFERENCES staff (id, provider_id),
    ADD CONSTRAINT bookings_no_overlap EXCLUDE USING gist (
        staff_id WITH =,
        tstzrange(starts_at, blocked_until, '[)') WITH &&
    ) WHERE (deleted_at IS NULL AND status IN ('pending', 'confirmed', 'completed', 'no_show'));
CREATE INDEX idx_bookings_staff_starts_at ON bookings (staff_id, starts_at);
