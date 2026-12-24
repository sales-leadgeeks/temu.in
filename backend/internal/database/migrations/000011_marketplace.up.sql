CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Categories are managed by administrators and replace the fixed business_type.
CREATE TABLE categories (
    id SERIAL PRIMARY KEY,
    slug VARCHAR(60) NOT NULL UNIQUE,
    name_id VARCHAR(80) NOT NULL,
    name_en VARCHAR(80) NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
INSERT INTO categories (slug, name_id, name_en, sort_order) VALUES
    ('kecantikan', 'Kecantikan & rambut', 'Beauty & hair', 10),
    ('kesehatan', 'Kesehatan', 'Health', 20),
    ('kebugaran', 'Kebugaran & pijat', 'Fitness & massage', 30),
    ('konsultasi', 'Konsultasi', 'Consulting', 40),
    ('studio', 'Studio & fotografi', 'Studio & photography', 50),
    ('pendidikan', 'Kursus & les', 'Lessons & tutoring', 60),
    ('otomotif', 'Otomotif', 'Automotive', 70),
    ('hewan', 'Perawatan hewan', 'Pet care', 80),
    ('lainnya', 'Lainnya', 'Other', 1000);

ALTER TABLE service_providers
    ADD COLUMN category_id INTEGER REFERENCES categories(id),
    ADD COLUMN slug VARCHAR(120),
    ADD COLUMN city VARCHAR(80) NOT NULL DEFAULT '',
    ADD COLUMN phone VARCHAR(20) NOT NULL DEFAULT '',
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'pending'
        CONSTRAINT service_providers_status_check CHECK (status IN ('pending', 'approved', 'rejected', 'suspended')),
    ADD COLUMN status_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN reviewed_by INTEGER REFERENCES users(id),
    ADD COLUMN reviewed_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN rating_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN rating_avg NUMERIC(3,2) NOT NULL DEFAULT 0;

UPDATE service_providers p SET
    -- Everyone who was visible before stays visible.
    status = 'approved',
    reviewed_at = NOW(),
    category_id = (SELECT id FROM categories WHERE slug = CASE p.business_type
        WHEN 'salon' THEN 'kecantikan' WHEN 'doctor' THEN 'kesehatan'
        WHEN 'consultant' THEN 'konsultasi' WHEN 'studio' THEN 'studio' ELSE 'lainnya' END),
    description = COALESCE(description, ''),
    slug = COALESCE(NULLIF(TRIM(BOTH '-' FROM LEFT(REGEXP_REPLACE(LOWER(business_name), '[^a-z0-9]+', '-', 'g'), 100)), ''), 'penyedia');
UPDATE service_providers p SET slug = p.slug || '-' || LEFT(p.id::text, 6)
FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY slug ORDER BY created_at, id) AS n FROM service_providers) d
WHERE d.id = p.id AND d.n > 1;

ALTER TABLE service_providers
    ALTER COLUMN category_id SET NOT NULL,
    ALTER COLUMN slug SET NOT NULL,
    ALTER COLUMN description SET DEFAULT '', ALTER COLUMN description SET NOT NULL,
    DROP COLUMN business_type,
    DROP COLUMN pricing_info,
    ADD CONSTRAINT service_providers_slug_key UNIQUE (slug);
-- New accounts can own one profile; the application checks that. An account
-- that owns two keeps both, because either may have customers waiting.
CREATE INDEX idx_service_providers_owner ON service_providers (user_id);
CREATE INDEX idx_service_providers_public ON service_providers (status, category_id, city) WHERE is_active AND deleted_at IS NULL;
CREATE INDEX idx_service_providers_name_trgm ON service_providers USING gin (business_name gin_trgm_ops);

-- services.category was never exposed for writing.
DROP INDEX IF EXISTS idx_services_name;
DROP INDEX IF EXISTS idx_services_category;
ALTER TABLE services DROP COLUMN category,
    ALTER COLUMN description SET DEFAULT '',
    ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
UPDATE services SET description = '' WHERE description IS NULL;
ALTER TABLE services ALTER COLUMN description SET NOT NULL;
CREATE INDEX idx_services_name_trgm ON services USING gin (name gin_trgm_ops);

