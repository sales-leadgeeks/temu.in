-- What was paid out is recorded nowhere else. The older version does not know
-- these tables; the next upgrade takes them over.
CREATE TABLE rollback_payout_accounts AS SELECT * FROM payout_accounts;
CREATE TABLE rollback_payouts AS SELECT * FROM payouts;
CREATE TABLE rollback_ledger_entries AS SELECT * FROM ledger_entries;
CREATE TABLE rollback_booking_fees AS SELECT id, platform_fee_bps FROM bookings WHERE platform_fee_bps IS NOT NULL;

DROP TABLE ledger_entries;
DROP FUNCTION refuse_ledger_change();
ALTER TABLE bookings DROP COLUMN platform_fee_bps;
DROP TABLE payouts, payout_accounts;
