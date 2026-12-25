-- Set while the account needs a second factor to sign in.
ALTER TABLE users ADD COLUMN two_factor_at TIMESTAMP WITH TIME ZONE;

-- The shared secret of an authenticator app, encrypted by the application.
CREATE TABLE two_factor_secrets (
    user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    secret BYTEA NOT NULL,
    -- The 30-second step of the last accepted code, so none works twice.
    last_step BIGINT NOT NULL DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- One-time codes for a lost device. A used code is deleted.
CREATE TABLE recovery_codes (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash CHAR(64) NOT NULL,
    PRIMARY KEY (user_id, code_hash)
);
