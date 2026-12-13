package runtimesettings

import (
	"context"
	"errors"
	"testing"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/stretchr/testify/require"
)

func TestValidationFailedError_PublicMessage(t *testing.T) {
	const fallback = "Check the supplied information."
	const minimum = "minimum is 10"
	publicError := serrors.NewInvalid("private diagnostic").WithPublic(serrors.Message{Text: minimum})
	for _, tt := range []struct {
		name    string
		err     error
		message string
	}{
		{
			name:    "plain error",
			err:     serrors.Wrap("validator", errors.New("minimum is 10")),
			message: "validator: minimum is 10",
		},
		{
			name:    "classified error without public message",
			err:     serrors.Wrap("validator", serrors.NewInternal("private diagnostic")),
			message: fallback,
		},
		{
			name:    "classified error joined after cancellation",
			err:     errors.Join(context.Canceled, serrors.NewInternal("private diagnostic")),
			message: fallback,
		},
		{
			name:    "public message joined after cancellation",
			err:     errors.Join(context.Canceled, publicError),
			message: minimum,
		},
		{
			name:    "public message joined before cancellation",
			err:     errors.Join(publicError, context.Canceled),
			message: minimum,
		},
		{
			name:    "first explicit code has no public message",
			err:     errors.Join(context.Canceled, serrors.NewInternal("private diagnostic"), publicError),
			message: fallback,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := validationFailedError("test", tt.err)
			require.ErrorIs(t, err, ErrValidationFailed)
			require.ErrorIs(t, err, tt.err)
			public := serrors.Public(err, nil)
			require.Equal(t, "invalid", public.Code)
			require.Equal(t, serrors.Reason("validation_failed"), public.Reason)
			require.Equal(t, tt.message, public.Message)
			require.Equal(t, []serrors.PublicField{{Field: "value", Reason: "validation_failed", Message: tt.message}}, public.Fields)
		})
	}
}
