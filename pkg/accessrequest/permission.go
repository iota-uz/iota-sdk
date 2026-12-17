package accessrequest

import (
	"context"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
)

// Permitter is the part of a user that answers permission checks.
type Permitter interface {
	Can(permission.Permission) bool
}

// ForPermission is the SDK's Target for an operation guarded by perm: its
// Action is the permission name.
func ForPermission(perm permission.Permission) Target {
	if perm == nil {
		return Target{}
	}
	return Target{Action: perm.Name()}
}

// Candidates returns the Targets any one of which would let u perform an
// operation guarded by perms, in order, and nil when u may perform it.
// Without anyOf that is the first permission u lacks; with anyOf, when u
// holds none of perms, it is every one of them. A nil u lacks every
// permission.
func Candidates(u Permitter, perms []permission.Permission, anyOf bool) []Target {
	var candidates []Target
	for _, perm := range perms {
		if perm == nil {
			continue
		}
		held := u != nil && u.Can(perm)
		if anyOf && held {
			return nil
		}
		if !anyOf && !held {
			return []Target{ForPermission(perm)}
		}
		if anyOf {
			candidates = append(candidates, ForPermission(perm))
		}
	}
	return candidates
}

// Missing returns the first of Candidates, and false when u may perform the
// operation. It does not ask the host which alternative it offers; screens
// that show a request control use Choose.
func Missing(u Permitter, perms []permission.Permission, anyOf bool) (Target, bool) {
	candidates := Candidates(u, perms, anyOf)
	if len(candidates) == 0 {
		return Target{}, false
	}
	return candidates[0], true
}

// Choose returns the Target a request control offers among the candidates
// of one operation: the first whose State is Visible for the user of ctx,
// otherwise the first candidate. The sidebar, locked actions and the 403
// screen all apply this rule, so they offer the same alternative. The
// States are read with LookupMany and stay cached for the request; like
// Lookup, Choose asks the Handler for the user of ctx, so call it only once
// that user is resolved (components/accessrequest.Denied checks it). On a
// Handler error Choose returns the first candidate and the error.
func Choose(ctx context.Context, candidates []Target) (Target, error) {
	if len(candidates) == 0 {
		return Target{}, nil
	}
	if len(candidates) == 1 || !Enabled(ctx) {
		return candidates[0], nil
	}
	states, err := LookupMany(ctx, candidates)
	if err != nil {
		return candidates[0], err
	}
	target, _, _ := FirstVisible(candidates, states)
	return target, nil
}

// FirstVisible returns the first of candidates whose State (states, in the
// same order) is Visible, and the first candidate with false when none is.
func FirstVisible(candidates []Target, states []State) (Target, State, bool) {
	for i, target := range candidates {
		if i < len(states) && states[i].Visible() {
			return target, states[i], true
		}
	}
	if len(candidates) == 0 {
		return Target{}, State{}, false
	}
	return candidates[0], State{}, false
}
