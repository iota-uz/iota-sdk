// Package credentials holds the merchant credentials sources of the billing module: the per-company source
// over the secrets store (SecretsSource, OpenBao KV v2 in production) and the single-account source of the
// process environment (EnvSource), which is the default only for an application that registers no
// per-company source.
package credentials

import (
	"context"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
)

// None is a source in which no company has credentials: billing's default when the application configures
// none.
func None() billing.CredentialsSource { return noneSource{} }

type noneSource struct{}

func (noneSource) Current(context.Context, uuid.UUID, billing.Gateway) (billing.MerchantCredentials, error) {
	return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
}

func (noneSource) Version(context.Context, uuid.UUID, billing.Gateway, string, int) (billing.MerchantCredentials, error) {
	return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
}

// EnvConnectionID is the connection id of the environment's account.
const EnvConnectionID = "env"

// EnvSource serves the one merchant account of paymentsconfig (PAYMENTS_* variables) to every company, as
// version 1 of connection EnvConnectionID. Billing uses it only when the application opts into the
// single-account mode (billing.WithEnvCredentials); it is never a fallback of a per-company source.
type EnvSource struct {
	cfg paymentsconfig.Config
}

// NewEnvSource serves cfg's credentials. A nil cfg serves none.
func NewEnvSource(cfg *paymentsconfig.Config) *EnvSource {
	s := &EnvSource{}
	if cfg != nil {
		s.cfg = *cfg
	}
	return s
}

var _ billing.CredentialsSource = (*EnvSource)(nil)

// Current is the environment's account for gateway, ErrCredentialsNotConfigured when it is not configured.
func (s *EnvSource) Current(_ context.Context, tenantID uuid.UUID, gateway billing.Gateway) (billing.MerchantCredentials, error) {
	c := billing.MerchantCredentials{TenantID: tenantID, Gateway: gateway}
	switch gateway {
	case billing.Payme:
		if !s.cfg.Payme.IsConfigured() {
			return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
		}
		c.Payme = &billing.PaymeCredentials{MerchantID: s.cfg.Payme.MerchantID, SecretKey: s.cfg.Payme.SecretKey}
	case billing.Click:
		if !s.cfg.Click.IsConfigured() {
			return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
		}
		c.Click = &billing.ClickCredentials{
			ServiceID:      s.cfg.Click.ServiceID,
			MerchantID:     s.cfg.Click.MerchantID,
			MerchantUserID: s.cfg.Click.MerchantUserID,
			SecretKey:      s.cfg.Click.SecretKey,
		}
	case billing.Octo:
		if !s.cfg.Octo.IsConfigured() {
			return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
		}
		c.Octo = &billing.OctoCredentials{ShopID: s.cfg.Octo.ShopID, Secret: s.cfg.Octo.Secret, SecretHash: s.cfg.Octo.SecretHash}
	case billing.Stripe, billing.Cash, billing.Transfer, billing.Integrator, billing.Uzum:
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	default:
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	c.Binding = billing.MerchantBinding{ConnectionID: EnvConnectionID, Version: 1, Account: billing.AccountOf(c)}
	return c, nil
}

// Version answers version 1 (or 0, the latest) of connection EnvConnectionID; anything else does not exist.
func (s *EnvSource) Version(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, connectionID string, version int) (billing.MerchantCredentials, error) {
	if connectionID != EnvConnectionID || (version != 0 && version != 1) {
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	return s.Current(ctx, tenantID, gateway)
}

var _ billing.ConnectionLister = (*EnvSource)(nil)

// Connections answers billing.ErrConnectionsNotListed: the environment's account belongs to no company in
// particular.
func (s *EnvSource) Connections(context.Context, billing.Gateway) ([]billing.MerchantCredentials, error) {
	return nil, billing.ErrConnectionsNotListed
}
