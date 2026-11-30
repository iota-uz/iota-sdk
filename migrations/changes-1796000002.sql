-- +migrate Up
-- Only roots expose a referenceable ID, so the foreign key also guards reparenting.
ALTER TABLE public.expense_categories
    ADD COLUMN parent_id uuid,
    ADD COLUMN root_id uuid GENERATED ALWAYS AS (CASE WHEN parent_id IS NULL THEN id END) STORED,
    ADD CONSTRAINT expense_categories_root_key UNIQUE (tenant_id, root_id),
    ADD CONSTRAINT expense_categories_parent_not_self CHECK (parent_id <> id),
    ADD CONSTRAINT expense_categories_parent_fkey FOREIGN KEY (tenant_id, parent_id)
        REFERENCES public.expense_categories (tenant_id, root_id) ON DELETE RESTRICT;
CREATE INDEX expense_categories_parent_idx ON public.expense_categories (tenant_id, parent_id) WHERE parent_id IS NOT NULL;

CREATE OR REPLACE VIEW analytics.expense_categories AS
SELECT c.id, c.name, c.description, c.created_at, c.updated_at, c.tenant_id, c.is_cogs,
       c.parent_id, p.name AS parent_name
FROM public.expense_categories c
LEFT JOIN public.expense_categories p ON p.id = c.parent_id AND p.tenant_id = c.tenant_id
WHERE c.tenant_id = current_setting('app.tenant_id', true)::uuid;

ALTER TABLE public.payment_categories
    ADD COLUMN parent_id uuid,
    ADD COLUMN root_id uuid GENERATED ALWAYS AS (CASE WHEN parent_id IS NULL THEN id END) STORED,
    ADD CONSTRAINT payment_categories_root_key UNIQUE (tenant_id, root_id),
    ADD CONSTRAINT payment_categories_parent_not_self CHECK (parent_id <> id),
    ADD CONSTRAINT payment_categories_parent_fkey FOREIGN KEY (tenant_id, parent_id)
        REFERENCES public.payment_categories (tenant_id, root_id) ON DELETE RESTRICT;
CREATE INDEX payment_categories_parent_idx ON public.payment_categories (tenant_id, parent_id) WHERE parent_id IS NOT NULL;

CREATE OR REPLACE VIEW analytics.payment_categories AS
SELECT c.id, c.tenant_id, c.name, c.description, c.created_at, c.updated_at,
       c.parent_id, p.name AS parent_name
FROM public.payment_categories c
LEFT JOIN public.payment_categories p ON p.id = c.parent_id AND p.tenant_id = c.tenant_id
WHERE c.tenant_id = current_setting('app.tenant_id', true)::uuid;

-- +migrate Down
DROP VIEW analytics.expense_categories;
CREATE VIEW analytics.expense_categories AS
 SELECT id,
    name,
    description,
    created_at,
    updated_at,
    tenant_id,
    is_cogs
   FROM public.expense_categories
  WHERE (tenant_id = (current_setting('app.tenant_id'::text, true))::uuid);
GRANT SELECT ON TABLE analytics.expense_categories TO bichat_agent_role;

ALTER TABLE public.expense_categories
    DROP CONSTRAINT expense_categories_parent_fkey,
    DROP COLUMN root_id,
    DROP COLUMN parent_id;

DROP VIEW analytics.payment_categories;
CREATE VIEW analytics.payment_categories AS
 SELECT id,
    tenant_id,
    name,
    description,
    created_at,
    updated_at
   FROM public.payment_categories
  WHERE (tenant_id = (current_setting('app.tenant_id'::text, true))::uuid);
GRANT SELECT ON TABLE analytics.payment_categories TO bichat_agent_role;

ALTER TABLE public.payment_categories
    DROP CONSTRAINT payment_categories_parent_fkey,
    DROP COLUMN root_id,
    DROP COLUMN parent_id;