CREATE TABLE provider_photos (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL REFERENCES service_providers(id) ON DELETE CASCADE,
    width INTEGER NOT NULL,
    height INTEGER NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_provider_photos_provider ON provider_photos (provider_id, sort_order);

-- Favourites are providers. A favourite service becomes its provider.
INSERT INTO favorites (user_id, provider_id, created_at)
    SELECT f.user_id, s.provider_id, MIN(f.created_at) FROM favorites f JOIN services s ON s.id = f.service_id
    GROUP BY f.user_id, s.provider_id ON CONFLICT DO NOTHING;
DELETE FROM favorites WHERE provider_id IS NULL;
ALTER TABLE favorites DROP COLUMN service_id CASCADE, ALTER COLUMN provider_id SET NOT NULL;

ALTER TABLE reviews
    ADD COLUMN status VARCHAR(20) NOT NULL DEFAULT 'published'
        CONSTRAINT reviews_status_check CHECK (status IN ('published', 'hidden')),
    ADD COLUMN hidden_reason TEXT NOT NULL DEFAULT '',
    ADD COLUMN reply TEXT NOT NULL DEFAULT '',
    ADD COLUMN replied_at TIMESTAMP WITH TIME ZONE;
UPDATE reviews SET comment = '' WHERE comment IS NULL;
ALTER TABLE reviews ALTER COLUMN comment SET DEFAULT '', ALTER COLUMN comment SET NOT NULL;

-- What an earlier rollback of this migration put aside; see the down script.
DO $$ BEGIN
    IF TO_REGCLASS('marketplace_rollback_providers') IS NOT NULL THEN
        UPDATE service_providers p SET category_id = b.category_id, slug = b.slug, city = b.city, phone = b.phone, status = b.status,
            status_reason = b.status_reason, reviewed_by = b.reviewed_by, reviewed_at = b.reviewed_at, is_active = b.is_active
        FROM marketplace_rollback_providers b WHERE b.id = p.id;
        DROP TABLE marketplace_rollback_providers;
    END IF;
    IF TO_REGCLASS('marketplace_rollback_reviews') IS NOT NULL THEN
        UPDATE reviews r SET status = b.status, hidden_reason = b.hidden_reason, reply = b.reply, replied_at = b.replied_at, deleted_at = b.deleted_at
        FROM marketplace_rollback_reviews b WHERE b.id = r.id;
        DROP TABLE marketplace_rollback_reviews;
    END IF;
END $$;
UPDATE service_providers p SET rating_count = s.n, rating_avg = s.average
FROM (SELECT q.id, COUNT(r.id) AS n, COALESCE(AVG(r.rating), 0) AS average FROM service_providers q
    LEFT JOIN reviews r ON r.provider_id = q.id AND r.status = 'published' AND r.deleted_at IS NULL GROUP BY q.id) s
WHERE s.id = p.id;
CREATE INDEX idx_reviews_provider_published ON reviews (provider_id, created_at DESC) WHERE status = 'published' AND deleted_at IS NULL;

ALTER TABLE bookings
    ADD COLUMN customer_phone VARCHAR(20) NOT NULL DEFAULT '';
UPDATE bookings SET customer_name = COALESCE(customer_name, ''), customer_notes = COALESCE(customer_notes, ''),
    admin_notes = COALESCE(admin_notes, ''), cancellation_reason = COALESCE(cancellation_reason, '');
ALTER TABLE bookings DROP COLUMN slot;

ALTER TABLE users
    ADD COLUMN phone VARCHAR(20) NOT NULL DEFAULT '',
    -- Optional emails; the message always appears in the app.
    ADD COLUMN email_reminders BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN email_review_requests BOOLEAN NOT NULL DEFAULT TRUE;
UPDATE users SET name = '' WHERE name IS NULL;

-- 'suppressed': the account does not want this email; the message still
-- appears in the app.
ALTER TABLE notifications ADD COLUMN read_at TIMESTAMP WITH TIME ZONE,
    DROP CONSTRAINT notifications_status_check,
    ADD CONSTRAINT notifications_status_check
        CHECK (status IN ('pending', 'processing', 'retry', 'sent', 'dead_letter', 'skipped', 'suppressed'));
UPDATE notifications SET read_at = created_at;
CREATE INDEX idx_notifications_inbox ON notifications (user_id, id DESC) WHERE type NOT IN ('password_reset', 'email_verification');

CREATE INDEX idx_admin_audits_created_at ON admin_audits (created_at DESC);
