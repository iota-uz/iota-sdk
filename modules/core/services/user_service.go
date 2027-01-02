// Package services provides this package.
package services

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/phone"
	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/iota-uz/iota-sdk/pkg/twofactor"
)

var (
	ErrCurrentPasswordMismatch  = errors.New("current password does not match")
	ErrOnboardingSessionInvalid = errors.New("onboarding session is no longer valid")
)

type UserService struct {
	repo           user.Repository
	validator      user.Validator
	publisher      eventbus.EventBus
	sessionService *SessionService
	policy         *PrivilegeGrantPolicy
	historyWriter  history.Writer
}

func NewUserService(repo user.Repository, validator user.Validator, publisher eventbus.EventBus, sessionService *SessionService, policy *PrivilegeGrantPolicy, historyWriter history.Writer) *UserService {
	return &UserService{
		repo:           repo,
		validator:      validator,
		publisher:      publisher,
		sessionService: sessionService,
		policy:         policy,
		historyWriter:  historyWriter,
	}
}

func (s *UserService) GetByEmail(ctx context.Context, email string) (user.User, error) {
	return s.repo.GetByEmail(ctx, email)
}

func (s *UserService) Count(ctx context.Context, params *user.FindParams) (int64, error) {
	return s.repo.Count(ctx, params)
}

func (s *UserService) GetAll(ctx context.Context) ([]user.User, error) {
	return s.repo.GetAll(ctx)
}

// SessionUser looks up only the owner of the current session, including pending sign-ins.
func (s *UserService) SessionUser(ctx context.Context) (user.User, error) {
	sess, err := composables.UseSession(ctx)
	if err != nil {
		return nil, err
	}
	tenant, err := composables.UseTenantID(ctx)
	if err != nil || tenant != sess.TenantID() {
		return nil, composables.ErrForbidden
	}
	return s.repo.GetByID(ctx, sess.UserID())
}

func canReadIdentity(ctx context.Context) error {
	err := composables.CanUser(ctx, permissions.UserRead)
	if errors.Is(err, composables.ErrNoUserFound) {
		return nil
	}
	return err
}

// GetByID needs User.Read when ctx carries a user. Without one it stays allowed:
// this is how a verified session or token is resolved to the user it belongs to.
func (s *UserService) GetByID(ctx context.Context, id uint) (user.User, error) {
	if err := canReadIdentity(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, id)
}

// GetByIDs follows the rule of GetByID.
func (s *UserService) GetByIDs(ctx context.Context, ids []uint) ([]user.User, error) {
	if err := canReadIdentity(ctx); err != nil {
		return nil, err
	}
	return s.repo.GetByIDs(ctx, ids)
}

func (s *UserService) GetPaginated(ctx context.Context, params *user.FindParams) ([]user.User, error) {
	if err := composables.CanUser(ctx, permissions.UserRead); err != nil {
		return nil, err
	}
	return s.repo.GetPaginated(ctx, params)
}

func (s *UserService) GetPaginatedWithTotal(ctx context.Context, params *user.FindParams) ([]user.User, int64, error) {
	if err := composables.CanUser(ctx, permissions.UserRead); err != nil {
		return nil, 0, err
	}
	us, err := s.repo.GetPaginated(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.repo.Count(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	return us, total, nil
}

func (s *UserService) Create(ctx context.Context, data user.User) (user.User, error) {
	if err := composables.CanUser(ctx, permissions.UserCreate); err != nil {
		return nil, err
	}

	createdEvent := user.NewCreatedEvent(composables.WithoutTx(ctx), data)

	var createdUser user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		var err error
		data, err = s.policy.AuthorizeUserCreate(txCtx, data)
		if err != nil {
			return err
		}
		if err := s.validator.ValidateCreate(txCtx, data); err != nil {
			return err
		}
		createdUser, err = s.repo.Create(txCtx, data)
		if err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserCreated, Version: 1, Resource: UserResource, ID: userKey(createdUser.ID()),
			After: userSnapshot(createdUser),
		}); err != nil {
			return err
		}
		if err := recordUserAccess(txCtx, s.historyWriter, s.policy.groupName, nil, createdUser); err != nil {
			return err
		}
		return publishUserCreated(txCtx, createdUser)
	})
	if err != nil {
		return nil, err
	}
	createdEvent.Result = createdUser

	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(createdEvent) }); err != nil {
		return nil, err
	}
	if err := composables.AfterCommit(ctx, func() {
		for _, e := range data.Events() {
			s.publisher.Publish(e)
		}
	}); err != nil {
		return nil, err
	}

	return createdUser, nil
}

