CREATE TABLE billing_transactions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid REFERENCES tenants (id) ON DELETE CASCADE,
    status varchar(50) NOT NULL CHECK (status IN ('created', 'pending', 'completed', 'failed', 'canceled', 'refunded', 'partially-refunded', 'expired')),
    quantity float8 NOT NULL,
    currency varchar(3) NOT NULL CHECK (currency IN ('UZS', 'USD', 'EUR', 'RUB')),
    gateway varchar(50) NOT NULL CHECK (gateway IN ('click', 'payme', 'octo', 'stripe', 'cash', 'transfer', 'integrator', 'uzum')),
    details jsonb NOT NULL,
    merchant_connection_id text,
    merchant_credentials_version integer,
    merchant_account text,
    provider_operation text,
    provider_operation_settled_at timestamptz,
    operation_lease_until timestamptz,
    operation_lease_token uuid,
    created_at timestamptz NOT NULL DEFAULT NOW(),
    updated_at timestamptz NOT NULL DEFAULT NOW(),
    CONSTRAINT billing_transactions_merchant_complete CHECK ((merchant_connection_id IS NULL AND merchant_credentials_version IS NULL AND merchant_account IS NULL) OR (merchant_connection_id IS NOT NULL AND merchant_credentials_version IS NOT NULL AND merchant_credentials_version >= 1 AND merchant_account IS NOT NULL))
);

CREATE INDEX idx_billing_transactions_status ON billing_transactions (status);

CREATE INDEX idx_billing_transactions_gateway ON billing_transactions (gateway);

CREATE INDEX idx_billing_transactions_tenant_id ON billing_transactions (tenant_id);

CREATE UNIQUE INDEX billing_transactions_provider_operation_key ON billing_transactions (tenant_id, gateway, provider_operation)
WHERE
    provider_operation IS NOT NULL;

CREATE TABLE billing_merchant_accounts (
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    gateway varchar(50) NOT NULL,
    connection_id text NOT NULL DEFAULT '',
    account text NOT NULL,
    credentials_version integer,
    PRIMARY KEY (tenant_id, gateway, connection_id, account)
);

