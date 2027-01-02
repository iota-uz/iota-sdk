package runtimesettings

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
)

var (
	settingKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(\.[a-z0-9][a-z0-9_-]*)+$`)
	groupKeyPattern   = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
)

const maxSettingKeyLen = 128

// Registry holds the code-registered allow-list of runtime setting definitions.
// Duplicate keys and invalid schemas fail fast at registration/boot time.
type Registry struct {
	mu          sync.RWMutex
	definitions map[string]Definition
	groups      map[string]Group
}

// NewRegistry returns an empty runtime settings registry.
func NewRegistry() *Registry {
	return &Registry{
		definitions: make(map[string]Definition),
		groups:      make(map[string]Group),
	}
}

// Register validates and adds one or more setting definitions atomically.
// If any definition is invalid or duplicates an existing key (or another key in
// the same call), no definitions from the call are added and an error is returned.
func (r *Registry) Register(defs ...Definition) error {
	if len(defs) == 0 {
		return nil
	}

	staged := make([]Definition, 0, len(defs))
	seenInBatch := make(map[string]struct{}, len(defs))

	for _, raw := range defs {
		def, err := normalizeAndValidateDefinition(raw)
		if err != nil {
			return err
		}
		if _, dup := seenInBatch[def.Key]; dup {
			return fmt.Errorf("%w: %q", ErrDuplicateKey, def.Key)
		}
		seenInBatch[def.Key] = struct{}{}
		staged = append(staged, def)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	for _, def := range staged {
		if _, dup := r.definitions[def.Key]; dup {
			return fmt.Errorf("%w: %q", ErrDuplicateKey, def.Key)
		}
	}

	for _, def := range staged {
		r.definitions[def.Key] = def
		existingGroup, ok := r.groups[def.Group.Key]
		if !ok {
			r.groups[def.Group.Key] = def.Group
		} else {
			if existingGroup.LabelKey == "" && def.Group.LabelKey != "" {
				existingGroup.LabelKey = def.Group.LabelKey
			}
			if def.Group.Order != 0 && (existingGroup.Order == 0 || def.Group.Order < existingGroup.Order) {
				existingGroup.Order = def.Group.Order
			}
			r.groups[def.Group.Key] = existingGroup
		}
	}

	return nil
}

// Get looks up a registered definition by exact key.
func (r *Registry) Get(key string) (Definition, bool) {
	if r == nil {
		return Definition{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	def, ok := r.definitions[key]
	if !ok {
		return Definition{}, false
	}
	cloned := cloneDefinition(def)
	if g, ok := r.groups[cloned.Group.Key]; ok {
		cloned.Group = g
	}
	return cloned, true
}

// Definitions returns all registered definitions in deterministic order:
// Group.Order, Group.Key, Definition.Order, Definition.Key.
func (r *Registry) Definitions() []Definition {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Definition, 0, len(r.definitions))
	for _, def := range r.definitions {
		cloned := cloneDefinition(def)
		if g, ok := r.groups[cloned.Group.Key]; ok {
			cloned.Group = g
		}
		out = append(out, cloned)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Group.Order != out[j].Group.Order {
			return out[i].Group.Order < out[j].Group.Order
		}
		if out[i].Group.Key != out[j].Group.Key {
			return out[i].Group.Key < out[j].Group.Key
		}
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Key < out[j].Key
	})

	return out
}

// Groups returns all registered groups sorted by Order then Key.
func (r *Registry) Groups() []Group {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Group, 0, len(r.groups))
	for _, g := range r.groups {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Order != out[j].Order {
			return out[i].Order < out[j].Order
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func normalizeAndValidateDefinition(def Definition) (Definition, error) {
	def.Key = strings.TrimSpace(def.Key)
	def.Group.Key = strings.TrimSpace(def.Group.Key)
	def.Group.LabelKey = strings.TrimSpace(def.Group.LabelKey)
	def.LabelKey = strings.TrimSpace(def.LabelKey)
	def.DescriptionKey = strings.TrimSpace(def.DescriptionKey)
	def.Unit = strings.TrimSpace(def.Unit)

	if def.Key == "" || len(def.Key) > maxSettingKeyLen || !settingKeyPattern.MatchString(def.Key) {
		return Definition{}, fmt.Errorf("%w: invalid key %q (must be namespaced lowercase like \"module.setting_name\")", ErrInvalidDefinition, def.Key)
	}
	if def.Group.Key == "" || !groupKeyPattern.MatchString(def.Group.Key) {
		return Definition{}, fmt.Errorf("%w: invalid group key %q for setting %q", ErrInvalidDefinition, def.Group.Key, def.Key)
	}
	if def.LabelKey == "" {
		return Definition{}, fmt.Errorf("%w: label key is required for setting %q", ErrInvalidDefinition, def.Key)
	}
	if !def.Type.Valid() {
		return Definition{}, fmt.Errorf("%w: invalid type %q for setting %q", ErrInvalidDefinition, def.Type, def.Key)
	}

	if def.Type == TypeEnum {
		if len(def.Options) == 0 {
			return Definition{}, fmt.Errorf("%w: enum setting %q must define at least one option", ErrInvalidDefinition, def.Key)
		}
		seenOpts := make(map[string]struct{}, len(def.Options))
		cleanOpts := make([]EnumOption, len(def.Options))
		for i, opt := range def.Options {
			opt.Value = strings.TrimSpace(opt.Value)
			opt.LabelKey = strings.TrimSpace(opt.LabelKey)
			if opt.Value == "" {
				return Definition{}, fmt.Errorf("%w: enum setting %q has an option with an empty value", ErrInvalidDefinition, def.Key)
			}
			if containsNUL(opt.Value) {
				return Definition{}, fmt.Errorf("%w: enum setting %q option cannot contain NUL characters", ErrInvalidDefinition, def.Key)
			}
			if _, dup := seenOpts[opt.Value]; dup {
				return Definition{}, fmt.Errorf("%w: enum setting %q has duplicate option %q", ErrInvalidDefinition, def.Key, opt.Value)
			}
			seenOpts[opt.Value] = struct{}{}
			cleanOpts[i] = opt
		}
		def.Options = cleanOpts
	} else if len(def.Options) > 0 {
		return Definition{}, fmt.Errorf("%w: non-enum setting %q must not declare Options", ErrInvalidDefinition, def.Key)
	}

	canonicalDefault, err := NormalizeValue(def, def.Default)
	if err != nil {
		return Definition{}, fmt.Errorf("%w: invalid default for setting %q: %v", ErrInvalidDefinition, def.Key, err)
	}
	def.Default = canonicalDefault

	if def.Validate != nil {
		if err := def.Validate(def.Default); err != nil {
			return Definition{}, fmt.Errorf("%w: default value for setting %q failed Validate: %v", ErrInvalidDefinition, def.Key, err)
		}
	}

	return cloneDefinition(def), nil
}

func cloneDefinition(def Definition) Definition {
	if def.Options != nil {
		def.Options = append([]EnumOption(nil), def.Options...)
	}
	return def
}
