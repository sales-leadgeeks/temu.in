-- Customers who want a time on a day that is full, served in the order in which
-- they joined.
CREATE TABLE waitlist_entries (
    id SERIAL PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider_id UUID NOT NULL REFERENCES service_providers(id) ON DELETE CASCADE,
    service_id UUID NOT NULL,
    staff_id UUID,
    -- The wanted day and part of it, on the provider's wall clock.
    date DATE NOT NULL,
    from_time TIME NOT NULL DEFAULT '00:00',
    to_time TIME NOT NULL DEFAULT '24:00',
    status VARCHAR(20) NOT NULL DEFAULT 'waiting'
        CONSTRAINT waitlist_entries_status_check CHECK (status IN ('waiting', 'offered', 'accepted', 'missed', 'left', 'ended')),
    -- The time that was offered.
    booking_id INTEGER REFERENCES bookings(id),
    CONSTRAINT waitlist_entries_times_check CHECK (from_time < to_time),
    CONSTRAINT waitlist_entries_offer_check CHECK (status <> 'offered' OR booking_id IS NOT NULL),
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id) ON DELETE CASCADE,
    FOREIGN KEY (staff_id, provider_id) REFERENCES staff (id, provider_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX idx_waitlist_entries_active ON waitlist_entries (user_id, service_id, date) WHERE status IN ('waiting', 'offered');
CREATE INDEX idx_waitlist_entries_waiting ON waitlist_entries (provider_id, created_at) WHERE status = 'waiting';
CREATE INDEX idx_waitlist_entries_booking ON waitlist_entries (booking_id) WHERE booking_id IS NOT NULL;

-- A pending booking that holds a time for somebody on the waitlist who has not
-- accepted it yet.
ALTER TABLE bookings ADD COLUMN is_offer BOOLEAN NOT NULL DEFAULT FALSE,
    ADD CONSTRAINT bookings_offer_check CHECK (NOT is_offer OR status IN ('pending', 'expired', 'cancelled'));
