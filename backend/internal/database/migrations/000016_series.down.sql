ALTER TABLE service_providers DROP COLUMN allow_series;
-- The appointments stay; they are just no longer connected.
ALTER TABLE bookings DROP COLUMN series_id;
DROP TABLE booking_series;
