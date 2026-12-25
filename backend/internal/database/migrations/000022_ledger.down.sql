DROP TABLE ledger_entries;
DROP FUNCTION refuse_ledger_change();
ALTER TABLE bookings DROP COLUMN platform_fee_bps;
DROP TABLE payouts, payout_accounts;
