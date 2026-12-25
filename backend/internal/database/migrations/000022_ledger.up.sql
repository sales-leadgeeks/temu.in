-- Where payouts of a business go. The number is encrypted by the application.
CREATE TABLE payout_accounts (
    provider_id UUID PRIMARY KEY REFERENCES service_providers(id) ON DELETE CASCADE,
    bank_name VARCHAR(100) NOT NULL,
    account_holder VARCHAR(255) NOT NULL,
    account_number BYTEA NOT NULL,
    last4 VARCHAR(4) NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Money an administrator transfers to a business. The bank account is a copy:
-- a later change does not alter what was paid to whom.
CREATE TABLE payouts (
    id SERIAL PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    provider_id UUID NOT NULL REFERENCES service_providers(id),
    amount BIGINT NOT NULL CONSTRAINT payouts_amount_check CHECK (amount > 0),
    status VARCHAR(10) NOT NULL DEFAULT 'pending' CONSTRAINT payouts_status_check CHECK (status IN ('pending', 'paid', 'cancelled')),
    bank_name VARCHAR(100) NOT NULL,
    account_holder VARCHAR(255) NOT NULL,
    account_number BYTEA,
    last4 VARCHAR(4) NOT NULL,
    created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    closed_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    closed_at TIMESTAMP WITH TIME ZONE,
    -- The bank's reference of a transfer, or why it was cancelled.
    note VARCHAR(255) NOT NULL DEFAULT '',
    CONSTRAINT payouts_closed_check CHECK ((status = 'pending') = (closed_at IS NULL))
);
CREATE INDEX idx_payouts_provider ON payouts (provider_id, id);
CREATE INDEX idx_payouts_open ON payouts (id) WHERE status = 'pending';

-- The share of Temu.in in hundredths of a percent, fixed when the booking first
-- earns something. A later change of the fee does not touch it.
ALTER TABLE bookings ADD COLUMN platform_fee_bps INTEGER CONSTRAINT bookings_platform_fee_check CHECK (platform_fee_bps BETWEEN 0 AND 10000);

-- What Temu.in owes a business (positive) and has paid out or taken back
-- (negative). Entries are never changed: a correction is another entry.
CREATE TABLE ledger_entries (
    id BIGSERIAL PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    provider_id UUID NOT NULL REFERENCES service_providers(id),
    booking_id INTEGER REFERENCES bookings(id),
    payout_id INTEGER REFERENCES payouts(id),
    kind VARCHAR(10) NOT NULL CONSTRAINT ledger_entries_kind_check CHECK (kind IN ('payment', 'refund', 'fee', 'subsidy', 'payout')),
    amount BIGINT NOT NULL CONSTRAINT ledger_entries_amount_check CHECK (amount <> 0),
    CONSTRAINT ledger_entries_source_check CHECK ((kind = 'payout') = (payout_id IS NOT NULL) AND (kind = 'payout') = (booking_id IS NULL))
);
CREATE INDEX idx_ledger_entries_provider ON ledger_entries (provider_id, id);
CREATE INDEX idx_ledger_entries_booking ON ledger_entries (booking_id);
CREATE INDEX idx_ledger_entries_payout ON ledger_entries (payout_id) WHERE payout_id IS NOT NULL;

-- What has happened so far, without a fee.
INSERT INTO ledger_entries (provider_id, booking_id, kind, amount, created_at)
SELECT b.provider_id, b.id, 'payment', SUM(p.received_amount), MIN(COALESCE(p.paid_at, p.created_at))
FROM payments p JOIN bookings b ON b.id = p.booking_id
WHERE p.status IN ('succeeded', 'refunded') AND p.received_amount > 0 GROUP BY b.id;

INSERT INTO ledger_entries (provider_id, booking_id, kind, amount, created_at)
SELECT b.provider_id, b.id, 'refund', -SUM(r.amount), MIN(r.created_at)
FROM refunds r JOIN bookings b ON b.id = r.booking_id
WHERE r.status <> 'dismissed' AND r.amount > 0 GROUP BY b.id;

UPDATE bookings SET platform_fee_bps = 0 WHERE id IN (SELECT booking_id FROM ledger_entries);

CREATE FUNCTION refuse_ledger_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger entries cannot be changed; add a correction instead';
END $$;
CREATE TRIGGER ledger_entries_append_only BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION refuse_ledger_change();
