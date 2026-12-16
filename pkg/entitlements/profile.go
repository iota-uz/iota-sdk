// Package entitlements defines build profiles and verifies deployment licenses.
package entitlements

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
)

type FeatureKey string

var identifier = regexp.MustCompile(`^[a-z][a-z0-9]*([._-][a-z0-9]+)*$`)

func (key FeatureKey) Valid() bool {
	return identifier.MatchString(string(key))
}

// BuildProfile is a sealed feature allowlist. An absent key is disabled.
type BuildProfile struct {
	name     string
	features map[FeatureKey]bool
}

func NewBuildProfile(name string, features map[FeatureKey]bool) (*BuildProfile, error) {
	if !identifier.MatchString(name) {
		return nil, fmt.Errorf("entitlements: invalid build profile name %q", name)
	}
	for key := range features {
		if !key.Valid() {
			return nil, fmt.Errorf("entitlements: invalid feature key %q", key)
		}
	}
	return &BuildProfile{name: name, features: maps.Clone(features)}, nil
}

// ReadBuildProfile reads the release profile shared by the Go and Solid generators.
func ReadBuildProfile(r io.Reader) (*BuildProfile, error) {
	var input struct {
		Name     string              `json:"name"`
		Features map[FeatureKey]bool `json:"features"`
	}
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("entitlements: parse build profile: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return nil, fmt.Errorf("entitlements: unexpected data after build profile")
	}
	if input.Features == nil {
		return nil, fmt.Errorf("entitlements: build profile requires a features object")
	}
	return NewBuildProfile(input.Name, input.Features)
}

func (p *BuildProfile) Name() string {
	return p.name
}

// Features returns the complete declared catalog, including disabled entries.
func (p *BuildProfile) Features() []FeatureKey {
	return slices.Sorted(maps.Keys(p.features))
}

// Lookup returns the enabled state and whether the key is declared.
func (p *BuildProfile) Lookup(key FeatureKey) (bool, bool) {
	enabled, declared := p.features[key]
	return enabled, declared
}
