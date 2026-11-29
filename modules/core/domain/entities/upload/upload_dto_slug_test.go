package upload_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/constants"
)

// The HTTP and GraphQL entry points validate the DTO (CreateDTO.Ok) before the
// service runs: they accept exactly the slugs upload.ValidateSlug accepts.
func TestCreateDTO_ValidationRefusesSlugsThatAreNotPlainNames(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"page.html", "../../tmp/evil.html", "../.env", "a/b", "a b", "é", strings.Repeat("a", upload.SlugMaxLength+1)} {
		dto := &upload.CreateDTO{File: bytes.NewReader([]byte("x")), Name: "note", Size: 1, Slug: slug}
		err := constants.Validate.Struct(dto)
		var invalid validator.ValidationErrors
		require.ErrorAs(t, err, &invalid, slug)
		require.Equal(t, "Slug", invalid[0].Field(), slug)
		require.Error(t, upload.ValidateSlug(slug), slug)
	}
	for _, slug := range []string{"", "brand-logo_v2", "ABC123", strings.Repeat("a", upload.SlugMaxLength)} {
		dto := &upload.CreateDTO{File: bytes.NewReader([]byte("x")), Name: "note", Size: 1, Slug: slug}
		require.NoError(t, constants.Validate.Struct(dto), slug)
		require.NoError(t, upload.ValidateSlug(slug), slug)
	}
}