func (s *UserService) UpdateLastAction(ctx context.Context, id uint) error {
	return s.repo.UpdateLastAction(ctx, id)
}

func (s *UserService) ReserveTemporaryPasswordAttempt(ctx context.Context, id uint, passwordHash string) (bool, error) {
	return s.repo.ReserveTemporaryPasswordAttempt(ctx, id, passwordHash, user.MaxTemporaryPasswordAttempts)
}

// LockCredentials serializes credential changes for a user and returns the
// locked row. It must run inside a transaction.
func (s *UserService) LockCredentials(ctx context.Context, userID uint) (user.User, error) {
	if err := s.policy.LockUser(ctx, userID); err != nil {
		return nil, err
	}
	return s.repo.GetByID(ctx, userID)
}

func (s *UserService) ReleaseTemporaryPasswordAttempt(ctx context.Context, id uint) error {
	return s.repo.ReleaseTemporaryPasswordAttempt(ctx, id)
}

func (s *UserService) UpdateLastLogin(ctx context.Context, id uint) error {
	return s.repo.UpdateLastLogin(ctx, id)
}

func (s *UserService) Update(ctx context.Context, data user.User) (user.User, error) {
	if err := composables.CanUser(ctx, permissions.UserUpdate); err != nil {
		return nil, err
	}

	return s.performAdminUpdate(ctx, data)
}

func (s *UserService) performAdminUpdate(ctx context.Context, data user.User) (user.User, error) {
	var updated user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		canonical, err := s.policy.AuthorizeUserUpdate(txCtx, data)
		if err != nil {
			return err
		}
		updated, err = s.performUpdate(txCtx, canonical)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// GrantApprovedPermissions adds perms to the direct permissions of a user on
// the strength of an approval the host has recorded, for a host whose approvers
// decide requests without administering accounts themselves. It checks neither
// User.Update nor the grant ceiling: the caller must have checked, in the same
// transaction, that the current user may decide this grant, and must never pass
// permissions that administer accounts. Nothing else of the account changes.
//
// The locks, the history (permission_granted), and the events are those of
// Update. The user's own account, a system account, a blocked account and
// another tenant's are refused. Permissions already held directly are skipped.
func (s *UserService) GrantApprovedPermissions(ctx context.Context, userID uint, perms []permission.Permission) (user.User, error) {
	const op = serrors.Op("UserService.GrantApprovedPermissions")
	var updated user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		target, err := s.policy.lockGrantTarget(txCtx, userID)
		if err != nil {
			return err
		}
		updated = target
		next := target
		for _, p := range perms {
			if !slices.ContainsFunc(next.Permissions(), func(held permission.Permission) bool { return held.ID() == p.ID() }) {
				next = next.AddPermission(p)
			}
		}
		if len(next.Permissions()) == len(target.Permissions()) {
			return nil
		}
		updated, err = s.performUpdate(txCtx, next)
		return err
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	return updated, nil
}

// Both update paths use the contact from the row read under the user lock.
func preserveFactorContact(data, current user.User) user.User {
	if current.TwoFactorMethod() == twofactor.MethodSMS {
		return data.SetPhone(current.Phone())
	}
	if current.TwoFactorMethod() == twofactor.MethodEmail {
		return data.SetEmail(current.Email())
	}
	return data
}

func (s *UserService) UpdateSelf(ctx context.Context, data user.User) (user.User, error) {
	currentUser, err := composables.UseUser(ctx)
	if err != nil {
		return nil, err
	}

	if currentUser.ID() != data.ID() {
		return nil, composables.ErrForbidden
	}

	if !data.CanUpdate() {
		return nil, composables.ErrForbidden
	}

	var updated user.User
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		latest, err := s.policy.AuthorizeSelfUpdate(txCtx, data)
		if err != nil {
			return err
		}
		data = preserveFactorContact(data, latest)
		data = data.
			SetRoles(latest.Roles()).
			SetPermissions(latest.Permissions()).
			SetGroupIDs(latest.GroupIDs()).
			SetPasswordUnsafe(latest.Password())
		// A concurrent block/unblock is administrative state and must not be
		// reverted by a stale self-service form submission.
		if latest.IsBlocked() && !data.IsBlocked() {
			data = data.Block(latest.BlockReason(), latest.BlockedBy(), latest.BlockedByTenantID())
		} else if !latest.IsBlocked() && data.IsBlocked() {
			data = data.Unblock()
		}
		updated, err = s.performUpdate(txCtx, data)
		return err
	})
	return updated, err
}

