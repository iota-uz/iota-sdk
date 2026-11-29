// Package accountmovement defines the ledger contribution of a transaction to an account.
package accountmovement

// WithdrawalSQL normalizes either stored sign to an outgoing movement.
const WithdrawalSQL = `CASE WHEN t.amount > 0 THEN -t.amount ELSE t.amount END`

// AmountSQL expects transactions aliased as t and the account ID as $1.
const AmountSQL = `CASE
	WHEN t.destination_account_id = $1 THEN
		CASE WHEN t.transaction_type = 'EXCHANGE' THEN COALESCE(t.destination_amount, t.amount) ELSE t.amount END
	WHEN t.origin_account_id = $1 THEN
		CASE WHEN t.transaction_type = 'WITHDRAWAL' THEN ` + WithdrawalSQL + ` ELSE -t.amount END
	ELSE 0
END`
