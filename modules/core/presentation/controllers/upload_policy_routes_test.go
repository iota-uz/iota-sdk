package controllers_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"testing"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/iota-uz/go-i18n/v2/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/iota-uz/iota-sdk/modules/core"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/upload"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/core/interfaces/graph"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/controllers"
	"github.com/iota-uz/iota-sdk/modules/core/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/appconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/httpconfig/cookies"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/uploadsconfig"
	"github.com/iota-uz/iota-sdk/pkg/defaults"
	"github.com/iota-uz/iota-sdk/pkg/intl"
	"github.com/iota-uz/iota-sdk/pkg/itf"
)

const safeLogoSVG = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#123"/></svg>`

const scriptLogoSVG = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`

func peExecutable() []byte {
	b := make([]byte, 512)
	copy(b, "MZ")
	binary.LittleEndian.PutUint32(b[0x3c:], 0x80)
	copy(b[0x80:], "PE\x00\x00")
	return b
}

func officeDocument(t *testing.T, dir string) []byte {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", dir + "/document.xml"} {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><x/>`))
	}
	require.NoError(t, zw.Close())
	return b.Bytes()
}

func pngImage(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	return b.Bytes()
}

type uploadPolicyEnv struct {
	suite   *itf.Suite
	uploads *services.UploadService
}

func setupUploadPolicyRoutes(t *testing.T) uploadPolicyEnv {
	t.Helper()
	suite := itf.NewSuiteBuilder(t).WithComponents(core.NewComponent(&core.ModuleOptions{
		PermissionSchema: defaults.PermissionSchema(),
	})).Build()
	env := suite.Environment()
	email, err := internet.NewEmail(fmt.Sprintf("upload-policy-%d@example.test", os.Getpid()))
	require.NoError(t, err)
	person, err := persistence.NewUserRepository(persistence.NewUploadRepository()).Create(env.Ctx, user.New("Upload", "Policy", email, user.UILanguageEN, user.WithTenantID(env.Tenant.ID)))
	require.NoError(t, err)
	suite.AsUser(person)
	uploads := itf.GetService[services.UploadService](env)
	cfg := itf.GetService[uploadsconfig.Config](env)
	suite.Register(controllers.NewUploadController(uploads, cfg))
	suite.Register(controllers.NewUploadAPIController(uploads, cfg))
	return uploadPolicyEnv{suite: suite, uploads: uploads}
}

func (e uploadPolicyEnv) stored(t *testing.T) []upload.Upload {
	t.Helper()
	all, err := e.uploads.GetAll(e.suite.Environment().Ctx)
	require.NoError(t, err)
	return all
}

// The widget route refuses dangerous files before anything is stored and
// keeps legitimate office documents. Falsely green if every upload were
// refused: the PDF, DOCX and XLSX are stored byte for byte.
func TestUploadPolicyRoutes_WidgetRoute(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	post := func(data *itf.MultipartData, status int) *itf.Response {
		t.Helper()
		return e.suite.POST("/uploads").MultipartData(data).Expect(t).Status(status)
	}

	post(itf.NewMultipart().AddFile("file", "photo.jpg", peExecutable()).AddField("_name", "File"), http.StatusUnprocessableEntity).
		Contains("This file type cannot be uploaded.")
	post(itf.NewMultipart().AddFile("file", "deploy.sh", []byte("echo hi\n")).AddField("_name", "File"), http.StatusUnprocessableEntity)
	post(itf.NewMultipart().AddFile("file", "page.html", []byte("<html><script>alert(1)</script></html>")).AddField("_name", "File"), http.StatusUnprocessableEntity)
	// One refused file in a batch stores none of the batch.
	post(itf.NewMultipart().AddFile("file", "ok.pdf", []byte("%PDF-1.4\n%%EOF\n")).AddFile("file", "bad.php.pdf", []byte("%PDF-1.4\n%%EOF\n")).AddField("_name", "File").AddField("_multiple", "true"), http.StatusUnprocessableEntity)
	require.Empty(t, e.stored(t))

	documents := map[string][]byte{
		"contract.pdf":  []byte("%PDF-1.4\n1 0 obj\n<< >>\nendobj\n%%EOF\n"),
		"act.docx":      officeDocument(t, "word"),
		"register.xlsx": officeDocument(t, "xl"),
	}
	for name, content := range documents {
		post(itf.NewMultipart().AddFile("file", name, content).AddField("_name", "File"), http.StatusOK)
	}
	stored := e.stored(t)
	require.Len(t, stored, len(documents))
	for _, file := range stored {
		data, err := e.uploads.Open(e.suite.Environment().Ctx, file.Path())
		require.NoError(t, err)
		assert.Equal(t, documents[file.Name()], data, file.Name())
	}
}

