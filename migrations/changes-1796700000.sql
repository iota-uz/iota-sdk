-- +migrate Up
-- PostgreSQL's built-in SHA-256 requires no extension. Existing cookies stay valid.
ALTER TABLE sessions ADD COLUMN is_restricted boolean NOT NULL DEFAULT false;
UPDATE sessions SET is_restricted = token LIKE 'restricted.%',
    token = encode(sha256(convert_to(token, 'UTF8')), 'hex');
ALTER TABLE sessions ADD CONSTRAINT sessions_token_hash_check CHECK (token ~ '^[0-9a-f]{64}$');

-- +migrate Down
-- Hashes are irreversible; downgrade invalidates sessions instead of restoring credentials.
DELETE FROM sessions;
ALTER TABLE sessions DROP CONSTRAINT sessions_token_hash_check;
ALTER TABLE sessions DROP COLUMN is_restricted;
