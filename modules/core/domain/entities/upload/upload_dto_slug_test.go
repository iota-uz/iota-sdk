package upload_test

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/language"

	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/intl"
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

// The slug refusal is reported in the request's language.
func TestCreateDTO_OkLocalizesTheSlugRule(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../presentation/locales/ru.json")
	require.NoError(t, err)
	bundle := i18n.NewBundle(language.Russian)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	_, err = bundle.ParseMessageFileBytes(data, "ru.json")
	require.NoError(t, err)
	localizer := i18n.NewLocalizer(bundle, "ru")
	want, err := localizer.Localize(&i18n.LocalizeConfig{MessageID: "UploadPolicy.InvalidSlug"})
	require.NoError(t, err)

	ctx := intl.WithLocalizer(t.Context(), localizer)
	dto := &upload.CreateDTO{File: bytes.NewReader([]byte("x")), Name: "note", Size: 1, Slug: "page.html"}
	errs, ok := dto.Ok(ctx)
	require.False(t, ok)
	require.Equal(t, want, errs["Slug"])
}
