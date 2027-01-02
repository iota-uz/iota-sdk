package services_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
)

type singleSessionRepository struct {
	session.Repository
	session session.Session
}

func (r singleSessionRepository) GetByToken(context.Context, string) (session.Session, error) {
	return r.session, nil
}

func TestAuthService_IPBinding(t *testing.T) {
	t.Parallel()

	const disabled, warn, strict = services.IPBindingDisabled, services.IPBindingWarn, services.IPBindingStrict
	for _, tc := range []struct {
		name            string
		mode            services.IPBindingMode
		stored, current string
		wantErr         error
		wantWarning     bool
	}{
		{"disabled ignores another address", disabled, "203.0.113.9", "198.51.100.1", nil, false},
		{"warn logs another address", warn, "203.0.113.9", "198.51.100.1", nil, true},
		{"warn accepts the same address", warn, "203.0.113.9", "203.0.113.9", nil, false},
		{"strict rejects another address", strict, "203.0.113.9", "198.51.100.1", services.ErrIPMismatch, false},
		{"strict accepts the same address", strict, "203.0.113.9", "203.0.113.9", nil, false},
		{"strict matches a session stored with a port", strict, "203.0.113.9:4431", "203.0.113.9", nil, false},
		{"strict matches an IPv6 session stored with a port", strict, "[2001:db8::9]:4431", "2001:db8::9", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logger, hook := logrustest.NewNullLogger()
			stored := session.New("token", 1, uuid.New(), tc.stored, "test-agent")
			service := services.NewAuthService(
				nil, services.NewSessionService(singleSessionRepository{session: stored}, nil, nil),
				&googleoauthconfig.Config{}, &httpconfig.Config{}, &cookies.Config{}, &appconfig.Config{}, logger,
				services.WithIPBindingMode(tc.mode),
			)
			ctx := composables.WithParams(context.Background(), &composables.Params{IP: tc.current})

			_, err := service.Authorize(ctx, "token")
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			warned := hook.LastEntry() != nil && hook.LastEntry().Level == logrus.WarnLevel
			assert.Equal(t, tc.wantWarning, warned)
		})
	}
}
