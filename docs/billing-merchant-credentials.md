# Billing merchant credentials

Payme, Click and Octo credentials belong to a company, not to the process. The billing module reads them at
run time through `billing.CredentialsSource` and records on every payment which merchant account it was opened
under.

## Sources

| Source | Use |
| --- | --- |
| `credentials.NewSecretsSource(reader, locator)` | Production: one KV v2 secret per company connection (OpenBao via `pkg/automation/secrets/openbao`, read role only). |
| `credentials.NewMemorySource()` | Tests and test providers: versioned in-process connections. |
| `credentials.NewEnvSource(paymentsCfg)` | Opt-in single-account mode (`billing.NewComponent(billing.WithEnvCredentials())`): the one `PAYMENTS_*` account for every company. |

By default no company has Payme, Click or Octo credentials (`billing.ErrCredentialsNotConfigured`): the
`PAYMENTS_*` merchant ids and keys are not read unless the application opts into the single-account mode.
**Upgrading a single-merchant deployment:** pass `billing.WithEnvCredentials()` to `billing.NewComponent`.

An application with per-company credentials provides its own source in a component:

```go
composition.Provide[billing.CredentialsSource](builder, func(c *composition.Container) (billing.CredentialsSource, error) {
    bao, err := composition.Resolve[*openbao.Client](c) // a client with a read-only role
    if err != nil {
        return nil, err
    }
    // DefaultLocatorFor lists every company's connection, so a Payme statement recognises a connection
    // before its first payment; DatabaseTenants lists the tenants table.
    return credentials.NewSecretsSource(bao.Reader(), credentials.DefaultLocatorFor("prod/", credentials.DatabaseTenants())), nil
})
```

With a per-company source, `PAYMENTS_*` merchant ids and keys are never read for a payment or a callback. The
provider and callback URLs (`PAYMENTS_PAYME_URL`, `PAYMENTS_CLICK_URL`, `PAYMENTS_OCTO_NOTIFYURL`,
`PAYMENTS_PAYME_USER`) stay environment settings.

`credentials.DefaultLocatorFor(prefix, tenants)` keeps one connection per company and gateway at
`<prefix>tenants/<tenant>/billing/<gateway>` and lists them (`credentials.ConnectionEnumerator`).
`credentials.DefaultLocator(prefix)` uses the same paths but cannot list companies, so a Payme statement
recognises a company only once it has a payment. Implement `credentials.ConnectionLocator` for other layouts or for
several connections per company; a connection id is stored on the payments opened with it and must keep naming
that connection while they can be retried or called back.

Secret keys per gateway:

| Gateway | Keys |
| --- | --- |
| Payme | `merchant_id`, `secret_key` |
| Click | `service_id`, `merchant_id`, `secret_key`, `merchant_user_id` (optional, for reversals) |
| Octo | `shop_id`, `secret`, `secret_hash` |

A version is read whole. A rotation — a new key or another account — writes the next version.

## Binding and rotation

A new payment takes the company's current connection and is bound to it: `billing_transactions` stores
`merchant_connection_id`, `merchant_credentials_version` and `merchant_account` (the Payme merchant id, Click
service id or Octo shop id). The binding is written once.

Every later operation on the payment — a repeated create, a cancel, a refund, a status check, an incoming
callback — uses `billing.CredentialsResolver.ForTransaction`:

- if the connection's latest version still names the payment's account, the latest version is used: the
  gateway signs with the account's current key, so a rotated-out key is refused for in-flight payments too;
- if the connection moved to another account, the payment stays with its own: the newest version that still
  names it, down to the bound version;
- if no such version is left (pruned), the payment is refused (`billing.ErrMerchantMismatch`); it is never
  moved to the new account, another company's account or the environment's.

Keep the versions of an account the company left until its last payment can no longer be called back or
refunded.

An Octo prepare is a remote operation keyed by `shop_transaction_id` (`billing.ProviderOperation`). With a
repository that is a `billing.OperationStore` (the SDK's is), `BillingService.Create` *claims* the operation
before calling Octo. The bound payment is stored and committed on a transaction of its own, even when `Create`
runs inside the caller's transaction. The claim records `provider_operation`, which is unique per company and
gateway and is kept after the result is saved, plus a lease with a token (`services.OperationLease`, one
minute).

- Without a durable claim — a repository that is not an `OperationStore`, or a service built without
  `services.WithCredentials` — an Octo payment is refused with `billing.ErrOperationStoreRequired` before Octo
  is called. The Octo call is bounded by the lease, and a result whose lease another attempt took over is not
  saved.
- If Octo's answer is lost (a failed save, a caller transaction rolled back), the claimed payment and its
  binding stay. A retry with the same `shop_transaction_id` resumes the payment under the shop it was bound to,
  even if the company changed shops meanwhile. A retry with another amount or currency is refused
  (`billing.ErrOperationMismatch`).
- A retry of an operation whose result is saved returns the stored payment and calls nothing.
- While an attempt holds the lease, another attempt gets `billing.ErrOperationInProgress`. A failure `Create`
  sees itself releases the lease at once, but only its own: a release by an attempt whose lease expired leaves
  the next attempt's lease intact.
- Octo's result is saved under a row lock (`SettleProviderResult`). It never overwrites an answer a
  notification recorded while the call was in flight.
- If the prepare's result was lost, a matching Octo notification can recover the payment. Its signature must
  verify with the bound shop's hash. It is accepted only when Octo itself, asked with that shop's credentials
  (`billing.StatusChecker`), reports the notification's uuid for the payment's `shop_transaction_id`, because
  the signature does not cover `shop_transaction_id`.

Click needs none of this: building a Click invoice calls nothing remote, so there is no lost result. A Click
invoice is bound when it is created. Creating it again with the same `merchant_trans_id` while the company's
invoice is unpaid resumes that invoice under its binding, not the company's current service. If the customer is
already paying, the result is `ErrOperationInProgress`; another amount gives `ErrOperationMismatch`.

Payments created before bindings existed are served only while the company's current account is the one their
details name.

## Incoming requests

The Payme, Click and Octo controllers first find the transaction a request names, then verify the request with
that transaction's credentials. When several companies' transactions match (the same Payme account value or Click
`merchant_trans_id`), only the one whose account signed the request is processed; a Payme statement lists only the
payments of the connection whose key asked for it. The key is checked before the period is read, against the
companies' connections. Two lists feed this check:

- the source's list of current connections (`billing.ConnectionLister`). `MemorySource` provides it, and so
  does `SecretsSource` when its locator implements `credentials.ConnectionEnumerator`. This list recognises
  a connection before it has any payment.
- the connections and accounts payments are recorded under (`billing.MerchantDirectory`). The
  `billing_merchant_accounts` table holds one row per company, connection and account; it is maintained on
  insert and backfilled from older payments.

Statement rows are matched by company, connection and account. An empty period answers an empty statement to
the right key and a refusal to any other. A deployment that offers neither list refuses every statement. Checking a key costs one credentials read per
connection, and a process runs at most 30 such checks a minute; past that, a statement gets a system error and
Payme retries. A key that authenticated a statement in the last ten minutes is re-checked only against the
connections it matched, with their current credentials, and outside that budget. So invalid keys cannot starve a
cashbox that reconciles, and a rotated-out key stops working at once.
Implement `ConnectionEnumerator` on your locator so that new connections can reconcile. An unreadable store answers a
system error, never a fallback.

Payme account keys are matched as data: JSON paths reach SQL as bound `text[]` parameters. Octo calls are logged
without request bodies, which carry the shop secret.
