DROP INDEX idx_admin_audits_created_at;
DROP INDEX idx_notifications_inbox;
UPDATE notifications SET status = 'skipped' WHERE status = 'suppressed';
ALTER TABLE notifications DROP COLUMN read_at,
    DROP CONSTRAINT notifications_status_check,
    ADD CONSTRAINT notifications_status_check
        CHECK (status IN ('pending', 'processing', 'retry', 'sent', 'dead_letter', 'skipped'));
ALTER TABLE users DROP COLUMN email_review_requests, DROP COLUMN email_reminders, DROP COLUMN phone;
ALTER TABLE bookings ADD COLUMN slot VARCHAR(255), DROP COLUMN customer_phone;

-- The old schema has no place for decisions made since: approvals, hidden
-- reviews and replies are put aside, and come back when this migration is
-- applied again. The old code shows every review, so hidden ones are archived.
CREATE TABLE marketplace_rollback_reviews AS
    SELECT id, status, hidden_reason, reply, replied_at, deleted_at FROM reviews WHERE status <> 'published' OR reply <> '';
CREATE TABLE marketplace_rollback_providers AS
    SELECT id, category_id, slug, city, phone, status, status_reason, reviewed_by, reviewed_at, is_active FROM service_providers;
UPDATE reviews SET deleted_at = COALESCE(deleted_at, NOW()) WHERE status = 'hidden';
DROP INDEX idx_reviews_provider_published;
ALTER TABLE reviews DROP COLUMN replied_at, DROP COLUMN reply, DROP COLUMN hidden_reason, DROP COLUMN status,
    ALTER COLUMN comment DROP NOT NULL, ALTER COLUMN comment DROP DEFAULT;

ALTER TABLE favorites
    ADD COLUMN service_id UUID REFERENCES services(id) ON DELETE CASCADE,
    ALTER COLUMN provider_id DROP NOT NULL,
    ADD CONSTRAINT chk_favorite_target CHECK (service_id IS NOT NULL OR provider_id IS NOT NULL),
    ADD CONSTRAINT uq_favorite_service UNIQUE (user_id, service_id);

DROP TABLE provider_photos;

DROP INDEX idx_services_name_trgm;
ALTER TABLE services DROP COLUMN sort_order, ADD COLUMN category VARCHAR(100),
    ALTER COLUMN description DROP NOT NULL, ALTER COLUMN description DROP DEFAULT;
CREATE INDEX idx_services_name ON services USING gin(to_tsvector('english', name));
CREATE INDEX idx_services_category ON services(category) WHERE category IS NOT NULL;

DROP INDEX idx_service_providers_name_trgm;
DROP INDEX idx_service_providers_public;
DROP INDEX idx_service_providers_owner;
ALTER TABLE service_providers ADD COLUMN business_type VARCHAR(50), ADD COLUMN pricing_info JSONB;
UPDATE service_providers p SET business_type = CASE c.slug
    WHEN 'kecantikan' THEN 'salon' WHEN 'kesehatan' THEN 'doctor' WHEN 'studio' THEN 'studio' ELSE 'consultant' END
FROM categories c WHERE c.id = p.category_id;
-- The old code shows every active provider, so the ones that may not be public
-- must not be active.
UPDATE service_providers SET is_active = FALSE WHERE status <> 'approved';
ALTER TABLE service_providers
    ALTER COLUMN business_type SET NOT NULL,
    ALTER COLUMN description DROP NOT NULL, ALTER COLUMN description DROP DEFAULT,
    DROP COLUMN rating_avg, DROP COLUMN rating_count, DROP COLUMN reviewed_at, DROP COLUMN reviewed_by,
    DROP COLUMN status_reason, DROP COLUMN status, DROP COLUMN phone, DROP COLUMN city, DROP COLUMN slug, DROP COLUMN category_id;
CREATE INDEX idx_service_providers_business_type ON service_providers(business_type);
DROP TABLE categories;