func (s *UserService) ChangePassword(ctx context.Context, currentPassword, newPassword string) error {
	const op = serrors.Op("UserService.ChangePassword")

	currentUser, err := composables.UseUser(ctx)
	if err != nil {
		return serrors.Wrap(op, err)
	}

	var updated user.User
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.policy.LockUser(txCtx, currentUser.ID()); err != nil {
			return serrors.Wrap(op, err)
		}
		latest, err := s.repo.GetByID(txCtx, currentUser.ID())
		if err != nil {
			return serrors.Wrap(op, err)
		}
		if latest.TenantID() != currentUser.TenantID() || !latest.CheckPassword(currentPassword) {
			return serrors.Wrap(op, ErrCurrentPasswordMismatch)
		}
		updated, err = latest.SetPassword(newPassword)
		if err != nil {
			return serrors.Wrap(op, err)
		}
		if err := s.validator.ValidateUpdate(txCtx, updated); err != nil {
			return serrors.Wrap(op, err)
		}
		if err := s.repo.UpdatePassword(txCtx, updated.ID(), updated.Password(), updated.UpdatedAt()); err != nil {
			return serrors.Wrap(op, err)
		}
		_, err = s.sessionService.DeleteByUserID(txCtx, currentUser.ID())
		if err != nil {
			return serrors.Wrap(op, err)
		}
		return recordEvent(txCtx, s.historyWriter, UserPasswordChanged, businessevent.Subject{Resource: UserResource, ID: userKey(updated.ID())})
	})
	if err != nil {
		return serrors.Wrap(op, err)
	}

	updatedEvent := user.NewUpdatedEvent(composables.WithoutTx(ctx), updated)
	updatedEvent.Result = updated
	return composables.AfterCommit(ctx, func() {
		s.publisher.Publish(updatedEvent)
		for _, e := range updated.Events() {
			s.publisher.Publish(e)
		}
	})
}

// performUpdate executes the common update logic for both Update and UpdateSelf
func (s *UserService) performUpdate(ctx context.Context, data user.User) (user.User, error) {
	updatedEvent := user.NewUpdatedEvent(composables.WithoutTx(ctx), data)

	var updatedUser user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.validator.ValidateUpdate(txCtx, data); err != nil {
			return err
		}
		before, err := s.repo.GetByID(txCtx, data.ID())
		if err != nil {
			return err
		}
		if err := s.repo.Update(txCtx, data); err != nil {
			return err
		}
		updatedUser, err = s.repo.GetByID(txCtx, data.ID())
		if err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserUpdated, Version: 1, Resource: UserResource, ID: userKey(updatedUser.ID()),
			Before: userSnapshot(before), After: userSnapshot(updatedUser),
		}); err != nil {
			return err
		}
		if err := recordUserAccess(txCtx, s.historyWriter, s.policy.groupName, before, updatedUser); err != nil {
			return err
		}
		return publishUserUpdated(txCtx, before, updatedUser)
	})
	if err != nil {
		return nil, err
	}

	updatedEvent.Result = updatedUser

	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) }); err != nil {
		return nil, err
	}
	if err := composables.AfterCommit(ctx, func() {
		for _, e := range data.Events() {
			s.publisher.Publish(e)
		}
	}); err != nil {
		return nil, err
	}

	return updatedUser, nil
}

