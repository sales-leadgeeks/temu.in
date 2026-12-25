-- Measured with 100,000 bookings (scripts/load). These repeat the beginning of
-- another index, or point to so many rows that PostgreSQL never uses them.
DROP INDEX idx_service_providers_user_id; -- idx_service_providers_owner
DROP INDEX idx_service_providers_is_active;
DROP INDEX idx_services_is_active;
DROP INDEX idx_availability_schedules_day_of_week;
DROP INDEX idx_users_email; -- users_email_key
DROP INDEX idx_bookings_customer; -- idx_bookings_user_starts_at
DROP INDEX idx_favorites_user_id; -- uq_favorite_provider

-- Monitoring asks for the last day every few seconds and the administrators for a
-- range, and both read the whole table without these.
CREATE INDEX idx_bookings_created_at ON bookings (created_at);
CREATE INDEX idx_payments_created_at ON payments (created_at);
