-- Appointments that repeat every week or every two weeks. Each one stays a
-- booking of its own, with its own payment, terms and refund.
CREATE TABLE booking_series (
    id SERIAL PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    every_weeks INTEGER NOT NULL CONSTRAINT booking_series_interval_check CHECK (every_weeks IN (1, 2))
);
ALTER TABLE bookings ADD COLUMN series_id INTEGER REFERENCES booking_series(id);
CREATE INDEX idx_bookings_series ON bookings (series_id, starts_at) WHERE series_id IS NOT NULL;

-- Later appointments of a series are reserved before they are paid, so the
-- owner decides whether to allow it.
ALTER TABLE service_providers ADD COLUMN allow_series BOOLEAN NOT NULL DEFAULT FALSE;
