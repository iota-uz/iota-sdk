# Billing merchant credentials

Payme, Click and Octo credentials belong to a company, not to the process. The billing module reads them at
run time through `billing.CredentialsSource` and records on every payment which merchant account it was opened
under.

## Sources

| Source | Use |
| --- | --- |
| `credentials.NewSecretsSource(reader, locator)` | Production: one KV v2 secret per company connection (OpenBao via `pkg/automation/secrets/openbao`, read role only). |
| `credentials.NewMemorySource()` | Tests and test providers: versioned in-process connections. |
| `credentials.NewEnvSource(paymentsCfg)` | The default when the application registers no source: the single `PAYMENTS_*` account for every company. |

An application replaces the default by providing its own source in a component:

```go
composition.Provide[billing.CredentialsSource](builder, func(c *composition.Container) (billing.CredentialsSource, error) {
    bao, err := composition.Resolve[*openbao.Client](c) // a client with a read-only role
    if err != nil {
        return nil, err
    }
    return credentials.NewSecretsSource(bao.Reader(), credentials.DefaultLocator("prod/")), nil
})
```

Once a source is provided, `PAYMENTS_*` merchant ids and keys are never read for a payment or a callback. The
provider and callback URLs (`PAYMENTS_PAYME_URL`, `PAYMENTS_CLICK_URL`, `PAYMENTS_OCTO_NOTIFYURL`,
`PAYMENTS_PAYME_USER`) stay environment settings.

`credentials.DefaultLocator(prefix)` keeps one connection per company and gateway at
`<prefix>tenants/<tenant>/billing/<gateway>`. Implement `credentials.ConnectionLocator` for other layouts or for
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

Payments created before bindings existed are served only while the company's current account is the one their
details name.

## Incoming requests

The Payme, Click and Octo controllers first find the transaction a request names, then verify the request with
that transaction's credentials. When several companies' transactions match (the same Payme account value or Click
`merchant_trans_id`), only the one whose account signed the request is processed; a Payme statement lists only the
payments of the cashbox whose key asked for it. An unreadable store answers a system error, never a fallback.
