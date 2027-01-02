package core

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/googleoauthconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	httpsession "github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/session"
)

type storedSession struct {
	session.Repository
	session session.Session
}

func (r storedSession) GetByToken(context.Context, string) (session.Session, error) {
	return r.session, nil
}

func TestNewCoreAuthService_IPBinding(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		config  httpsession.Config
		options []services.AuthServiceOption
		wantErr error
	}{
		{"default", httpsession.Config{}, nil, nil},
		{"configured strict", httpsession.Config{IPBinding: httpsession.IPBindingStrict}, nil, services.ErrIPMismatch},
		{"explicit option overrides config", httpsession.Config{IPBinding: httpsession.IPBindingStrict},
			[]services.AuthServiceOption{services.WithIPBindingMode(services.IPBindingDisabled)}, nil},
		{"explicit option without config", httpsession.Config{IPBinding: httpsession.IPBindingDisabled},
			[]services.AuthServiceOption{services.WithIPBindingMode(services.IPBindingStrict)}, services.ErrIPMismatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			repo := storedSession{session: session.New("token", 1, uuid.New(), "203.0.113.9", "test-agent")}
			c := &component{options: &ModuleOptions{AuthServiceOptions: tc.options}}
			auth := c.newCoreAuthService(nil, services.NewSessionService(repo, nil, nil),
				&googleoauthconfig.Config{}, &httpconfig.Config{}, &cookies.Config{}, &tc.config, &appconfig.Config{}, logrus.New())

			ctx := composables.WithParams(context.Background(), &composables.Params{IP: "198.51.100.1"})
			_, err := auth.Authorize(ctx, "token")
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}
