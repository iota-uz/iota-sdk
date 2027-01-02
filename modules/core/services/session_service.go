// Package services provides this package.
package services

import (
	"context"
	"errors"
	"time"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

type SessionService struct {
	repo      session.Repository
	publisher eventbus.EventBus
	policy    *PrivilegeGrantPolicy
}

func NewSessionService(repo session.Repository, publisher eventbus.EventBus, policy *PrivilegeGrantPolicy) *SessionService {
	return &SessionService{
		repo:      repo,
		publisher: publisher,
		policy:    policy,
	}
}

func (s *SessionService) GetCount(ctx context.Context) (int64, error) {
	return s.repo.Count(ctx)
}

func (s *SessionService) GetFilteredCount(ctx context.Context, search string) (int64, error) {
	return s.repo.CountFiltered(ctx, search)
}

// CountFound counts the sessions GetPaginated returns for params, ignoring
// limit and offset.
func (s *SessionService) CountFound(ctx context.Context, params *session.FindParams) (int64, error) {
	return s.repo.CountFound(ctx, params)
}

func (s *SessionService) GetAll(ctx context.Context) ([]session.Session, error) {
	return s.repo.GetAll(ctx)
}

func (s *SessionService) GetByToken(ctx context.Context, id string) (session.Session, error) {
	return s.repo.GetByToken(ctx, id)
}

func (s *SessionService) GetByReference(ctx context.Context, reference string) (session.Session, error) {
	return s.repo.GetByReference(ctx, reference)
}

func (s *SessionService) GetBrowserSessionByToken(ctx context.Context, token string) (session.Session, error) {
	return s.repo.GetByTokenAnyTenant(ctx, token)
}

func (s *SessionService) GetPaginated(
	ctx context.Context, params *session.FindParams,
) ([]session.Session, error) {
	return s.repo.GetPaginated(ctx, params)
}

func (s *SessionService) GetActivityPage(ctx context.Context, params *session.FindParams, expectedPrefix string) (session.ActivityPage, error) {
	if pager, ok := s.repo.(session.ActivityPager); ok {
		return pager.GetActivityPage(ctx, params, expectedPrefix)
	}
	rows, err := s.repo.GetPaginated(ctx, params)
	return session.ActivityPage{Sessions: rows, NextFingerprint: "", Restart: false}, err
}

func (s *SessionService) RecordActivity(ctx context.Context, sess session.Session, now time.Time) error {
	recorder, ok := s.repo.(session.ActivityRecorder)
	before := now.Add(-time.Minute)
	if !ok || !sess.HasCredential() || session.LastActivityAt(sess).After(before) {
		return nil
	}
	return recorder.RecordActivity(ctx, sess.TenantID(), sess.Token(), now, before)
}

func (s *SessionService) Create(ctx context.Context, data *session.CreateDTO) error {
	entity := data.ToEntity()
	var createdSession session.Session
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if err := s.repo.Create(txCtx, entity); err != nil {
			return err
		}
		createdSession = entity
		return nil
	})
	if err != nil {
		return err
	}
	createdEvent, err := session.NewCreatedEvent(createdSession)
	if err != nil {
		return err
	}
	publish := func() { s.publisher.Publish(createdEvent) }
	// A sign-in must not fail because the owner of the transaction did not declare itself.
	if err := composables.AfterCommit(ctx, publish); errors.Is(err, composables.ErrNoCommitOwner) {
		publish()
	} else if err != nil {
		return err
	}
	return nil
}

func (s *SessionService) Update(ctx context.Context, data session.Session) error {
	if data.IsRestricted() || session.IsRestrictedToken(data.Token()) {
		return session.ErrRestrictedSession
	}
	if !data.HasCredential() {
		return session.ErrCredentialUnavailable
	}
	return s.update(ctx, data,
		func(ctx context.Context) (session.Session, error) { return s.repo.GetByToken(ctx, data.Token()) },
		func(ctx context.Context) error { return s.repo.Update(ctx, data) })
}

func (s *SessionService) UpdateByReference(ctx context.Context, reference string, data session.Session) error {
	return s.update(ctx, data,
		func(ctx context.Context) (session.Session, error) { return s.repo.GetByReference(ctx, reference) },
		func(ctx context.Context) error { return s.repo.UpdateByReference(ctx, reference, data) })
}