func (s *UserService) CanUserBeDeleted(ctx context.Context, userID uint) (bool, error) {
	entity, err := s.GetByID(ctx, userID)
	if err != nil {
		return false, err
	}

	if !entity.CanDelete() {
		return false, nil
	}

	tenantID := entity.TenantID()
	userCount, err := s.repo.CountByTenantID(ctx, tenantID)
	if err != nil {
		return false, err
	}

	return userCount > 1, nil
}

func (s *UserService) Delete(ctx context.Context, id uint) (user.User, error) {
	err := composables.CanUser(ctx, permissions.UserDelete)
	if err != nil {
		return nil, err
	}

	deletedEvent := user.NewDeletedEvent(composables.WithoutTx(ctx))

	var deletedUser user.User
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		entity, err := s.policy.AuthorizeUserTarget(txCtx, id, "user.delete")
		if err != nil {
			return err
		}
		userCount, err := s.repo.CountByTenantID(txCtx, entity.TenantID())
		if err != nil {
			return err
		}
		if userCount <= 1 {
			return errors.New("cannot delete the last user in tenant")
		}
		if err := s.repo.Delete(txCtx, id); err != nil {
			return err
		}
		deletedUser = entity
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserDeleted, Version: 1, Resource: UserResource, ID: userKey(id),
			Before: userSnapshot(entity),
		}); err != nil {
			return err
		}
		return publishUserDeleted(txCtx, entity)
	})
	if err != nil {
		return nil, err
	}
	deletedEvent.Result = deletedUser

	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(deletedEvent) }); err != nil {
		return nil, err
	}

	return deletedUser, nil
}

func (s *UserService) BlockUser(ctx context.Context, userID uint, reason string) (user.User, error) {
	// Check permission
	if err := composables.CanUser(ctx, permissions.UserUpdateBlockStatus); err != nil {
		return nil, err
	}

	// Validate reason length
	reason = strings.TrimSpace(reason)
	reasonLength := utf8.RuneCountInString(reason)
	if reasonLength < 3 {
		return nil, errors.New("block reason must be at least 3 characters")
	}
	if reasonLength > 1024 {
		return nil, errors.New("block reason must not exceed 1024 characters")
	}

	var blockedUser user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		u, err := s.policy.AuthorizeUserTarget(txCtx, userID, "user.block")
		if err != nil {
			return err
		}

		// Business rules validation
		if !u.CanBeBlocked() {
			return errors.New("system users cannot be blocked")
		}
		if u.IsBlocked() {
			return errors.New("user is already blocked")
		}

		// Get current user for blockedBy
		actor, err := composables.UseUser(txCtx)
		if err != nil {
			return err
		}

		// Prevent users from blocking themselves
		if actor.ID() == userID {
			return errors.New("you cannot block yourself")
		}

		before := u

		// Block user
		u = u.Block(reason, actor.ID(), actor.TenantID())

		// Update in repository
		if err := s.repo.Update(txCtx, u); err != nil {
			return err
		}

		// Delete all active sessions for the blocked user
		if _, err := s.sessionService.DeleteByUserID(txCtx, userID); err != nil {
			return fmt.Errorf("failed to invalidate user sessions: %w", err)
		}

		// Reload user to get updated state
		blockedUser, err = s.repo.GetByID(txCtx, userID)
		if err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserBlocked, Version: 1, Resource: UserResource, ID: userKey(userID),
			Before: userBlockSnapshot(before), After: userBlockSnapshot(blockedUser),
		}); err != nil {
			return err
		}
		return publishUserBlocked(txCtx, blockedUser)
	})

	if err != nil {
		return nil, err
	}

	// Publish updated event for realtime updates
	updatedEvent := user.NewUpdatedEvent(composables.WithoutTx(ctx), blockedUser)
	updatedEvent.Result = blockedUser
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) }); err != nil {
		return nil, err
	}

	return blockedUser, nil
}

