package composables

import (
	"context"
	"slices"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/rbac"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

var (
	ErrNoSessionFound error = serrors.NewUnauthenticated("no session found")
	ErrNoUserFound    error = serrors.NewUnauthenticated("no user found")
)

// UseUser returns the user from the context.
func UseUser(ctx context.Context) (user.User, error) {
	u, ok := ctx.Value(constants.UserKey).(user.User)
	if !ok || u == nil {
		return nil, ErrNoUserFound
	}
	return u, nil
}

// WithUser returns a new context with the user.
func WithUser(ctx context.Context, u user.User) context.Context {
	return context.WithValue(ctx, constants.UserKey, u)
}

func RoleNames(u user.User) []string {
	if u == nil {
		return nil
	}
	seen := make(map[string]struct{})
	names := make([]string, 0, len(u.Roles()))
	for _, role := range u.Roles() {
		name := role.Name()
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func EffectivePermissionNames(u user.User) []string {
	if u == nil {
		return nil
	}
	seen := make(map[string]struct{})
	names := make([]string, 0, len(u.Permissions()))
	appendPermission := func(name string) {
		if name == "" {
			return
		}
		if _, exists := seen[name]; exists {
			return
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	for _, perm := range user.EffectivePermissions(u) {
		appendPermission(perm.Name())
	}
	slices.Sort(names)
	return names
}

// MustUseUser returns the user from the context. If no user is found, it panics.
func MustUseUser(ctx context.Context) user.User {
	u, err := UseUser(ctx)
	if err != nil {
		panic(err)
	}
	return u
}

// WithSystemAccess marks ctx as trusted work that no person started: a scheduled
// job, a seed, a command-line tool. Permission checks pass in it while it carries
// no user; a user in the context is always checked. Never derive it from a request.
func WithSystemAccess(ctx context.Context) context.Context {
	return context.WithValue(ctx, constants.SystemAccessKey, true)
}

func hasSystemAccess(ctx context.Context) bool {
	granted, _ := ctx.Value(constants.SystemAccessKey).(bool)
	return granted
}

func checkUser(ctx context.Context, can func(u user.User) bool) error {
	u, err := UseUser(ctx)
	if err != nil {
		if hasSystemAccess(ctx) {
			return nil
		}
		return err
	}
	if !can(u) {
		return ErrForbidden
	}
	return nil
}

// CanUser checks that the user in ctx has perm. A context without a user gets
// ErrNoUserFound unless it is marked with WithSystemAccess.
func CanUser(ctx context.Context, perm permission.Permission) error {
	return checkUser(ctx, func(u user.User) bool { return u.Can(perm) })
}

// CanUserStrict is CanUser that also refuses WithSystemAccess: the action needs a person.
func CanUserStrict(ctx context.Context, perm permission.Permission) error {
	const op = "composables.CanUserStrict"

	u, err := UseUser(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}
	if !u.Can(perm) {
		return serrors.Wrap(op, ErrForbidden)
	}
	return nil
}

// CanUserAll is CanUser for every one of perms. Without perms any user passes.
func CanUserAll(ctx context.Context, perms ...rbac.Permission) error {
	return checkUser(ctx, func(u user.User) bool { return len(perms) == 0 || rbac.And(perms...).Can(u) })
}

// CanUserAny is CanUser for at least one of perms. Without perms any user passes.
func CanUserAny(ctx context.Context, perms ...rbac.Permission) error {
	return checkUser(ctx, func(u user.User) bool { return len(perms) == 0 || rbac.Or(perms...).Can(u) })
}

// UseSession returns the session from the context.
func UseSession(ctx context.Context) (session.Session, error) {
	sess, ok := ctx.Value(constants.SessionKey).(session.Session)
	if !ok {
		return nil, ErrNoSessionFound
	}
	return sess, nil
}

// WithSession returns a new context with the session.
func WithSession(ctx context.Context, sess session.Session) context.Context {
	return context.WithValue(ctx, constants.SessionKey, sess)
}
