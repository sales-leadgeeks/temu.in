-- Emails that differ only in case or surrounding spaces reach the same mailbox,
-- so such accounts belong to one person. Keep the verified (then oldest) one
-- and move everything the others own to it.
CREATE TEMPORARY TABLE account_merge ON COMMIT DROP AS
SELECT id AS old_id, FIRST_VALUE(id) OVER (
    PARTITION BY LOWER(TRIM(email)) ORDER BY (deleted_at IS NULL) DESC, COALESCE(is_verified, FALSE) DESC, id
) AS new_id FROM users;
DELETE FROM account_merge WHERE old_id = new_id;

UPDATE bookings t SET user_id = m.new_id FROM account_merge m WHERE t.user_id = m.old_id;
UPDATE payments t SET user_id = m.new_id FROM account_merge m WHERE t.user_id = m.old_id;
UPDATE refunds t SET completed_by = m.new_id FROM account_merge m WHERE t.completed_by = m.old_id;
UPDATE reviews t SET user_id = m.new_id FROM account_merge m WHERE t.user_id = m.old_id;
UPDATE service_providers t SET user_id = m.new_id FROM account_merge m WHERE t.user_id = m.old_id;
UPDATE notifications t SET user_id = m.new_id FROM account_merge m WHERE t.user_id = m.old_id;
UPDATE admin_audits t SET actor_id = m.new_id FROM account_merge m WHERE t.actor_id = m.old_id;
INSERT INTO favorites (user_id, service_id, provider_id, created_at)
    SELECT m.new_id, f.service_id, f.provider_id, f.created_at FROM favorites f JOIN account_merge m ON m.old_id = f.user_id
    ON CONFLICT DO NOTHING;
-- Tokens, idempotency keys and duplicate favourites go with the account.
DELETE FROM users u USING account_merge m WHERE u.id = m.old_id;

UPDATE users SET email = LOWER(TRIM(email)), is_verified = COALESCE(is_verified, FALSE),
    role = CASE WHEN role = 'admin' THEN 'admin' ELSE 'user' END;
ALTER TABLE users
    ALTER COLUMN is_verified SET NOT NULL,
    ADD CONSTRAINT users_email_normalized CHECK (email = LOWER(TRIM(email))),
    ADD CONSTRAINT users_role_check CHECK (role IN ('user', 'admin')),
    ADD COLUMN suspended_at TIMESTAMP WITH TIME ZONE,
    ADD COLUMN suspension_reason TEXT NOT NULL DEFAULT '';

-- One-time tokens are stored hashed. Existing links keep working because the
-- stored plaintext is hashed here.
CREATE TABLE user_tokens (
    token_hash CHAR(64) PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind VARCHAR(30) NOT NULL CHECK (kind IN ('password_reset', 'email_verification')),
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX idx_user_tokens_user_id ON user_tokens (user_id, kind);
INSERT INTO user_tokens (token_hash, user_id, kind, expires_at)
    SELECT encode(digest(token_hash, 'sha256'), 'hex'), user_id, 'password_reset', expires_at
    FROM password_resets WHERE expires_at > NOW() ON CONFLICT DO NOTHING;
INSERT INTO user_tokens (token_hash, user_id, kind, expires_at)
    SELECT encode(digest(verification_token, 'sha256'), 'hex'), id, 'email_verification', NOW() + INTERVAL '24 hours'
    FROM users WHERE verification_token IS NOT NULL ON CONFLICT DO NOTHING;
DROP TABLE password_resets;
ALTER TABLE users DROP COLUMN verification_token;

-- A session is a family of rotating refresh tokens. Everyone signs in once more
-- after this migration: old tokens carry no session.
DROP TABLE refresh_tokens;
CREATE TABLE sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_used_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    revoked_at TIMESTAMP WITH TIME ZONE,
    revoked_reason VARCHAR(30) NOT NULL DEFAULT '',
    user_agent VARCHAR(255) NOT NULL DEFAULT '',
    ip VARCHAR(64) NOT NULL DEFAULT ''
);
CREATE INDEX idx_sessions_user_id ON sessions (user_id);
CREATE INDEX idx_sessions_expires_at ON sessions (expires_at);
CREATE TABLE refresh_tokens (
    token_hash CHAR(64) PRIMARY KEY,
    session_id UUID NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    -- Set when the token was exchanged; using it again later is theft.
    rotated_at TIMESTAMP WITH TIME ZONE
);
CREATE INDEX idx_refresh_tokens_session_id ON refresh_tokens (session_id);
