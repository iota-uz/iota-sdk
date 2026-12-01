-- +migrate Up
CREATE TABLE IF NOT EXISTS public.accruals (
    id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id           uuid NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
    direction           varchar(16) NOT NULL CHECK (direction IN ('INCOME', 'EXPENSE')),
    status              varchar(16) NOT NULL DEFAULT 'POSTED' CHECK (status IN ('DRAFT', 'POSTED', 'CANCELLED')),
    accounting_period   date NOT NULL,
    due_date            date,
    amount              bigint NOT NULL CHECK (amount > 0),
    currency_code       varchar(3) NOT NULL REFERENCES public.currencies(code) ON DELETE RESTRICT,
    expense_category_id uuid REFERENCES public.expense_categories(id) ON DELETE RESTRICT,
    payment_category_id uuid REFERENCES public.payment_categories(id) ON DELETE RESTRICT,
    counterparty_id     uuid REFERENCES public.counterparty(id) ON DELETE SET NULL,
    employee_id         bigint,
    project_id          uuid,
    source_type         varchar(32) NOT NULL DEFAULT 'manual',
    source_id           uuid,
    description         text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT accruals_category_matches_direction CHECK (
        (direction = 'EXPENSE' AND payment_category_id IS NULL) OR
        (direction = 'INCOME'  AND expense_category_id IS NULL)
    )
);

CREATE INDEX IF NOT EXISTS accruals_tenant_period_idx
    ON public.accruals (tenant_id, direction, status, accounting_period);
CREATE INDEX IF NOT EXISTS accruals_tenant_counterparty_idx
    ON public.accruals (tenant_id, counterparty_id) WHERE counterparty_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS accruals_tenant_employee_idx
    ON public.accruals (tenant_id, employee_id) WHERE employee_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS accruals_tenant_project_idx
    ON public.accruals (tenant_id, project_id) WHERE project_id IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS accruals_tenant_source_uidx
    ON public.accruals (tenant_id, source_type, source_id)
    WHERE source_id IS NOT NULL AND status <> 'CANCELLED';

CREATE TABLE IF NOT EXISTS public.payment_allocations (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id       uuid NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
    transaction_id  uuid NOT NULL REFERENCES public.transactions(id) ON DELETE CASCADE,
    accrual_id      uuid NOT NULL REFERENCES public.accruals(id) ON DELETE RESTRICT,
    payment_amount  bigint NOT NULL CHECK (payment_amount > 0),
    accrual_amount  bigint NOT NULL CHECK (accrual_amount > 0),
    allocated_at    date NOT NULL DEFAULT CURRENT_DATE,
    note            text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, transaction_id, accrual_id)
);

CREATE INDEX IF NOT EXISTS payment_allocations_tenant_tx_idx
    ON public.payment_allocations (tenant_id, transaction_id);
CREATE INDEX IF NOT EXISTS payment_allocations_tenant_accrual_idx
    ON public.payment_allocations (tenant_id, accrual_id);

CREATE TABLE IF NOT EXISTS public.debt_transactions (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id      uuid NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,
    debt_id        uuid NOT NULL REFERENCES public.debts(id) ON DELETE CASCADE,
    transaction_id uuid NOT NULL REFERENCES public.transactions(id) ON DELETE CASCADE,
    kind           varchar(20) NOT NULL CHECK (kind IN ('ORIGINATION', 'REPAYMENT')),
    amount         bigint NOT NULL CHECK (amount > 0),
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, debt_id, transaction_id)
);

CREATE INDEX IF NOT EXISTS debt_transactions_tenant_debt_idx
    ON public.debt_transactions (tenant_id, debt_id);
CREATE INDEX IF NOT EXISTS debt_transactions_tenant_tx_idx
    ON public.debt_transactions (tenant_id, transaction_id);

CREATE OR REPLACE VIEW analytics.accruals AS
SELECT a.id, a.tenant_id, a.direction, a.status, a.accounting_period, a.due_date,
       a.amount, a.currency_code, a.expense_category_id, a.payment_category_id,
       a.counterparty_id, a.employee_id, a.project_id, a.source_type, a.source_id,
       a.description, a.created_at, a.updated_at,
       COALESCE(alloc.allocated_amount, 0)::bigint AS allocated_amount,
       GREATEST(a.amount - COALESCE(alloc.allocated_amount, 0), 0)::bigint AS remaining_amount
FROM public.accruals a
LEFT JOIN (
    SELECT tenant_id, accrual_id, SUM(accrual_amount) AS allocated_amount
    FROM public.payment_allocations
    GROUP BY tenant_id, accrual_id
) alloc ON alloc.tenant_id = a.tenant_id AND alloc.accrual_id = a.id
WHERE a.tenant_id = current_setting('app.tenant_id', true)::uuid;
GRANT SELECT ON TABLE analytics.accruals TO bichat_agent_role;

CREATE OR REPLACE VIEW analytics.payment_allocations AS
SELECT pa.id, pa.tenant_id, pa.transaction_id, pa.accrual_id,
       pa.payment_amount, pa.accrual_amount, pa.allocated_at, pa.note, pa.created_at
FROM public.payment_allocations pa
WHERE pa.tenant_id = current_setting('app.tenant_id', true)::uuid;
GRANT SELECT ON TABLE analytics.payment_allocations TO bichat_agent_role;

CREATE OR REPLACE VIEW analytics.debt_transactions AS
SELECT dt.id, dt.tenant_id, dt.debt_id, dt.transaction_id, dt.kind, dt.amount, dt.created_at
FROM public.debt_transactions dt
WHERE dt.tenant_id = current_setting('app.tenant_id', true)::uuid;
GRANT SELECT ON TABLE analytics.debt_transactions TO bichat_agent_role;

-- +migrate Down
DROP VIEW IF EXISTS analytics.debt_transactions;
DROP VIEW IF EXISTS analytics.payment_allocations;
DROP VIEW IF EXISTS analytics.accruals;
DROP TABLE IF EXISTS public.debt_transactions;
DROP TABLE IF EXISTS public.payment_allocations;
DROP TABLE IF EXISTS public.accruals;
