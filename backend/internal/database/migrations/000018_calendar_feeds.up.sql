-- A private address that calendar apps read. Only the hash is stored, so an
-- address is shown once and can be replaced or revoked.
CREATE TABLE calendar_feeds (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind VARCHAR(10) NOT NULL CONSTRAINT calendar_feeds_kind_check CHECK (kind IN ('customer', 'business')),
    token_hash CHAR(64) NOT NULL UNIQUE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at TIMESTAMP WITH TIME ZONE,
    PRIMARY KEY (user_id, kind)
);