func (s *UserService) UnblockUser(ctx context.Context, userID uint) (user.User, error) {
	// Check permission
	if err := composables.CanUser(ctx, permissions.UserUpdateBlockStatus); err != nil {
		return nil, err
	}

	var unblockedUser user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		u, err := s.policy.AuthorizeUserTarget(txCtx, userID, "user.unblock")
		if err != nil {
			return err
		}

		// Validate is blocked
		if !u.IsBlocked() {
			return serrors.NewFailedPrecondition("user is not blocked")
		}

		before := u

		// Unblock user
		u = u.Unblock()

		// Update in repository
		if err := s.repo.Update(txCtx, u); err != nil {
			return err
		}

		// Reload user to get updated state
		unblockedUser, err = s.repo.GetByID(txCtx, userID)
		if err != nil {
			return err
		}
		if err := history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserUnblocked, Version: 1, Resource: UserResource, ID: userKey(userID),
			Before: userBlockSnapshot(before), After: userBlockSnapshot(unblockedUser),
		}); err != nil {
			return err
		}
		return publishUserUnblocked(txCtx, unblockedUser)
	})

	if err != nil {
		return nil, err
	}

	// Publish updated event for realtime updates
	updatedEvent := user.NewUpdatedEvent(composables.WithoutTx(ctx), unblockedUser)
	updatedEvent.Result = unblockedUser
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) }); err != nil {
		return nil, err
	}

	return unblockedUser, nil
}

// TemporaryPasswordResult carries a temporary password that is shown to the
// administrator once and never stored in plain text.
type TemporaryPasswordResult struct {
	User      user.User
	Password  string
	ExpiresAt time.Time
}

// CreateWithTemporaryPassword creates an account that the user activates
// through onboarding. An empty password is generated.
func (s *UserService) CreateWithTemporaryPassword(ctx context.Context, data user.User, password string) (*TemporaryPasswordResult, error) {
	const op = serrors.Op("UserService.CreateWithTemporaryPassword")

	password, err := temporaryPasswordOrGenerated(password)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	expiresAt := time.Now().Add(user.TemporaryPasswordTTL)
	pending, err := data.IssueTemporaryPassword(password, expiresAt)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	created, err := s.Create(ctx, pending)
	if err != nil {
		return nil, err
	}
	return &TemporaryPasswordResult{User: created, Password: password, ExpiresAt: expiresAt}, nil
}

func temporaryPasswordOrGenerated(password string) (string, error) {
	if password != "" {
		return password, nil
	}
	return user.GenerateTemporaryPassword()
}

// IssueTemporaryPassword replaces the user's password with a temporary one,
// requires onboarding before normal access and revokes all sessions. An empty
// password is generated.
func (s *UserService) IssueTemporaryPassword(ctx context.Context, userID uint, password string) (*TemporaryPasswordResult, error) {
	const op = serrors.Op("UserService.IssueTemporaryPassword")

	if err := composables.CanUser(ctx, permissions.UserUpdate); err != nil {
		return nil, serrors.Wrap(op, err)
	}
	password, err := temporaryPasswordOrGenerated(password)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	expiresAt := time.Now().Add(user.TemporaryPasswordTTL)

	var updated user.User
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		target, err := s.policy.AuthorizeUserTarget(txCtx, userID, "user.temporary_password")
		if err != nil {
			return err
		}
		updated, err = target.IssueTemporaryPassword(password, expiresAt)
		if err != nil {
			return err
		}
		if err := s.repo.UpdateCredentials(txCtx, updated); err != nil {
			return err
		}
		if _, err := s.sessionService.DeleteByUserID(txCtx, userID); err != nil {
			return fmt.Errorf("failed to invalidate user sessions: %w", err)
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserTemporaryPasswordIssued, Version: 1, Resource: UserResource, ID: userKey(userID),
			Before: userCredentialsSnapshot(target), After: userCredentialsSnapshot(updated),
		})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	updatedEvent := user.NewUpdatedEvent(composables.WithoutTx(ctx), updated)
	updatedEvent.Result = updated
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) }); err != nil {
		return nil, err
	}
	if err := composables.AfterCommit(ctx, func() {
		for _, e := range updated.Events() {
			s.publisher.Publish(e)
		}
	}); err != nil {
		return nil, err
	}

	return &TemporaryPasswordResult{User: updated, Password: password, ExpiresAt: expiresAt}, nil
}

