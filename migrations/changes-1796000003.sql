-- +migrate Up
-- Reverse the legacy positive contribution of negative withdrawals.
WITH corrections AS (
    SELECT tenant_id, origin_account_id AS account_id, SUM(amount) * 2 AS delta
    FROM public.transactions
    WHERE transaction_type = 'WITHDRAWAL'
      AND amount < 0
      AND origin_account_id IS NOT NULL
      AND destination_account_id IS DISTINCT FROM origin_account_id
    GROUP BY tenant_id, origin_account_id
)
UPDATE public.money_accounts account
SET balance = account.balance + corrections.delta
FROM corrections
WHERE account.tenant_id = corrections.tenant_id AND account.id = corrections.account_id;

-- +migrate Down
WITH corrections AS (
    SELECT tenant_id, origin_account_id AS account_id, SUM(amount) * 2 AS delta
    FROM public.transactions
    WHERE transaction_type = 'WITHDRAWAL'
      AND amount < 0
      AND origin_account_id IS NOT NULL
      AND destination_account_id IS DISTINCT FROM origin_account_id
    GROUP BY tenant_id, origin_account_id
)
UPDATE public.money_accounts account
SET balance = account.balance - corrections.delta
FROM corrections
WHERE account.tenant_id = corrections.tenant_id AND account.id = corrections.account_id;
