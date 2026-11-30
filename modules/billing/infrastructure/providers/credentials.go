package providers

import (
	"context"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
)

// credentialsFor returns the credentials an operation on t uses, binding t first when it is a new payment.
//
// A transaction without a binding and without an id is being opened: it takes the company's current
// credentials and is bound to them. Any other transaction — a repeated create, a cancel, a refund, a status
// check — is served by the account it is bound to (billing.CredentialsResolver.ForTransaction), never by a
// newer account of the company.
func credentialsFor(ctx context.Context, r *billing.CredentialsResolver, t billing.Transaction) (billing.MerchantCredentials, billing.Transaction, error) {
	if t.Merchant().IsZero() && billing.DetailsAccount(t) == "" {
		creds, err := r.ForNew(ctx, t.TenantID(), t.Gateway())
		if err != nil {
			return billing.MerchantCredentials{}, nil, err
		}
		return creds, t.SetMerchant(creds.Binding), nil
	}
	creds, err := r.ForTransaction(ctx, t)
	if err != nil {
		return billing.MerchantCredentials{}, nil, err
	}
	return creds, t, nil
}
