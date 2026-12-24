-- Tells every API process that a calendar changed, whatever changed it. The
-- message is sent when the transaction commits, once per business.
CREATE FUNCTION notify_availability() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'service_providers' THEN
        PERFORM pg_notify('availability', NEW.id::text);
    ELSIF TG_OP = 'DELETE' THEN
        PERFORM pg_notify('availability', OLD.provider_id::text);
    ELSE
        PERFORM pg_notify('availability', NEW.provider_id::text);
    END IF;
    RETURN NULL;
END $$;

CREATE TRIGGER bookings_notify_availability
    AFTER INSERT OR DELETE OR UPDATE OF staff_id, starts_at, ends_at, blocked_until, status, deleted_at ON bookings
    FOR EACH ROW EXECUTE FUNCTION notify_availability();
CREATE TRIGGER availability_schedules_notify_availability
    AFTER INSERT OR UPDATE OR DELETE ON availability_schedules FOR EACH ROW EXECUTE FUNCTION notify_availability();
CREATE TRIGGER availability_exceptions_notify_availability
    AFTER INSERT OR UPDATE OR DELETE ON availability_exceptions FOR EACH ROW EXECUTE FUNCTION notify_availability();
CREATE TRIGGER staff_notify_availability
    AFTER INSERT OR UPDATE OR DELETE ON staff FOR EACH ROW EXECUTE FUNCTION notify_availability();
CREATE TRIGGER staff_services_notify_availability
    AFTER INSERT OR UPDATE OR DELETE ON staff_services FOR EACH ROW EXECUTE FUNCTION notify_availability();
CREATE TRIGGER services_notify_availability
    AFTER UPDATE OF duration, is_active, deleted_at ON services FOR EACH ROW EXECUTE FUNCTION notify_availability();
CREATE TRIGGER service_providers_notify_availability
    AFTER UPDATE OF is_active, status, deleted_at, timezone, min_notice_minutes, max_advance_days, buffer_minutes ON service_providers
    FOR EACH ROW EXECUTE FUNCTION notify_availability();
