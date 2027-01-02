package controllers

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"

	"github.com/iota-uz/iota-sdk/modules/core/permissions"
	"github.com/iota-uz/iota-sdk/pkg/constants"
)

func TestRespondUserError_LogsTheCauseOfAFailureAndHidesItFromTheAnswer(t *testing.T) {
	t.Parallel()

	var logged bytes.Buffer
	logger := logrus.New()
	logger.SetOutput(&logged)
	ctx := context.WithValue(context.Background(), constants.LoggerKey, logrus.NewEntry(logger))
	recorder := httptest.NewRecorder()

	respondUserError(recorder, httptest.NewRequest(http.MethodGet, "/users/1", nil).WithContext(ctx),
		errors.New("connection reset"), permissions.UserRead)

	assert.Equal(t, http.StatusInternalServerError, recorder.Code)
	assert.Contains(t, logged.String(), "connection reset")
	assert.NotContains(t, recorder.Body.String(), "connection reset")
}
