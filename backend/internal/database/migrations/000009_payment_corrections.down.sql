DELETE FROM refunds WHERE status = 'dismissed';
ALTER TABLE refunds DROP CONSTRAINT refunds_status_check;
ALTER TABLE refunds ADD CONSTRAINT refunds_status_check
    CHECK (status IN ('pending', 'processing', 'manual_required', 'succeeded'));
ALTER TABLE payments DROP COLUMN received_amount;
