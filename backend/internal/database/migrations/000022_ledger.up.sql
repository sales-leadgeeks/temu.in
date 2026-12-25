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
    status VARCHAR(10) NOT NULL DEFAULT 'pending' CONSTRAINT payouts_status_check CHECK (status IN ('pending', 'paid', 'cancelled', 'returned')),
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

-- After a rollback: the books as they were. They show what was paid out, which
-- nothing else does.
DO $$
BEGIN
    IF to_regclass('rollback_ledger_entries') IS NOT NULL THEN
        INSERT INTO payout_accounts SELECT * FROM rollback_payout_accounts;
        INSERT INTO payouts SELECT * FROM rollback_payouts;
        INSERT INTO ledger_entries SELECT * FROM rollback_ledger_entries;
        UPDATE bookings b SET platform_fee_bps = r.platform_fee_bps FROM rollback_booking_fees r WHERE r.id = b.id;
        PERFORM setval('payouts_id_seq', (SELECT COALESCE(MAX(id), 0) + 1 FROM payouts), FALSE);
        PERFORM setval('ledger_entries_id_seq', (SELECT COALESCE(MAX(id), 0) + 1 FROM ledger_entries), FALSE);
        DROP TABLE rollback_ledger_entries, rollback_payouts, rollback_payout_accounts, rollback_booking_fees;
    END IF;
END $$;

-- What has happened so far, or since the rollback, as far as the books do not say
-- so yet. This is internal/ledger.Sync in SQL, rounding included. Only bookings
-- whose fee was fixed before a rollback have one.
INSERT INTO ledger_entries (provider_id, booking_id, kind, amount, created_at)
WITH money AS (
    SELECT b.id, b.provider_id, b.price, b.status, b.created_at, b.platform_fee_bps,
        COALESCE((SELECT SUM(received_amount) FROM payments WHERE booking_id = b.id AND status IN ('succeeded', 'refunded')), 0) AS paid,
        COALESCE((SELECT SUM(amount) FROM refunds WHERE booking_id = b.id AND status <> 'dismissed'), 0) AS returned,
        (SELECT MIN(COALESCE(paid_at, created_at)) FROM payments WHERE booking_id = b.id AND status IN ('succeeded', 'refunded')) AS paid_at,
        (SELECT MIN(created_at) FROM refunds WHERE booking_id = b.id AND status <> 'dismissed') AS returned_at,
        -- Only codes of Temu.in: a business bears its own discounts.
        CASE WHEN c.id IS NULL THEN 0 ELSE b.discount END AS discount
    FROM bookings b LEFT JOIN promo_codes c ON c.id = b.promo_code_id AND c.provider_id IS NULL
), wanted AS (
    SELECT id, provider_id, 'payment' AS kind, paid AS amount, paid_at AS at FROM money
    UNION ALL
    SELECT id, provider_id, 'refund', -returned, returned_at FROM money
    UNION ALL
    SELECT id, provider_id, 'subsidy', CASE
            WHEN price > 0 THEN FLOOR(discount * GREATEST(0, LEAST(paid - returned, price)) / price)
            WHEN status IN ('confirmed', 'completed', 'no_show') THEN discount
            ELSE 0 END, COALESCE(paid_at, created_at) FROM money
), complete AS (
    SELECT * FROM wanted
    UNION ALL
    SELECT m.id, m.provider_id, 'fee', -FLOOR(GREATEST(0, m.paid - m.returned + s.amount) * COALESCE(m.platform_fee_bps, 0) / 10000), COALESCE(m.returned_at, m.paid_at) FROM money m JOIN wanted s ON s.id = m.id AND s.kind = 'subsidy'
)
SELECT provider_id, id, kind, amount - had, COALESCE(at, NOW()) FROM (
    SELECT w.*, COALESCE((SELECT SUM(e.amount) FROM ledger_entries e WHERE e.booking_id = w.id AND e.kind = w.kind), 0) AS had FROM complete w
) d WHERE amount <> had ORDER BY COALESCE(at, NOW()), id, kind;

UPDATE bookings SET platform_fee_bps = 0 WHERE platform_fee_bps IS NULL AND id IN (SELECT booking_id FROM ledger_entries);

CREATE FUNCTION refuse_ledger_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'ledger entries cannot be changed; add a correction instead';
END $$;
CREATE TRIGGER ledger_entries_append_only BEFORE UPDATE OR DELETE ON ledger_entries
    FOR EACH STATEMENT EXECUTE FUNCTION refuse_ledger_change();