// The logo fields take a safe SVG and refuse one with a script; the same
// safe SVG stays refused on a generic field and as an avatar. Falsely green
// if the profile hint were ignored: the clean SVG reaches storage only
// through the logo fields.
func TestUploadPolicyRoutes_SVGOnlyOnLogoFields(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	post := func(path string, fields map[string]string, content string, status int) {
		t.Helper()
		data := itf.NewMultipart().AddFile("file", "logo.svg", []byte(content))
		for k, v := range fields {
			data.AddField(k, v)
		}
		e.suite.POST(path).MultipartData(data).Expect(t).Status(status)
	}

	post("/uploads", map[string]string{"_name": "LogoID"}, scriptLogoSVG, http.StatusUnprocessableEntity)
	post("/uploads", map[string]string{"_name": "Logo", "_profile": "image-or-svg"}, scriptLogoSVG, http.StatusUnprocessableEntity)
	post("/uploads", map[string]string{"_name": "File"}, safeLogoSVG, http.StatusUnprocessableEntity)
	post("/uploads", map[string]string{"_name": "File", "_profile": "private"}, safeLogoSVG, http.StatusUnprocessableEntity)
	post("/uploads", map[string]string{"_name": "AvatarID"}, safeLogoSVG, http.StatusUnprocessableEntity)
	post("/uploads/avatar", map[string]string{"_name": "LogoID", "_profile": "image-or-svg"}, safeLogoSVG, http.StatusUnprocessableEntity)
	require.Empty(t, e.stored(t))

	post("/uploads", map[string]string{"_name": "LogoCompactID"}, safeLogoSVG, http.StatusOK)
	require.Len(t, e.stored(t), 1)
}

// JSON callers get a machine-readable refusal. Falsely green if the
// controller answered every request with 422: the PDF is accepted.
func TestUploadPolicyRoutes_APIRefusalIsMachineReadable(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	resp := e.suite.POST("/api/uploads").MultipartData(itf.NewMultipart().AddFile("file", "photo.jpg", peExecutable())).Expect(t).Status(http.StatusUnprocessableEntity)
	var body controllers.UploadRefusalResponse
	require.NoError(t, json.Unmarshal([]byte(resp.Body()), &body))
	assert.Equal(t, upload.RejectionCode, body.Code)
	assert.Equal(t, string(upload.RejectExecutableContent), body.Reason)
	assert.NotEmpty(t, body.Error)

	e.suite.POST("/api/uploads").MultipartData(itf.NewMultipart().AddFile("file", "logo.svg", []byte(safeLogoSVG))).Expect(t).Status(http.StatusUnprocessableEntity)
	e.suite.POST("/api/uploads").MultipartData(itf.NewMultipart().AddFile("file", "logo.svg", []byte(safeLogoSVG)).AddField("profile", "image-or-svg")).Expect(t).Status(http.StatusOK)
	e.suite.POST("/api/uploads").MultipartData(itf.NewMultipart().AddFile("file", "doc.pdf", []byte("%PDF-1.4\n%%EOF\n"))).Expect(t).Status(http.StatusOK)
}

