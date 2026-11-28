package controllers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	bichatservices "github.com/iota-uz/iota-sdk/pkg/bichat/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/stretchr/testify/require"
)

type recordingStreamCommands struct {
	fakeStreamCommands
	calls    int
	req      bichatservices.SendMessageRequest
	ctxDebug bool
}

func (r *recordingStreamCommands) SendMessageStream(ctx context.Context, req bichatservices.SendMessageRequest, _ func(bichatservices.StreamChunk)) error {
	r.calls++
	r.req = req
	r.ctxDebug = bichatservices.UseDebugMode(ctx)
	return nil
}

func postStreamWithDebug(t *testing.T, controller *StreamController, ctx context.Context) {
	t.Helper()
	body := `{"sessionId":"` + uuid.NewString() + `","content":"list all tables","debugMode":true,"reasoningEffort":"high","model":"m"}`
	req := httptest.NewRequest(http.MethodPost, "/bi-chat/stream", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(composables.WithUser(ctx, testUser(t)))
	rec := httptest.NewRecorder()
	controller.StreamMessage(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestStreamMessage_DebugModeRequiresAuthorizer(t *testing.T) {
	t.Parallel()

	type callerKey struct{}
	authorizer := func(ctx context.Context) bool { return ctx.Value(callerKey{}) == "developer" }

	cases := []struct {
		name string
		opts []ControllerOption
		ctx  context.Context
		want bool
	}{
		{name: "no authorizer drops debug mode", ctx: context.Background(), want: false},
		{
			name: "authorizer refusal drops debug mode",
			opts: []ControllerOption{WithDebugModeAuthorizer(authorizer)},
			ctx:  context.WithValue(context.Background(), callerKey{}, "analyst"),
			want: false,
		},
		{
			name: "a debug flag already on the context is cleared",
			ctx:  bichatservices.WithDebugMode(context.Background(), true),
			want: false,
		},
		{
			name: "authorized caller keeps debug mode",
			opts: []ControllerOption{WithDebugModeAuthorizer(authorizer)},
			ctx:  context.WithValue(context.Background(), callerKey{}, "developer"),
			want: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			recorder := &recordingStreamCommands{}
			controller := NewStreamController(recorder, &fakeSessionQueries{}, nil, tc.opts...)
			postStreamWithDebug(t, controller, tc.ctx)
			require.Equal(t, 1, recorder.calls, "the request is served, not rejected")
			require.Equal(t, tc.want, recorder.req.DebugMode)
			require.Equal(t, tc.want, recorder.ctxDebug, "the agent reads debug mode from the context")
			require.NotNil(t, recorder.req.ReasoningEffort)
			require.NotNil(t, recorder.req.Model)
		})
	}
}
