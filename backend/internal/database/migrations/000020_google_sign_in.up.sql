-- The permanent ID of a linked Google account. Accounts made with Google have an
-- empty password until their owner creates one.
ALTER TABLE users ADD COLUMN google_sub VARCHAR(255);
CREATE UNIQUE INDEX idx_users_google_sub ON users (google_sub) WHERE google_sub IS NOT NULL;
