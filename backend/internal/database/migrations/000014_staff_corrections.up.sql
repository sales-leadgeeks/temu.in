-- Every request for free times looks hours up by person.
CREATE INDEX idx_availability_schedules_staff ON availability_schedules (staff_id);
-- Nobody does a service that was deleted.
DELETE FROM staff_services x USING services v WHERE v.id = x.service_id AND v.deleted_at IS NOT NULL;
