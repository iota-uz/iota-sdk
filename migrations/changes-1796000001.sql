-- Migration: Allow OIDC client token lifetimes to inherit global defaults
-- Date: 2026-11-28
-- Purpose: Drop static 1h/720h column defaults on oidc.clients.access_token_lifetime
--          and oidc.clients.refresh_token_lifetime and convert legacy default values
--          to NULL so pre-upgrade clients continue inheriting the configured global
--          OIDC Storage lifetimes instead of silently overriding them on upgrade.
-- Down is not an exact inverse: Up nulls only the legacy 1h/720h values, and
-- once NULL they cannot be told apart from lifetimes that were already NULL,
-- so Down sets every NULL lifetime to 1h/720h. Clients that inherited the
-- global defaults before Up get explicit 1h/720h lifetimes after Down.

-- +migrate Up
ALTER TABLE oidc.clients
    ALTER COLUMN access_token_lifetime DROP DEFAULT,
    ALTER COLUMN refresh_token_lifetime DROP DEFAULT;

UPDATE oidc.clients
SET access_token_lifetime = NULL
WHERE access_token_lifetime = '01:00:00'::interval;

UPDATE oidc.clients
SET refresh_token_lifetime = NULL
WHERE refresh_token_lifetime = '720:00:00'::interval;

-- +migrate Down
UPDATE oidc.clients
SET access_token_lifetime = '01:00:00'::interval
WHERE access_token_lifetime IS NULL;

UPDATE oidc.clients
SET refresh_token_lifetime = '720:00:00'::interval
WHERE refresh_token_lifetime IS NULL;

ALTER TABLE oidc.clients
    ALTER COLUMN access_token_lifetime SET DEFAULT '01:00:00'::interval,
    ALTER COLUMN refresh_token_lifetime SET DEFAULT '720:00:00'::interval;
