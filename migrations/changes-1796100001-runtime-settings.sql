-- Runtime settings store (#995).
--
-- public.runtime_settings: stores ONLY tenant-scoped overrides for code-registered
-- settings. Unoverridden settings resolve to their code-defined default with zero
-- per-setting migrations or seed rows.
--
-- public.runtime_settings_history: append-only audit log of every set and reset
-- action per tenant and key.

-- +migrate Up
CREATE TABLE public.runtime_settings (
    tenant_id uuid NOT NULL REFERENCES public.tenants (id) ON DELETE CASCADE,
    key text NOT NULL,
    value_json jsonb NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision >= 1),
    updated_by bigint,
    updated_by_name text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, key)
);

CREATE TABLE public.runtime_settings_history (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES public.tenants (id) ON DELETE CASCADE,
    key text NOT NULL,
    action text NOT NULL CHECK (action IN ('set', 'reset')),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    old_value_json jsonb,
    new_value_json jsonb,
    reason text NOT NULL DEFAULT '',
    changed_by bigint,
    changed_by_name text NOT NULL DEFAULT '',
    changed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX runtime_settings_history_tenant_key_id_idx
    ON public.runtime_settings_history (tenant_id, key, id DESC);

-- +migrate Down
DROP TABLE IF EXISTS public.runtime_settings_history;

DROP TABLE IF EXISTS public.runtime_settings;