// OnboardingInput is what the user fills in on the onboarding page.
type OnboardingInput struct {
	FirstName  string
	LastName   string
	MiddleName string
	Phone      phone.Phone
	AvatarID   uint
	Language   user.UILanguage
	Password   string
}

// CompleteOnboarding atomically stores the user's profile, language and own
// password, activates the account and revokes every session. The user is
// identified by a live onboarding session, re-checked under the user lock so a
// concurrent reissue of the temporary password wins.
func (s *UserService) CompleteOnboarding(ctx context.Context, sessionToken string, input OnboardingInput) (user.User, error) {
	const op = serrors.Op("UserService.CompleteOnboarding")

	var completed user.User
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		sess, err := s.sessionService.GetByToken(txCtx, sessionToken)
		if err != nil {
			return ErrOnboardingSessionInvalid
		}
		userID := sess.UserID()
		if err := s.policy.LockUser(txCtx, userID); err != nil {
			return err
		}
		sess, err = s.sessionService.GetByToken(txCtx, sessionToken)
		if err != nil || !sess.IsPendingOnboarding() || sess.IsExpired() || sess.UserID() != userID {
			return ErrOnboardingSessionInvalid
		}
		current, err := s.repo.GetByID(txCtx, userID)
		if err != nil {
			return err
		}
		if current.IsBlocked() {
			return ErrUserBlocked
		}
		if !current.IsPendingOnboarding() {
			return user.ErrNotPendingOnboarding
		}
		if err := current.TemporaryPasswordUsable(time.Now()); err != nil {
			return err
		}
		profile := current.
			SetName(input.FirstName, input.LastName, input.MiddleName).
			SetPhone(input.Phone).
			SetUILanguage(input.Language)
		if input.AvatarID != 0 {
			profile = profile.SetAvatarID(input.AvatarID)
		}
		completed, err = profile.CompleteOnboarding(input.Password)
		if err != nil {
			return err
		}
		if err := s.validator.ValidateUpdate(txCtx, completed); err != nil {
			return err
		}
		if err := s.repo.Update(txCtx, completed); err != nil {
			return err
		}
		if err := s.repo.UpdateCredentials(txCtx, completed); err != nil {
			return err
		}
		if _, err := s.sessionService.DeleteByUserID(txCtx, userID); err != nil {
			return fmt.Errorf("failed to invalidate user sessions: %w", err)
		}
		return history.RecordMutation(txCtx, s.historyWriter, history.Mutation{
			Type: UserOnboardingCompleted, Version: 1, Resource: UserResource, ID: userKey(userID),
			Before: userSnapshot(current), After: userSnapshot(completed),
		})
	})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	updatedEvent := user.NewUpdatedEvent(composables.WithoutTx(ctx), completed)
	updatedEvent.Result = completed
	if err := composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) }); err != nil {
		return nil, err
	}
	if err := composables.AfterCommit(ctx, func() {
		for _, e := range completed.Events() {
			s.publisher.Publish(e)
		}
	}); err != nil {
		return nil, err
	}

	return completed, nil
}
