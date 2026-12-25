CREATE TABLE promo_codes (
    id SERIAL PRIMARY KEY,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    -- NULL: valid at every business, and Temu.in pays for the discount.
    provider_id UUID REFERENCES service_providers(id) ON DELETE CASCADE,
    code VARCHAR(30) NOT NULL CONSTRAINT promo_codes_code_check CHECK (code ~ '^[A-Z0-9]{3,30}$'),
    kind VARCHAR(10) NOT NULL CONSTRAINT promo_codes_kind_check CHECK (kind IN ('percent', 'fixed')),
    value BIGINT NOT NULL,
    -- Limits a percentage to an amount.
    max_discount BIGINT CONSTRAINT promo_codes_max_discount_check CHECK (max_discount > 0),
    min_price BIGINT NOT NULL DEFAULT 0 CONSTRAINT promo_codes_min_price_check CHECK (min_price >= 0),
    -- First and last day, on the calendar of the business.
    starts_on DATE,
    ends_on DATE,
    max_uses INTEGER CONSTRAINT promo_codes_max_uses_check CHECK (max_uses > 0),
    max_uses_per_customer INTEGER CONSTRAINT promo_codes_max_per_customer_check CHECK (max_uses_per_customer > 0),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
    CONSTRAINT promo_codes_value_check CHECK (value >= 1 AND value <= CASE kind WHEN 'percent' THEN 100 ELSE 99999999 END),
    CONSTRAINT promo_codes_dates_check CHECK (starts_on <= ends_on)
);
CREATE UNIQUE INDEX idx_promo_codes_code ON promo_codes (COALESCE(provider_id, '00000000-0000-0000-0000-000000000000'), code);

-- bookings.price stays what the customer pays; the discount is already taken
-- off.
ALTER TABLE bookings ADD COLUMN promo_code_id INTEGER REFERENCES promo_codes(id),
    ADD COLUMN discount BIGINT NOT NULL DEFAULT 0 CONSTRAINT bookings_discount_check CHECK (discount >= 0 AND (discount = 0 OR promo_code_id IS NOT NULL));
CREATE INDEX idx_bookings_promo_code ON bookings (promo_code_id, user_id) WHERE promo_code_id IS NOT NULL;
