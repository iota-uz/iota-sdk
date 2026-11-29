-- OIDC clients inherit Storage lifetimes when their token lifetimes are NULL.
-- Keep the migration ID from v0.57.0 so databases that applied it skip Up.
-- Stored intervals do not identify whether a database default supplied them.

-- +migrate Up
ALTER TABLE oidc.clients
    ALTER COLUMN access_token_lifetime DROP DEFAULT,
    ALTER COLUMN refresh_token_lifetime DROP DEFAULT;

-- +migrate Down
ALTER TABLE oidc.clients
    ALTER COLUMN access_token_lifetime SET DEFAULT '01:00:00'::interval,
    ALTER COLUMN refresh_token_lifetime SET DEFAULT '720:00:00'::interval;
