-- Billing transactions record the merchant account they were opened under (the company's connection to
-- the gateway, its credentials version and the account id), so a retry and a callback are served with the
-- credentials of that account rather than of whatever the company is connected to now.
-- NULL columns: a transaction created before this, or by a gateway without merchant credentials.
--
-- pending_operation is the provider operation id (Octo shop_transaction_id, Click merchant_trans_id) of a
-- payment stored and committed before its provider call, until the provider's result is saved; it is
-- unique per company and gateway, so concurrent attempts of one operation share one row and one binding.
-- pending_lease_until is held by the attempt that calls the provider.

-- +migrate Up
ALTER TABLE public.billing_transactions
    ADD COLUMN merchant_connection_id text,
    ADD COLUMN merchant_credentials_version integer,
    ADD COLUMN merchant_account text,
    ADD COLUMN pending_operation text,
    ADD COLUMN pending_lease_until timestamptz,
    ADD CONSTRAINT billing_transactions_merchant_complete CHECK (
        (merchant_connection_id IS NULL AND merchant_credentials_version IS NULL AND merchant_account IS NULL)
        OR (merchant_connection_id IS NOT NULL AND merchant_credentials_version IS NOT NULL
            AND merchant_credentials_version >= 1 AND merchant_account IS NOT NULL)
    );

CREATE UNIQUE INDEX billing_transactions_pending_operation_key
    ON public.billing_transactions (tenant_id, gateway, pending_operation)
    WHERE pending_operation IS NOT NULL;

-- +migrate Down
DROP INDEX IF EXISTS public.billing_transactions_pending_operation_key;

ALTER TABLE public.billing_transactions
    DROP COLUMN IF EXISTS pending_lease_until,
    DROP COLUMN IF EXISTS pending_operation,
    DROP CONSTRAINT IF EXISTS billing_transactions_merchant_complete,
    DROP COLUMN IF EXISTS merchant_account,
    DROP COLUMN IF EXISTS merchant_credentials_version,
    DROP COLUMN IF EXISTS merchant_connection_id;
