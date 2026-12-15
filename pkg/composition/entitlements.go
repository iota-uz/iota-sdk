package composition

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/entitlements"
	"github.com/iota-uz/iota-sdk/pkg/health"
)

type FeatureKey = entitlements.FeatureKey
type BuildProfile = entitlements.BuildProfile

// EntitlementPolicy is the intersection of an optional compiled build profile
// and an optional verified deployment license. The zero value allows all features.
type EntitlementPolicy struct {
	profile *BuildProfile
	license *entitlements.VerifiedLicense
}

func NewEntitlementPolicy(profile *BuildProfile, license *entitlements.VerifiedLicense) EntitlementPolicy {
	return EntitlementPolicy{profile: profile, license: license}
}

func (p EntitlementPolicy) Validate() error {
	if p.profile != nil && p.profile.Name() == "" {
		return fmt.Errorf("composition: invalid build profile")
	}
	if p.license != nil {
		return p.license.ValidateAt(time.Now())
	}
	return nil
}

func (p EntitlementPolicy) status(key FeatureKey) health.Status {
	if p.profile != nil {
		if allowed, _ := p.profile.Lookup(key); !allowed {
			return health.StatusDisabledByBuild
		}
	}
	if p.license != nil && !p.license.Allows(key) {
		return health.StatusDisabledByLicense
	}
	return health.StatusHealthy
}

// WithEntitlementPolicy supplies deployment entitlements independently of
// configuration sources and runtime settings.
func WithEntitlementPolicy(policy EntitlementPolicy) BuildContextOption {
	return func(ctx *BuildContext) {
		ctx.entitlements = policy
	}
}

// FeatureSurface registers a feature's routes, UI, GraphQL and workers.
type FeatureSurface func(*Builder) error

// ForFeature registers a surface only when both build and license permit it.
// Use a compile-time guard around the call to remove references from the binary.
func ForFeature(builder *Builder, key FeatureKey, register FeatureSurface) error {
	if !key.Valid() {
		return fmt.Errorf("composition: invalid feature key %q", key)
	}
	if register == nil {
		return fmt.Errorf("composition: missing registration for feature %q", key)
	}
	if builder.context.features != nil {
		builder.context.features[key] = struct{}{}
	}
	if builder.context.entitlements.status(key) != health.StatusHealthy {
		return nil
	}
	return register(builder)
}

func (c *BuildContext) publishEntitlements() {
	policy := c.entitlements
	if policy.profile == nil && policy.license == nil && len(c.features) == 0 {
		return
	}
	name := "unrestricted"
	if policy.profile != nil {
		name = policy.profile.Name()
		for _, key := range policy.profile.Features() {
			c.features[key] = struct{}{}
		}
	}
	registry := c.CapabilityRegistry()
	registry.Register(health.CapabilityProbeFunc(func(context.Context) health.Capability {
		return health.Capability{
			Key: "entitlement.profile", Name: "Build profile", Enabled: true, Status: health.StatusHealthy, Source: name,
		}
	}))
	for _, key := range slices.Sorted(maps.Keys(c.features)) {
		status := policy.status(key)
		registry.Register(health.CapabilityProbeFunc(func(context.Context) health.Capability {
			return health.Capability{
				Key: "entitlement.feature." + string(key), Name: string(key),
				Enabled: status == health.StatusHealthy, Status: status, Source: name,
			}
		}))
	}
}
