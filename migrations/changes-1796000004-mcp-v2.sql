-- +migrate Up
ALTER TABLE mcp.plans
    ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'pending_approval',
    ADD COLUMN IF NOT EXISTS execution_mode text NOT NULL DEFAULT 'approve',
    ADD COLUMN IF NOT EXISTS policy_reasons jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS idempotency_key text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS applied_operation_id uuid,
    ADD COLUMN IF NOT EXISTS excluded_indices jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS rejected_by text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS rejected_at timestamptz,
    ADD COLUMN IF NOT EXISTS rejection_note text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP;

CREATE INDEX IF NOT EXISTS mcp_plans_tenant_status_created_idx
    ON mcp.plans (tenant_id, status, created_at DESC);

ALTER TABLE mcp.operations
    ADD COLUMN IF NOT EXISTS undo_payload jsonb,
    ADD COLUMN IF NOT EXISTS undoable boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS undone_at timestamptz,
    ADD COLUMN IF NOT EXISTS undone_by text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS undo_operation_id uuid,
    ADD COLUMN IF NOT EXISTS client_id text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reason text NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS mcp_operations_tenant_created_idx
    ON mcp.operations (tenant_id, created_at DESC);

CREATE TABLE IF NOT EXISTS mcp.policy_rules (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    scope_type text NOT NULL,
    scope_id text NOT NULL DEFAULT '',
    entity text NOT NULL DEFAULT '*',
    op text NOT NULL DEFAULT '*',
    mode text NOT NULL,
    expression text NOT NULL DEFAULT '',
    priority int NOT NULL DEFAULT 100,
    description text NOT NULL DEFAULT '',
    enabled boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS mcp_policy_rules_tenant_enabled_priority_idx
    ON mcp.policy_rules (tenant_id, enabled, priority);

CREATE TABLE IF NOT EXISTS mcp.policy_grants (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    subject text NOT NULL,
    client_id text NOT NULL DEFAULT '',
    entity text NOT NULL,
    op text NOT NULL,
    max_amount_minor bigint,
    currency text NOT NULL DEFAULT '',
    max_batch int NOT NULL DEFAULT 10,
    expires_at timestamptz,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at timestamptz
);

CREATE INDEX IF NOT EXISTS mcp_policy_grants_tenant_subject_entity_op_idx
    ON mcp.policy_grants (tenant_id, subject, entity, op);

CREATE TABLE IF NOT EXISTS mcp.problems (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    subject text NOT NULL DEFAULT '',
    client_id text NOT NULL DEFAULT '',
    dedup_key text NOT NULL,
    origin text NOT NULL DEFAULT 'auto',
    kind text NOT NULL DEFAULT '',
    method text NOT NULL DEFAULT '',
    error_code text NOT NULL DEFAULT '',
    summary text NOT NULL DEFAULT '',
    details jsonb NOT NULL DEFAULT '{}'::jsonb,
    recent_calls jsonb NOT NULL DEFAULT '[]'::jsonb,
    occurrences int NOT NULL DEFAULT 1,
    total_ms bigint NOT NULL DEFAULT 0,
    max_ms bigint NOT NULL DEFAULT 0,
    first_seen_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    last_seen_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    resolved_at timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS mcp_problems_tenant_dedup_key_idx
    ON mcp.problems (tenant_id, dedup_key);

CREATE TABLE IF NOT EXISTS mcp.tokens (
    id uuid PRIMARY KEY,
    tenant_id uuid NOT NULL,
    user_id bigint NOT NULL,
    name text NOT NULL,
    prefix text NOT NULL,
    token_hash text NOT NULL UNIQUE,
    token_class text NOT NULL DEFAULT 'personal',
    scopes text[] NOT NULL DEFAULT '{}',
    autonomy_mode text NOT NULL DEFAULT 'auto_guarded',
    last_used_at timestamptz,
    last_ip text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    expires_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS mcp_tokens_tenant_user_idx
    ON mcp.tokens (tenant_id, user_id);

CREATE TABLE IF NOT EXISTS mcp.connections (
    tenant_id uuid NOT NULL,
    user_id bigint NOT NULL,
    client_id text NOT NULL,
    client_name text NOT NULL DEFAULT '',
    autonomy_mode text NOT NULL DEFAULT 'auto_guarded',
    last_used_at timestamptz,
    last_ip text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    revoked_before timestamptz,
    updated_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (tenant_id, user_id, client_id)
);

-- +migrate Down
DROP TABLE IF EXISTS mcp.connections;
DROP TABLE IF EXISTS mcp.tokens;
DROP TABLE IF EXISTS mcp.problems;
DROP TABLE IF EXISTS mcp.policy_grants;
DROP TABLE IF EXISTS mcp.policy_rules;

DROP INDEX IF EXISTS mcp.mcp_operations_tenant_created_idx;
ALTER TABLE mcp.operations
    DROP COLUMN IF EXISTS reason,
    DROP COLUMN IF EXISTS client_id,
    DROP COLUMN IF EXISTS undo_operation_id,
    DROP COLUMN IF EXISTS undone_by,
    DROP COLUMN IF EXISTS undone_at,
    DROP COLUMN IF EXISTS undoable,
    DROP COLUMN IF EXISTS undo_payload;

DROP INDEX IF EXISTS mcp.mcp_plans_tenant_status_created_idx;
ALTER TABLE mcp.plans
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS rejection_note,
    DROP COLUMN IF EXISTS rejected_at,
    DROP COLUMN IF EXISTS rejected_by,
    DROP COLUMN IF EXISTS excluded_indices,
    DROP COLUMN IF EXISTS applied_operation_id,
    DROP COLUMN IF EXISTS idempotency_key,
    DROP COLUMN IF EXISTS policy_reasons,
    DROP COLUMN IF EXISTS execution_mode,
    DROP COLUMN IF EXISTS status;
