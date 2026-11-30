-- Billing transactions record the merchant account they were opened under (the company's connection to
-- the gateway, its credentials version and the account id), so a retry and a callback are served with the
-- credentials of that account rather than of whatever the company is connected to now.
-- NULL columns: a transaction created before this, or by a gateway without merchant credentials.

-- +migrate Up
ALTER TABLE public.billing_transactions
    ADD COLUMN merchant_connection_id text,
    ADD COLUMN merchant_credentials_version integer,
    ADD COLUMN merchant_account text,
    ADD CONSTRAINT billing_transactions_merchant_complete CHECK (
        (merchant_connection_id IS NULL AND merchant_credentials_version IS NULL AND merchant_account IS NULL)
        OR (merchant_connection_id IS NOT NULL AND merchant_credentials_version IS NOT NULL
            AND merchant_credentials_version >= 1 AND merchant_account IS NOT NULL)
    );

-- +migrate Down
ALTER TABLE public.billing_transactions
    DROP CONSTRAINT IF EXISTS billing_transactions_merchant_complete,
    DROP COLUMN IF EXISTS merchant_account,
    DROP COLUMN IF EXISTS merchant_credentials_version,
    DROP COLUMN IF EXISTS merchant_connection_id;
