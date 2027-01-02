-- +migrate Up
-- One short-lived row per issued access token. Rows expire with the token and
-- are purged on issue, so there are no foreign keys.
CREATE TABLE oidc.access_tokens (
    jti_hash character varying(64) PRIMARY KEY,
    user_id bigint NOT NULL,
    client_id character varying(255) NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    revoked_at timestamp with time zone
);

COMMENT ON TABLE oidc.access_tokens IS 'Issued access tokens by the SHA-256 of their jti; revoked_at marks tokens refused before expiry';

CREATE INDEX idx_oidc_access_tokens_user_client ON oidc.access_tokens (user_id, client_id);
CREATE INDEX idx_oidc_access_tokens_expires ON oidc.access_tokens (expires_at);

-- +migrate Down
DROP TABLE oidc.access_tokens;
