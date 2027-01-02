-- Billing transactions record the merchant account they were opened under (the company's connection to
-- the gateway, its credentials version and the account id), so a retry and a callback are served with the
-- credentials of that account rather than of whatever the company is connected to now.
-- NULL columns: a transaction created before this, or by a gateway without merchant credentials.
--
-- provider_operation is the provider operation id (Octo shop_transaction_id) of a payment claimed and
-- committed before its provider call; it is unique per company and gateway and kept after the provider's
-- result is saved (provider_operation_settled_at), so every attempt of one operation finds one payment and
-- one binding. operation_lease_until/operation_lease_token identify the attempt allowed to call the provider.
--
-- billing_merchant_accounts is the directory of the merchant accounts payments are recorded under, per
-- company and connection: a Payme statement authenticates against it without scanning the payments.

-- +migrate Up
ALTER TABLE public.billing_transactions
    ADD COLUMN merchant_connection_id text,
    ADD COLUMN merchant_credentials_version integer,
    ADD COLUMN merchant_account text,
    ADD COLUMN provider_operation text,
    ADD COLUMN provider_operation_settled_at timestamptz,
    ADD COLUMN operation_lease_until timestamptz,
    ADD COLUMN operation_lease_token uuid,
    ADD CONSTRAINT billing_transactions_merchant_complete CHECK (
        (merchant_connection_id IS NULL AND merchant_credentials_version IS NULL AND merchant_account IS NULL)
        OR (merchant_connection_id IS NOT NULL AND merchant_credentials_version IS NOT NULL
            AND merchant_credentials_version >= 1 AND merchant_account IS NOT NULL)
    );

CREATE UNIQUE INDEX billing_transactions_provider_operation_key
    ON public.billing_transactions (tenant_id, gateway, provider_operation)
    WHERE provider_operation IS NOT NULL;

CREATE TABLE public.billing_merchant_accounts (
    tenant_id uuid NOT NULL REFERENCES public.tenants (id) ON DELETE CASCADE,
    gateway varchar(50) NOT NULL,
    connection_id text NOT NULL DEFAULT '',
    account text NOT NULL,
    credentials_version integer,
    PRIMARY KEY (tenant_id, gateway, connection_id, account)
);

-- Accounts of the payments recorded before bindings: '' connection, no version.
INSERT INTO public.billing_merchant_accounts (tenant_id, gateway, connection_id, account)
SELECT DISTINCT bt.tenant_id, bt.gateway, '', account
FROM public.billing_transactions bt
CROSS JOIN LATERAL (
    SELECT CASE bt.gateway
        WHEN 'payme' THEN bt.details ->> 'merchant_id'
        WHEN 'click' THEN bt.details ->> 'service_id'
        WHEN 'octo' THEN bt.details ->> 'octo_shop_id'
    END AS account
) accounts
WHERE bt.tenant_id IS NOT NULL AND account IS NOT NULL AND account NOT IN ('', '0')
ON CONFLICT DO NOTHING;

-- +migrate Down
DROP TABLE IF EXISTS public.billing_merchant_accounts;

DROP INDEX IF EXISTS public.billing_transactions_provider_operation_key;

ALTER TABLE public.billing_transactions
    DROP CONSTRAINT IF EXISTS billing_transactions_merchant_complete,
    DROP COLUMN IF EXISTS operation_lease_token,
    DROP COLUMN IF EXISTS operation_lease_until,
    DROP COLUMN IF EXISTS provider_operation_settled_at,
    DROP COLUMN IF EXISTS provider_operation,
    DROP COLUMN IF EXISTS merchant_account,
    DROP COLUMN IF EXISTS merchant_credentials_version,
    DROP COLUMN IF EXISTS merchant_connection_id;
