package services

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/session"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/stretchr/testify/require"
)

func TestAuthFlowSessionCookie_DomainAndSecurity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		origin      string
		domain      string
		environment string
		wantDomain  string
		wantSecure  bool
	}{
		{
			name:        "host only by default",
			environment: "development",
		},
		{
			name:        "explicit shared domain",
			domain:      ".example.com",
			environment: "production",
			wantDomain:  ".example.com",
			wantSecure:  true,
		},
		{
			name:        "https origin outside production",
			origin:      "https://staging.example.com",
			environment: "staging",
			wantSecure:  true,
		},
		{
			name:        "http origin outside production",
			origin:      "http://staging.example.com",
			environment: "staging",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			service := &AuthFlowService{
				cookiesCfg: &cookies.Config{SID: "granite_sid", Domain: tt.domain},
				appCfg:     &appconfig.Config{Environment: tt.environment},
				httpCfg:    &httpconfig.Config{OriginOverride: tt.origin},
			}
			cookie, err := service.sessionCookie(t.Context(), "", session.New(
				"token", 1, uuid.New(), "", "", session.WithExpiresAt(time.Now().Add(time.Hour)),
			))
			require.NoError(t, err)

			require.Equal(t, "granite_sid", cookie.Name)
			require.Equal(t, tt.wantDomain, cookie.Domain)
			require.Equal(t, tt.wantSecure, cookie.Secure)
		})
	}
}
