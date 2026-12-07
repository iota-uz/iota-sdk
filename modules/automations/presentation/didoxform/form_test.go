package didoxform

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/automations/tasks"
	"github.com/iota-uz/iota-sdk/pkg/automation/catalog"
	"github.com/iota-uz/iota-sdk/pkg/automation/connectors/didox"
)

func TestFormUsesOnlyTheSigningDomain(t *testing.T) {
	for _, tc := range []struct {
		name, host, key, expected string
		enabled                   bool
	}{
		{"other domain", "tenant.example.test", "domain-key", "https://sign.example.test/automations/tasks/123", false},
		{"missing domain key", "sign.example.test", "", "Подпись не настроена", false},
		{"configured domain", "sign.example.test", "domain-key", "data-didox", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := didox.New(didox.Config{Platform: didox.PlatformConfig{
				SigningOrigin: "https://sign.example.test", EimzoAPIKeys: map[string]string{"sign.example.test": tc.key},
			}})
			form := Form{Connector: conn, Path: "/automations/didox"}
			req := httptest.NewRequest(http.MethodGet, "https://"+tc.host+"/automations/tasks/123", nil)
			var buf bytes.Buffer
			require.NoError(t, form.renderFor(req, widgetProps{}).Render(req.Context(), &buf))
			assert.Contains(t, buf.String(), tc.expected)
			if !tc.enabled {
				assert.NotContains(t, buf.String(), "data-api-key")
				assert.NotContains(t, buf.String(), "eimzo.js")
			}
		})
	}
}

func TestTaskFormRejectsOtherTasksAndActors(t *testing.T) {
	f := &Form{}
	other := tasks.TaskView{CanDecide: true, FormKind: didox.SignKind, NodeType: "human"}
	raw := json.RawMessage(`{"action":"accept"}`)
	_, err := f.Intent(t.Context(), other, raw)
	require.ErrorIs(t, err, tasks.ErrInvalidDecision)
	_, err = f.Decide(t.Context(), tasks.TaskView{ID: uuid.New(), NodeType: didox.SignKind}, nil, raw)
	require.ErrorIs(t, err, tasks.ErrTaskNotFound)
}

func TestDidoxDecisionMessages(t *testing.T) {
	for _, tc := range []struct {
		code, message, expected string
	}{
		{catalog.CallUnavailable, "The tax service or roaming provider is unavailable", "Сервис налоговой недоступен"},
		{catalog.CallUnauthorized, "The Didox account is locked. Contact Didox support", "поддержку Didox"},
		{catalog.CallUnauthorized, "Reconnect the Didox company", "переподключить компанию"},
		{catalog.CallOutcomeUnknown, "", "сверить статус документа"},
		{catalog.CallRejected, "", "Подпишите оферту"},
	} {
		t.Run(tc.code+tc.message, func(t *testing.T) {
			err := &catalog.CallError{Code: tc.code, Message: tc.message}
			assert.Contains(t, displayError(t.Context(), err), tc.expected)
		})
	}
}
