-- +migrate Up
CREATE TABLE public.finance_withdrawal_balance_corrections (
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    previous_balance bigint NOT NULL,
    corrected_balance bigint NOT NULL,
    PRIMARY KEY (tenant_id, account_id)
);

WITH affected AS (
    SELECT tenant_id, origin_account_id AS account_id, SUM(amount) * 2 AS delta
    FROM public.transactions
    WHERE transaction_type = 'WITHDRAWAL'
      AND amount < 0
      AND origin_account_id IS NOT NULL
      AND destination_account_id IS DISTINCT FROM origin_account_id
    GROUP BY tenant_id, origin_account_id
), legacy AS (
    SELECT affected.tenant_id, affected.account_id, affected.delta,
           SUM(CASE
               WHEN t.destination_account_id = affected.account_id THEN
                   CASE WHEN t.transaction_type = 'EXCHANGE' THEN COALESCE(t.destination_amount, t.amount) ELSE t.amount END
               ELSE -t.amount
           END) AS balance
    FROM affected
    JOIN public.transactions t ON t.tenant_id = affected.tenant_id
        AND (t.destination_account_id = affected.account_id OR t.origin_account_id = affected.account_id)
    GROUP BY affected.tenant_id, affected.account_id, affected.delta
), corrected AS (
    UPDATE public.money_accounts account
    SET balance = legacy.balance + legacy.delta
    FROM legacy
    WHERE account.tenant_id = legacy.tenant_id AND account.id = legacy.account_id
      AND account.balance = legacy.balance
    RETURNING account.tenant_id, account.id, legacy.balance AS previous_balance, account.balance AS corrected_balance
)
INSERT INTO public.finance_withdrawal_balance_corrections (tenant_id, account_id, previous_balance, corrected_balance)
SELECT tenant_id, id, previous_balance, corrected_balance FROM corrected;

-- +migrate Down
-- Restore only recorded balances that have not subsequently changed.
UPDATE public.money_accounts account
SET balance = correction.previous_balance
FROM public.finance_withdrawal_balance_corrections correction
WHERE account.tenant_id = correction.tenant_id AND account.id = correction.account_id
  AND account.balance = correction.corrected_balance;

DROP TABLE public.finance_withdrawal_balance_corrections;