// Service callers are covered as well as the HTTP routes.
func TestUploadPolicyRoutes_ServiceEnforcesPolicy(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	ctx := e.suite.Environment().Ctx
	_, err := e.uploads.Create(ctx, &upload.CreateDTO{Name: "photo.jpg", File: bytes.NewReader(peExecutable()), Size: 512})
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	_, err = e.uploads.Create(ctx, &upload.CreateDTO{Profile: upload.ProfilePrivate, Name: "page.html", File: bytes.NewReader([]byte("<html></html>")), Size: 13})
	require.ErrorIs(t, err, upload.ErrTypeRejected, "the public root never takes the private profile")
	_, err = e.uploads.CreateMany(ctx, []*upload.CreateDTO{
		{Name: "a.pdf", File: bytes.NewReader([]byte("%PDF-1.4\n%%EOF\n")), Size: 15},
		{Name: "b.exe", File: bytes.NewReader(peExecutable()), Size: 512},
	})
	require.ErrorIs(t, err, upload.ErrTypeRejected)
	require.Empty(t, e.stored(t))
}

// A tenant logo is verified when it is assigned, whatever the upload request
// claimed: a PDF and an SVG whose stored bytes no longer pass are refused, a
// safe SVG uploaded through the logo field is saved.
func TestUploadPolicyRoutes_LogoAssignmentIsVerified(t *testing.T) {
	suite, tenantService, uploadService := setupSettingsLogoControllerTest(t)
	ctx := suite.Environment().Ctx
	tenant, err := tenantService.GetByID(ctx, suite.Environment().Tenant.ID)
	require.NoError(t, err)
	suite.AsUser(user.New("Logo", "Owner", internet.MustParseEmail("logo-owner@example.com"), user.UILanguageEN, user.WithTenantID(tenant.ID())))

	document, err := uploadService.Create(ctx, &upload.CreateDTO{Name: "brand.pdf", File: bytes.NewReader([]byte("%PDF-1.4\n%%EOF\n")), Size: 15})
	require.NoError(t, err)
	svg, err := uploadService.Create(ctx, &upload.CreateDTO{Profile: upload.ProfileImageOrSVG, Name: "brand.svg", File: bytes.NewReader([]byte(safeLogoSVG)), Size: len(safeLogoSVG)})
	require.NoError(t, err)
	tampered, err := uploadService.Create(ctx, &upload.CreateDTO{Profile: upload.ProfileImageOrSVG, Name: "mark.svg", File: bytes.NewReader([]byte(safeLogoSVG + " ")), Size: len(safeLogoSVG) + 1})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(tampered.Path(), []byte(scriptLogoSVG), 0o600))

	save := func(field string, id uint) string {
		t.Helper()
		return suite.POST("/settings/logo").Form(url.Values{field: {fmt.Sprintf("%d", id)}}).Expect(t).Status(http.StatusOK).Body()
	}
	logoOf := func() (*int, *int) {
		t.Helper()
		current, err := tenantService.GetByID(ctx, tenant.ID())
		require.NoError(t, err)
		return current.LogoID(), current.LogoCompactID()
	}

	assert.Contains(t, save("LogoID", document.ID()), "The file must be a PNG, JPEG, GIF or WebP image or an SVG.")
	assert.Contains(t, save("LogoCompactID", tampered.ID()), "This SVG contains scripts")
	full, compact := logoOf()
	assert.Nil(t, full)
	assert.Nil(t, compact)

	other, err := tenantService.Create(ctx, "Other Tenant", "other-tenant.example")
	require.NoError(t, err)
	foreign, err := uploadService.Create(composables.WithTenantID(ctx, other.ID()), &upload.CreateDTO{Name: "foreign.png", File: bytes.NewReader(pngImage(t)), Size: len(pngImage(t))})
	require.NoError(t, err)
	refused := func(id uint) string {
		t.Helper()
		return suite.POST("/settings/logo").Form(url.Values{"LogoID": {fmt.Sprintf("%d", id)}}).Expect(t).Status(http.StatusBadRequest).Body()
	}
	assert.Equal(t, refused(foreign.ID()+1000), refused(foreign.ID()), "another tenant's upload answers like a missing one")
	_, err = uploadService.VerifyAssignable(ctx, tenant.ID(), foreign.ID(), upload.ProfileImageOrSVG)
	require.ErrorIs(t, err, persistence.ErrUploadNotFound)
	_, err = uploadService.Delete(ctx, foreign.ID())
	require.ErrorIs(t, err, persistence.ErrUploadNotFound)
	full, _ = logoOf()
	assert.Nil(t, full, "an upload of another tenant never becomes the logo")

	save("LogoID", svg.ID())
	full, _ = logoOf()
	require.NotNil(t, full)
	assert.Equal(t, int(svg.ID()), *full)
}

