package providers

import (
	"context"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
)

// credentialsForCreate returns the credentials a Create uses, binding t when it is a new payment.
//
// A payment not yet stored (no id) and not yet bound is new: it takes the company's current credentials and
// is bound to them, whatever merchant fields its details carry. Any other — a stored payment, or one bound by
// an earlier attempt — is an existing payment (credentialsForExisting).
func credentialsForCreate(ctx context.Context, r *billing.CredentialsResolver, t billing.Transaction) (billing.MerchantCredentials, billing.Transaction, error) {
	if t.ID() == uuid.Nil && t.Merchant().IsZero() {
		creds, err := r.ForNew(ctx, t.TenantID(), t.Gateway())
		if err != nil {
			return billing.MerchantCredentials{}, nil, err
		}
		return creds, t.SetMerchant(creds.Binding), nil
	}
	creds, err := credentialsForExisting(ctx, r, t)
	return creds, t, err
}

// credentialsForExisting returns the credentials of the account an existing payment belongs to — a retry,
// a refund, a status check — never the company's current one as such
// (billing.CredentialsResolver.ForTransaction). A stored payment with neither a binding nor an account in
// its details has no provable account and is refused (billing.ErrMerchantMismatch).
func credentialsForExisting(ctx context.Context, r *billing.CredentialsResolver, t billing.Transaction) (billing.MerchantCredentials, error) {
	return r.ForTransaction(ctx, t)
}
