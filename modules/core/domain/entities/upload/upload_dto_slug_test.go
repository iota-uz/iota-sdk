package upload_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/constants"
)

// The HTTP and GraphQL entry points validate the DTO (CreateDTO.Ok) before the
// service runs: a slug that is not alphanumeric never reaches it from there.
func TestCreateDTO_ValidationRefusesSlugsThatAreNotAlphanumeric(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"page.html", "../../tmp/evil.html", "../.env", "a/b"} {
		dto := &upload.CreateDTO{File: bytes.NewReader([]byte("x")), Name: "note", Size: 1, Slug: slug}
		err := constants.Validate.Struct(dto)
		var invalid validator.ValidationErrors
		require.True(t, errors.As(err, &invalid), slug)
		require.Equal(t, "Slug", invalid[0].Field(), slug)
	}
}