func (s *SessionService) update(ctx context.Context, data session.Session, find func(context.Context) (session.Session, error), save func(context.Context) error) error {
	if data.IsRestricted() {
		return session.ErrRestrictedSession
	}
	updatedEvent, err := session.NewUpdatedEvent(data)
	if err != nil {
		return err
	}
	err = composables.InTx(ctx, func(txCtx context.Context) error {
		existing, err := find(txCtx)
		if err != nil {
			return err
		}
		if existing.IsRestricted() {
			return session.ErrRestrictedSession
		}
		if existing.IsPending() && data.IsActive() && existing.IsExpired() {
			return composables.ErrForbidden
		}
		if err := save(txCtx); err != nil {
			return err
		}
		updatedEvent.Result, err = find(txCtx)
		if err == nil && data.Status() == session.StatusActive && updatedEvent.Result.IsPending() {
			return composables.ErrForbidden
		}
		return err
	})
	if err != nil {
		return err
	}
	return composables.AfterCommit(ctx, func() { s.publisher.Publish(updatedEvent) })
}

// Delete revokes a client credential, including credentials containing the reference prefix.
func (s *SessionService) Delete(ctx context.Context, token string) error {
	return s.delete(ctx,
		func(ctx context.Context) (session.Session, error) { return s.repo.GetByToken(ctx, token) },
		func(ctx context.Context) error { return s.repo.Delete(ctx, token) })
}

func (s *SessionService) DeleteByReference(ctx context.Context, reference string) error {
	return s.delete(ctx,
		func(ctx context.Context) (session.Session, error) { return s.repo.GetByReference(ctx, reference) },
		func(ctx context.Context) error { return s.repo.DeleteByReference(ctx, reference) })
}

func (s *SessionService) delete(ctx context.Context, find func(context.Context) (session.Session, error), remove func(context.Context) error) error {
	var deletedSession session.Session
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		var err error
		deletedSession, err = find(txCtx)
		if err != nil {
			return err
		}
		return remove(txCtx)
	})
	if err != nil {
		return err
	}
	deletedEvent, err := session.NewDeletedEvent(deletedSession)
	if err != nil {
		return err
	}
	s.publisher.Publish(deletedEvent)
	return nil
}

func (s *SessionService) DeleteByUserID(ctx context.Context, userID uint) ([]session.Session, error) {
	var deletedSessions []session.Session
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		if sessions, err := s.repo.DeleteByUserID(txCtx, userID); err != nil {
			return err
		} else {
			deletedSessions = sessions
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, sess := range deletedSessions {
		deletedEvent, err := session.NewDeletedEvent(sess)
		if err != nil {
			return nil, err
		}
		s.publisher.Publish(deletedEvent)
	}
	return deletedSessions, nil
}

func (s *SessionService) GetByUserID(ctx context.Context, userID uint) ([]session.Session, error) {
	return s.repo.GetByUserID(ctx, userID)
}

func (s *SessionService) TerminateSession(ctx context.Context, token string) error {
	return s.Delete(ctx, token)
}

func (s *SessionService) TerminateUserSession(ctx context.Context, userID uint, token string) error {
	return composables.InTx(ctx, func(txCtx context.Context) error {
		if _, err := s.policy.AuthorizeUserTarget(txCtx, userID, "session.revoke"); err != nil {
			return err
		}
		sess, err := s.repo.GetByToken(txCtx, token)
		if err != nil {
			return err
		}
		if sess.UserID() != userID {
			return s.policy.InvalidSelection(txCtx, "session.revoke", "session", "")
		}
		return s.Delete(txCtx, token)
	})
}

func (s *SessionService) TerminateUserSessionByReference(ctx context.Context, userID uint, token string) error {
	return composables.InTx(ctx, func(txCtx context.Context) error {
		if _, err := s.policy.AuthorizeUserTarget(txCtx, userID, "session.revoke"); err != nil {
			return err
		}
		sess, err := s.repo.GetByReference(txCtx, token)
		if err != nil {
			return err
		}
		if sess.UserID() != userID {
			return s.policy.InvalidSelection(txCtx, "session.revoke", "session", "")
		}
		return s.DeleteByReference(txCtx, token)
	})
}

func (s *SessionService) TerminateOtherSessions(ctx context.Context, userID uint, currentToken string) (int, error) {
	var deletedSessions []session.Session
	var count int
	err := composables.InTx(ctx, func(txCtx context.Context) error {
		// Get all sessions that will be deleted (for event publishing)
		allSessions, err := s.repo.GetByUserID(txCtx, userID)
		if err != nil {
			return err
		}
		// Filter sessions to be deleted (all except current token)
		for _, sess := range allSessions {
			if sess.Reference() != session.TokenReference(currentToken) {
				deletedSessions = append(deletedSessions, sess)
			}
		}
		// Delete all sessions except the current one
		deletedCount, err := s.repo.DeleteAllExceptToken(txCtx, userID, currentToken)
		if err != nil {
			return err
		}
		count = deletedCount
		return nil
	})
	if err != nil {
		return 0, err
	}
	// Publish delete events for all deleted sessions
	for _, sess := range deletedSessions {
		deletedEvent, err := session.NewDeletedEvent(sess)
		if err != nil {
			return count, err
		}
		s.publisher.Publish(deletedEvent)
	}
	return count, nil
}