// Refusals are translated from the core locale files. Falsely green if the
// English fallback were returned: the Russian text is asserted.
func TestUploadPolicyRoutes_RefusalIsTranslated(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	env := e.suite.Environment()
	err := e.uploads.Check(env.Ctx, &upload.CreateDTO{Name: "photo.jpg", File: bytes.NewReader(peExecutable()), Size: 512})
	rejection, ok := upload.AsRejection(err)
	require.True(t, ok)
	ru := intl.WithLocalizer(env.Ctx, i18n.NewLocalizer(env.App.Bundle(), "ru"))
	assert.Equal(t, "Файлы этого типа загружать нельзя.", rejection.Message(ru))
	uz := intl.WithLocalizer(env.Ctx, i18n.NewLocalizer(env.App.Bundle(), "uz"))
	assert.Equal(t, "Bu turdagi faylni yuklab bo'lmaydi.", rejection.Message(uz))
}

// An avatar is verified when it is saved: an upload that is not a raster
// image is refused even though it was stored through the generic route.
func TestUploadPolicyRoutes_AvatarAssignmentIsVerified(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	ctx := e.suite.Environment().Ctx
	document, err := e.uploads.Create(ctx, &upload.CreateDTO{Name: "me.pdf", File: bytes.NewReader([]byte("%PDF-1.4\n%%EOF\n")), Size: 15})
	require.NoError(t, err)
	picture, err := e.uploads.Create(ctx, &upload.CreateDTO{Profile: upload.ProfileRasterImage, Name: "me.png", File: bytes.NewReader(pngImage(t)), Size: len(pngImage(t))})
	require.NoError(t, err)

	users := itf.GetService[services.UserService](e.suite.Environment())
	_, err = users.UpdateSelf(ctx, e.suite.Environment().User.SetAvatarID(document.ID()))
	require.ErrorIs(t, err, upload.ErrAvatarType)
	updated, err := users.UpdateSelf(ctx, e.suite.Environment().User.SetAvatarID(picture.ID()))
	require.NoError(t, err)
	assert.Equal(t, picture.ID(), updated.AvatarID())
}

// GraphQL callers get the refusal code in the error extensions. Falsely green
// if the mutation never ran: a PDF through the same resolver is stored.
func TestUploadPolicyRoutes_GraphQLRefusalCarriesCode(t *testing.T) {
	e := setupUploadPolicyRoutes(t)
	env := e.suite.Environment()
	resolver := graph.NewResolver(
		env.App,
		itf.GetService[services.UserService](env),
		e.uploads,
		itf.GetService[services.AuthService](env),
		itf.GetService[services.BrowserSessionService](env),
		itf.GetService[httpconfig.Config](env),
		itf.GetService[cookies.Config](env),
		itf.GetService[appconfig.Config](env),
	)
	mutation := resolver.Mutation()

	_, err := mutation.UploadFile(env.Ctx, &gqlgen.Upload{File: bytes.NewReader(peExecutable()), Filename: "photo.jpg", Size: 512}, nil)
	var gqlErr *gqlerror.Error
	require.ErrorAs(t, err, &gqlErr)
	assert.Equal(t, upload.RejectionCode, gqlErr.Extensions["code"])
	assert.Equal(t, string(upload.RejectExecutableContent), gqlErr.Extensions["reason"])
	assert.NotEmpty(t, gqlErr.Message)

	_, err = mutation.UploadFile(env.Ctx, &gqlgen.Upload{File: bytes.NewReader([]byte(safeLogoSVG)), Filename: "logo.svg", Size: int64(len(safeLogoSVG))}, nil)
	require.ErrorAs(t, err, &gqlErr)
	assert.Equal(t, string(upload.RejectMarkup), gqlErr.Extensions["reason"])

	stored, err := mutation.UploadFile(env.Ctx, &gqlgen.Upload{File: bytes.NewReader([]byte("%PDF-1.4\n%%EOF\n")), Filename: "doc.pdf", Size: 15}, nil)
	require.NoError(t, err)
	assert.NotEmpty(t, stored.ID)
}
