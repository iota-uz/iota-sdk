package credentials

import (
	"context"
	"errors"
	"sync"

	"github.com/google/uuid"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
)

// MemorySource is a versioned in-process billing.CredentialsSource: each Put writes the next version of a
// company's connection and makes it current. It serves tests and test providers; it keeps every version
// until Forget.
type MemorySource struct {
	mu      sync.RWMutex
	current map[memoryKey]string
	conns   map[memoryConnKey][]billing.MerchantCredentials
}

type memoryKey struct {
	tenantID uuid.UUID
	gateway  billing.Gateway
}

type memoryConnKey struct {
	memoryKey
	connectionID string
}

// NewMemorySource is empty: every company is unconfigured.
func NewMemorySource() *MemorySource {
	return &MemorySource{
		current: map[memoryKey]string{},
		conns:   map[memoryConnKey][]billing.MerchantCredentials{},
	}
}

var _ billing.CredentialsSource = (*MemorySource)(nil)

// Put writes creds (one of Payme, Click, Octo set) as the next version of the company's connection
// connectionID to gateway, makes that connection current, and returns the stored version.
func (s *MemorySource) Put(tenantID uuid.UUID, gateway billing.Gateway, connectionID string, creds billing.MerchantCredentials) (billing.MerchantCredentials, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := memoryConnKey{memoryKey{tenantID, gateway}, connectionID}
	creds.TenantID = tenantID
	creds.Gateway = gateway
	creds.Binding = billing.MerchantBinding{
		ConnectionID: connectionID,
		Version:      len(s.conns[key]) + 1,
		Account:      billing.AccountOf(creds),
	}
	if err := creds.Validate(); err != nil {
		return billing.MerchantCredentials{}, err
	}
	s.conns[key] = append(s.conns[key], clone(creds))
	s.current[key.memoryKey] = connectionID
	return clone(creds), nil
}

// Forget removes version of a connection (a pruned KV v2 version); later reads of it are not configured.
func (s *MemorySource) Forget(tenantID uuid.UUID, gateway billing.Gateway, connectionID string, version int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := memoryConnKey{memoryKey{tenantID, gateway}, connectionID}
	if version >= 1 && version <= len(s.conns[key]) {
		s.conns[key][version-1] = billing.MerchantCredentials{}
	}
}

// Current is the latest version of the company's current connection.
func (s *MemorySource) Current(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway) (billing.MerchantCredentials, error) {
	s.mu.RLock()
	connectionID, ok := s.current[memoryKey{tenantID, gateway}]
	s.mu.RUnlock()
	if !ok {
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	return s.Version(ctx, tenantID, gateway, connectionID, 0)
}

// Version is version (0: the latest) of the company's connection connectionID.
func (s *MemorySource) Version(_ context.Context, tenantID uuid.UUID, gateway billing.Gateway, connectionID string, version int) (billing.MerchantCredentials, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	versions := s.conns[memoryConnKey{memoryKey{tenantID, gateway}, connectionID}]
	if version == 0 {
		version = len(versions)
	}
	if version < 1 || version > len(versions) || versions[version-1].Binding.Version == 0 {
		return billing.MerchantCredentials{}, billing.ErrCredentialsNotConfigured
	}
	return clone(versions[version-1]), nil
}

// clone copies the gateway payloads, so neither a caller's later change nor a change to what it was given
// rewrites a stored version.
func clone(c billing.MerchantCredentials) billing.MerchantCredentials {
	if c.Payme != nil {
		p := *c.Payme
		c.Payme = &p
	}
	if c.Click != nil {
		k := *c.Click
		c.Click = &k
	}
	if c.Octo != nil {
		o := *c.Octo
		c.Octo = &o
	}
	return c
}

var _ billing.ConnectionLister = (*MemorySource)(nil)

// Connections is the latest version of every company's current connection to gateway.
func (s *MemorySource) Connections(ctx context.Context, gateway billing.Gateway) ([]billing.MerchantCredentials, error) {
	s.mu.RLock()
	keys := make([]memoryKey, 0, len(s.current))
	for key := range s.current {
		if key.gateway == gateway {
			keys = append(keys, key)
		}
	}
	s.mu.RUnlock()
	out := make([]billing.MerchantCredentials, 0, len(keys))
	for _, key := range keys {
		c, err := s.Current(ctx, key.tenantID, gateway)
		if errors.Is(err, billing.ErrCredentialsNotConfigured) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
