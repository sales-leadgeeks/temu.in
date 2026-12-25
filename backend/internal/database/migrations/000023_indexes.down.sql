CREATE INDEX idx_service_providers_user_id ON service_providers (user_id);
CREATE INDEX idx_service_providers_is_active ON service_providers (is_active);
CREATE INDEX idx_services_is_active ON services (is_active);
CREATE INDEX idx_availability_schedules_day_of_week ON availability_schedules (day_of_week);
CREATE INDEX idx_users_email ON users (email);
CREATE INDEX idx_bookings_customer ON bookings (user_id);
CREATE INDEX idx_favorites_user_id ON favorites (user_id);
DROP INDEX idx_payments_created_at;
DROP INDEX idx_bookings_created_at;
