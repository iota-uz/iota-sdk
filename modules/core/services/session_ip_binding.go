package services

import (
	"context"

	"github.com/sirupsen/logrus"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/clientip"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// SessionAddressValidator decides whether a session may be used from the
// client address of ctx.
type SessionAddressValidator interface {
	ValidateSessionAddress(ctx context.Context, sess session.Session) error
}

// ValidateSessionAddress applies the IP binding mode. Every path that accepts a
// session credential must call it. It fails only in IPBindingStrict; in
// IPBindingWarn a mismatch is logged.
func (s *AuthService) ValidateSessionAddress(ctx context.Context, sess session.Session) error {
	if s.ipBindingMode == IPBindingDisabled {
		return nil
	}
	err := matchSessionAddress(ctx, sess)
	if err == nil || s.ipBindingMode == IPBindingStrict {
		return err
	}
	s.logger.WithFields(logrus.Fields{
		"user-id":   sess.UserID(),
		"tenant-id": sess.TenantID(),
	}).Warnf("IP binding validation warning for session: %v", err)
	return nil
}

func matchSessionAddress(ctx context.Context, sess session.Session) error {
	current, ok := composables.UseIP(ctx)
	if !ok {
		return ErrIPUnavailable
	}
	// Sessions stored by earlier versions can carry a port.
	if clientip.Normalize(current) != clientip.Normalize(sess.IP()) {
		return ErrIPMismatch
	}
	return nil
}
