CREATE TABLE counterparty (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    tin varchar(20),
    name varchar(255) NOT NULL,
    type VARCHAR(255) NOT NULL, -- customer, supplier, individual
    legal_type varchar(255) NOT NULL, -- LLC, JSC, etc.
    legal_address varchar(255),
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    UNIQUE (tenant_id, tin)
);

CREATE TABLE counterparty_contacts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    counterparty_id uuid NOT NULL REFERENCES counterparty (id) ON DELETE CASCADE,
    first_name varchar(255) NOT NULL,
    last_name varchar(255) NOT NULL,
    middle_name varchar(255) NULL,
    email varchar(255),
    phone varchar(255),
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);

CREATE TABLE inventory (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name varchar(255) NOT NULL,
    description text,
    currency_id varchar(3) REFERENCES currencies (code) ON DELETE SET NULL,
    price bigint NOT NULL,
    quantity int NOT NULL,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    UNIQUE (tenant_id, name)
);

CREATE TABLE expense_categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name varchar(255) NOT NULL,
    description text,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    UNIQUE (tenant_id, name),
    parent_id uuid,
    root_id uuid GENERATED ALWAYS AS ( CASE WHEN parent_id IS NULL THEN
        id
    END) STORED,
    CONSTRAINT expense_categories_root_key UNIQUE (tenant_id, root_id),
    CONSTRAINT expense_categories_parent_not_self CHECK (parent_id <> id),
    CONSTRAINT expense_categories_parent_fkey FOREIGN KEY (tenant_id, parent_id) REFERENCES expense_categories (tenant_id, root_id) ON DELETE RESTRICT
);

CREATE TABLE money_accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name varchar(255) NOT NULL,
    account_number varchar(255) NOT NULL,
    description text,
    balance bigint NOT NULL,
    balance_currency_id varchar(3) NOT NULL REFERENCES currencies (code) ON DELETE CASCADE,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    UNIQUE (tenant_id, account_number)
);

CREATE TABLE transactions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    amount bigint NOT NULL,
    origin_account_id uuid REFERENCES money_accounts (id) ON DELETE RESTRICT,
    destination_account_id uuid REFERENCES money_accounts (id) ON DELETE RESTRICT,
    transaction_date date NOT NULL DEFAULT now() ::date,
    accounting_period date NOT NULL DEFAULT now() ::date,
    transaction_type varchar(255) NOT NULL, -- income, expense, transfer, exchange
    comment text,
    -- Exchange operation fields
    exchange_rate numeric(18, 8), -- Exchange rate used for currency conversion
    destination_amount bigint, -- Amount in destination currency (for exchange operations)
    created_at timestamp with time zone DEFAULT now()
);

CREATE TABLE expenses (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    transaction_id uuid NOT NULL REFERENCES transactions (id) ON DELETE CASCADE,
    category_id uuid NOT NULL REFERENCES expense_categories (id) ON DELETE CASCADE,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);

CREATE TABLE payment_categories (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name varchar(255) NOT NULL,
    description text,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now(),
    UNIQUE (tenant_id, name),
    parent_id uuid,
    root_id uuid GENERATED ALWAYS AS ( CASE WHEN parent_id IS NULL THEN
        id
    END) STORED,
    CONSTRAINT payment_categories_root_key UNIQUE (tenant_id, root_id),
    CONSTRAINT payment_categories_parent_not_self CHECK (parent_id <> id),
    CONSTRAINT payment_categories_parent_fkey FOREIGN KEY (tenant_id, parent_id) REFERENCES payment_categories (tenant_id, root_id) ON DELETE RESTRICT
);

CREATE TABLE payments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    transaction_id uuid NOT NULL REFERENCES transactions (id) ON DELETE RESTRICT,
    counterparty_id uuid NOT NULL REFERENCES counterparty (id) ON DELETE RESTRICT,
    payment_category_id uuid REFERENCES payment_categories (id) ON DELETE SET NULL,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);

CREATE TABLE debts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid (),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    type varchar(20) NOT NULL CHECK (type IN ('RECEIVABLE', 'PAYABLE')),
    status varchar(20) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'SETTLED', 'PARTIAL', 'WRITTEN_OFF', 'CANCELLED')),
    counterparty_id uuid NOT NULL REFERENCES counterparty (id) ON DELETE RESTRICT,
    original_amount bigint NOT NULL,
    original_amount_currency_id varchar(3) NOT NULL REFERENCES currencies (code) ON DELETE CASCADE,
    outstanding_amount bigint NOT NULL,
    outstanding_currency_id varchar(3) NOT NULL REFERENCES currencies (code) ON DELETE CASCADE,
    description text NOT NULL,
    due_date date,
    settlement_transaction_id uuid REFERENCES transactions (id) ON DELETE SET NULL,
    money_account_id uuid REFERENCES money_accounts (id) ON DELETE SET NULL,
    project_id uuid REFERENCES projects (id) ON DELETE SET NULL,
    created_at timestamp with time zone DEFAULT now(),
    updated_at timestamp with time zone DEFAULT now()
);

CREATE INDEX expenses_category_id_idx ON expenses (category_id);

CREATE INDEX expenses_transaction_id_idx ON expenses (transaction_id);

CREATE INDEX payments_counterparty_id_idx ON payments (counterparty_id);

CREATE INDEX payments_transaction_id_idx ON payments (transaction_id);

CREATE INDEX payments_payment_category_id_idx ON payments (payment_category_id);

CREATE INDEX payment_categories_tenant_id_idx ON payment_categories (tenant_id);

CREATE INDEX transactions_tenant_id_idx ON transactions (tenant_id);

CREATE INDEX transactions_destination_account_id_idx ON transactions (destination_account_id);

CREATE INDEX transactions_origin_account_id_idx ON transactions (origin_account_id);

CREATE INDEX counterparty_tenant_id_idx ON counterparty (tenant_id);

CREATE INDEX counterparty_contacts_counterparty_id_idx ON counterparty_contacts (counterparty_id);

CREATE INDEX counterparty_tin_idx ON counterparty (tin);

CREATE INDEX inventory_tenant_id_idx ON inventory (tenant_id);

CREATE INDEX inventory_currency_id_idx ON inventory (currency_id);

CREATE INDEX expense_categories_tenant_id_idx ON expense_categories (tenant_id);

CREATE INDEX money_accounts_tenant_id_idx ON money_accounts (tenant_id);

CREATE INDEX money_accounts_balance_currency_id_idx ON money_accounts (balance_currency_id);

CREATE INDEX debts_tenant_id_idx ON debts (tenant_id);

CREATE INDEX debts_counterparty_id_idx ON debts (counterparty_id);

CREATE INDEX debts_type_idx ON debts (type);

CREATE INDEX debts_status_idx ON debts (status);

CREATE INDEX debts_due_date_idx ON debts (due_date);

CREATE INDEX debts_settlement_transaction_id_idx ON debts (settlement_transaction_id);

CREATE INDEX debts_original_amount_currency_id_idx ON debts (original_amount_currency_id);

CREATE INDEX debts_outstanding_currency_id_idx ON debts (outstanding_currency_id);

CREATE INDEX debts_money_account_id_idx ON debts (money_account_id);

CREATE INDEX debts_project_id_idx ON debts (project_id);

CREATE INDEX expense_categories_parent_idx ON expense_categories (tenant_id, parent_id)
WHERE
    parent_id IS NOT NULL;

CREATE INDEX payment_categories_parent_idx ON payment_categories (tenant_id, parent_id)
WHERE
    parent_id IS NOT NULL;

