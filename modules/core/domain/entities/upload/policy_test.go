package upload

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/gabriel-vasile/mimetype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireReason(t *testing.T, err error, want RejectReason) {
	t.Helper()
	if want == "" {
		require.NoError(t, err)
		return
	}
	rejection, ok := AsRejection(err)
	require.True(t, ok, "want a rejection with %s, got %v", want, err)
	assert.Equal(t, want, rejection.Reason, rejection.Rule)
	assert.ErrorIs(t, err, ErrTypeRejected)
}

// The fixtures are real headers (PNG with valid chunks, a PE stub, an ELF
// header, an OOXML zip) that mimetype.Detect classifies on its own, so the
// matrix is not green by construction.
func TestPolicyCheck_Matrix(t *testing.T) {
	t.Parallel()
	docx := ooxml(t, "word")
	xlsx := ooxml(t, "xl")
	policy := DefaultPolicy()
	strictPrivate := NewPolicy(PolicyOptions{AllowedExtensions: nil, DeniedExtensions: nil, PermittedExtensions: nil, PrivateRefusesMarkup: true})
	cases := []struct {
		name     string
		policy   Policy
		profile  Profile
		fileName string
		content  []byte
		want     RejectReason
	}{
		{"png image", policy, ProfilePublic, "photo.png", pngBytes(), ""},
		{"jpeg upper-case extension", policy, ProfilePublic, "SCAN.JPG", jpegBytes(), ""},
		{"pdf", policy, ProfilePublic, "contract.pdf", pdfBytes(), ""},
		{"pdf with dates in the name", policy, ProfilePublic, "contract 12.05.2026.pdf", pdfBytes(), ""},
		{"docx", policy, ProfilePublic, "act.docx", docx, ""},
		{"xlsx", policy, ProfilePublic, "register.xlsx", xlsx, ""},
		{"csv", policy, ProfilePublic, "list.csv", []byte("id;name\n1;Example\n"), ""},
		{"extensionless text", policy, ProfilePublic, "README", []byte("plain notes"), ""},
		{"default profile is public", policy, ProfileDefault, "page.html", htmlBytes(), RejectMarkup},

		{"email address in the name", policy, ProfilePublic, "user@mail.com.pdf", pdfBytes(), ""},
		{"domain in the name", policy, ProfilePublic, "booking.com.pdf", pdfBytes(), ""},
		{"ordinary words between dots", policy, ProfilePublic, "job.application.docx", docx, ""},
		{"business class ticket", policy, ProfilePublic, "business.class.pdf", pdfBytes(), ""},
		{"png bytes under a jpg name", policy, ProfilePublic, "photo.jpg", pngBytes(), ""},
		{"jpeg bytes under a png name privately", policy, ProfilePrivate, "scan.png", jpegBytes(), ""},

		{"script extension", policy, ProfilePublic, "run.ps1", []byte("Write-Host hi"), RejectExecutableExtension},
		{"server page", policy, ProfilePrivate, "shell.php", []byte("hello"), RejectExecutableExtension},
		{"trailing dot and space are ignored", policy, ProfilePublic, "setup.exe. ", pdfBytes(), RejectExecutableExtension},
		{"htaccess", policy, ProfilePrivate, ".htaccess", []byte("AddType application/x-httpd-php .jpg"), RejectExecutableExtension},
		{"windows path in name", policy, ProfilePublic, `C:\Users\a\evil.bat`, []byte("@echo off"), RejectExecutableExtension},
		{"double extension", policy, ProfilePublic, "photo.php.jpg", jpegBytes(), RejectDoubleExtension},
		{"double extension privately", policy, ProfilePrivate, "invoice.exe.pdf", pdfBytes(), RejectDoubleExtension},

		{"executable renamed to jpg", policy, ProfilePublic, "photo.jpg", peBytes(), RejectExecutableContent},
		{"executable renamed to pdf", policy, ProfilePublic, "invoice.pdf", peBytes(), RejectExecutableContent},
		{"renamed elf", policy, ProfilePrivate, "data.dat", elfBytes(), RejectExecutableContent},
		{"renamed mach-o", policy, ProfilePublic, "report.docx", machOBytes(), RejectExecutableContent},
		{"shebang script without extension", policy, ProfilePublic, "notes", []byte("#!/bin/sh\nrm -rf /\n"), RejectExecutableContent},
		{"shebang behind a BOM", policy, ProfilePrivate, "notes.txt", append([]byte("\xef\xbb\xbf"), []byte("#!/usr/bin/env python3\n")...), RejectExecutableContent},
		{"php content", policy, ProfilePublic, "notes.txt", []byte("<?php echo 1; ?>"), RejectExecutableContent},

		{"svg", policy, ProfilePublic, "logo.svg", scriptSVGBytes(), RejectMarkup},
		{"html", policy, ProfilePublic, "page.html", htmlBytes(), RejectMarkup},
		{"html content under a txt name", policy, ProfilePublic, "page.txt", htmlBytes(), RejectMarkup},
		{"svg content under a png name", policy, ProfilePublic, "logo.png", scriptSVGBytes(), RejectMarkup},
		{"xml", policy, ProfilePublic, "data.xml", []byte(`<?xml version="1.0"?><root/>`), RejectMarkup},
		{"html privately", policy, ProfilePrivate, "letter.html", htmlBytes(), ""},
		{"html privately without private markup", strictPrivate, ProfilePrivate, "letter.html", htmlBytes(), RejectMarkup},

		{"text named as jpeg", policy, ProfilePublic, "photo.jpg", []byte("not an image at all"), RejectImageMismatch},
		{"pdf named as png privately", policy, ProfilePrivate, "scan.png", pdfBytes(), RejectImageMismatch},
		{"svg named as png privately", policy, ProfilePrivate, "logo.png", scriptSVGBytes(), RejectImageMismatch},

		{"raster png", policy, ProfileRasterImage, "me.png", pngBytes(), ""},
		{"raster jpeg", policy, ProfileRasterImage, "me.jpeg", jpegBytes(), ""},
		{"raster pdf", policy, ProfileRasterImage, "me.pdf", pdfBytes(), RejectNotRasterImage},
		{"raster png content under jpg name", policy, ProfileRasterImage, "me.jpg", pngBytes(), RejectNotRasterImage},
		{"raster without extension", policy, ProfileRasterImage, "me", pngBytes(), RejectNotRasterImage},
		{"raster svg", policy, ProfileRasterImage, "me.svg", []byte(cleanIconSVG), RejectNotRasterImage},
		{"raster executable", policy, ProfileRasterImage, "me.png", peBytes(), RejectExecutableContent},

		{"control character in name", policy, ProfilePublic, "a\x00.php.png", pngBytes(), RejectInvalidName},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.policy.Check(tc.profile, tc.fileName, tc.content)
			requireReason(t, err, tc.want)
			if tc.want != "" {
				rejection, _ := AsRejection(err)
				assert.Equal(t, tc.fileName, rejection.FileName)
			}
		})
	}
}

func TestPolicyCheck_ImageOrSVGProfile(t *testing.T) {
	t.Parallel()
	policy := DefaultPolicy()
	svg := []byte(cleanIconSVG)
	cases := []struct {
		name, fileName string
		content        []byte
		want           RejectReason
	}{
		{"clean svg logo", "logo.svg", svg, ""},
		{"upper-case extension", "LOGO.SVG", svg, ""},
		{"png logo", "logo.png", pngBytes(), ""},
		{"svg with script", "logo.svg", scriptSVGBytes(), RejectSVGUnsafe},
		{"svg content under a png name", "logo.png", svg, RejectNotRasterImage},
		{"svg content under an xml name", "logo.xml", svg, RejectNotRasterImage},
		{"compressed svgz", "logo.svgz", svg, RejectNotRasterImage},
		{"html", "page.html", htmlBytes(), RejectNotRasterImage},
		{"pdf", "logo.pdf", pdfBytes(), RejectNotRasterImage},
		{"executable named svg", "logo.svg", peBytes(), RejectExecutableContent},
		{"double extension", "logo.php.svg", svg, RejectDoubleExtension},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			requireReason(t, policy.Check(ProfileImageOrSVG, tc.fileName, tc.content), tc.want)
		})
	}
	requireReason(t, policy.Check(ProfilePublic, "logo.svg", svg), RejectMarkup)
	requireReason(t, policy.Check(ProfileRasterImage, "logo.svg", svg), RejectNotRasterImage)
}

func TestPolicyOptions(t *testing.T) {
	t.Parallel()
	allowlist := NewPolicy(PolicyOptions{AllowedExtensions: []string{"pdf, .DOCX"}, DeniedExtensions: nil, PermittedExtensions: nil, PrivateRefusesMarkup: false})
	requireReason(t, allowlist.Check(ProfilePublic, "a.pdf", pdfBytes()), "")
	requireReason(t, allowlist.Check(ProfilePublic, "a.docx", ooxml(t, "word")), "")
	requireReason(t, allowlist.Check(ProfilePublic, "a.csv", []byte("a;b")), RejectExtensionNotAllowed)
	requireReason(t, allowlist.Check(ProfilePrivate, "README", []byte("notes")), RejectExtensionNotAllowed)
	requireReason(t, allowlist.Check(ProfilePublic, "a.pdf", peBytes()), RejectExecutableContent)
	requireReason(t, allowlist.Check(ProfileRasterImage, "me.png", pngBytes()), "")

	denied := NewPolicy(PolicyOptions{AllowedExtensions: nil, DeniedExtensions: []string{"zip"}, PermittedExtensions: nil, PrivateRefusesMarkup: false})
	requireReason(t, denied.Check(ProfilePrivate, "a.zip", []byte("PK")), RejectExecutableExtension)
	requireReason(t, denied.Check(ProfilePublic, "a.zip.pdf", pdfBytes()), RejectDoubleExtension)

	permitted := NewPolicy(PolicyOptions{AllowedExtensions: nil, DeniedExtensions: nil, PermittedExtensions: []string{"xml", "py"}, PrivateRefusesMarkup: false})
	requireReason(t, permitted.Check(ProfilePublic, "invoice.xml", []byte(`<?xml version="1.0"?><invoice/>`)), "")
	requireReason(t, permitted.Check(ProfilePublic, "page.html", htmlBytes()), RejectMarkup)
	requireReason(t, permitted.Check(ProfilePublic, "page.xml", htmlBytes()), "")
	requireReason(t, permitted.Check(ProfilePublic, "tool.py", []byte("print(1)\n")), "")
	requireReason(t, permitted.Check(ProfilePublic, "invoice.xml", elfBytes()), RejectExecutableContent)
}

func TestPolicyCheckStored(t *testing.T) {
	t.Parallel()
	policy := DefaultPolicy()
	stored := func(name, path string, content []byte) Upload {
		return New("hash", path, name, "slug", len(content), mimetype.Detect(content))
	}
	requireReason(t, policy.CheckStored(ProfileRasterImage, stored("me.png", "static/abc.png", pngBytes()), nil), "")
	requireReason(t, policy.CheckStored(ProfileRasterImage, stored("me.png", "static/abc.png", pdfBytes()), nil), RejectNotRasterImage)
	requireReason(t, policy.CheckStored(ProfileRasterImage, stored("me.png", "static/abc.php", pngBytes()), nil), RejectExecutableExtension)
	logo := stored("logo.svg", "static/abc.svg", []byte(cleanIconSVG))
	requireReason(t, policy.CheckStored(ProfileImageOrSVG, logo, nil), RejectSVGUnsafe)
	requireReason(t, policy.CheckStored(ProfileImageOrSVG, logo, []byte(cleanIconSVG)), "")
	requireReason(t, policy.CheckStored(ProfileImageOrSVG, logo, scriptSVGBytes()), RejectSVGUnsafe)
}

func TestPolicyCheckReaderRewinds(t *testing.T) {
	t.Parallel()
	file := bytes.NewReader(pngBytes())
	require.NoError(t, DefaultPolicy().CheckReader(ProfilePublic, "photo.png", file))
	assert.Equal(t, int64(len(pngBytes())), file.Size())
	assert.Equal(t, len(pngBytes()), file.Len(), "the file is rewound for the caller")
}

type countingReadSeeker struct {
	*bytes.Reader
	read int
}

func (c *countingReadSeeker) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.read += n
	return n, err
}

// CheckReader decides as Check does on the whole file, but reads only the
// detector's prefix, or a bounded SVG.
func TestPolicyCheckReaderReadsABoundedPrefix(t *testing.T) {
	t.Parallel()
	large := append(pngBytes(), make([]byte, 8<<20)...)
	oversizedSVG := append([]byte(cleanIconSVG), bytes.Repeat([]byte(" "), SVGMaxBytes)...)
	cases := []struct {
		profile Profile
		name    string
		content []byte
		limit   int
	}{
		{ProfilePublic, "photo.png", large, 3072},
		{ProfileRasterImage, "photo.png", large, 3072},
		{ProfilePublic, "a.exe.txt", peBytes(), 3072},
		{ProfilePublic, "page.txt", []byte("<!DOCTYPE html><html><body>x</body></html>"), 3072},
		{ProfilePublic, "run.txt", []byte("#!/bin/sh\necho hi\n"), 3072},
		{ProfileImageOrSVG, "logo.svg", []byte(cleanIconSVG), SVGMaxBytes + 1},
		{ProfileImageOrSVG, "logo.svg", scriptSVGBytes(), SVGMaxBytes + 1},
		{ProfileImageOrSVG, "logo.svg", oversizedSVG, 3072 + SVGMaxBytes + 1},
		{ProfileImageOrSVG, "photo.png", large, 3072},
	}
	for _, tc := range cases {
		file := &countingReadSeeker{Reader: bytes.NewReader(tc.content)}
		got := DefaultPolicy().CheckReader(tc.profile, tc.name, file)
		want := DefaultPolicy().Check(tc.profile, tc.name, tc.content)
		gotRejection, _ := AsRejection(got)
		wantRejection, _ := AsRejection(want)
		if want == nil {
			require.NoError(t, got, tc.name)
		} else {
			require.NotNil(t, gotRejection, "%s: %v", tc.name, got)
			assert.Equal(t, wantRejection.Reason, gotRejection.Reason, tc.name)
		}
		assert.LessOrEqual(t, file.read, tc.limit, tc.name)
		assert.Equal(t, len(tc.content), file.Len(), "%s: rewound", tc.name)
	}
}

func TestRejectionMatchesAvatarError(t *testing.T) {
	t.Parallel()
	err := DefaultPolicy().Check(ProfileRasterImage, "me.pdf", pdfBytes())
	require.ErrorIs(t, err, ErrAvatarType)
	require.NotErrorIs(t, DefaultPolicy().Check(ProfilePublic, "a.exe", peBytes()), ErrAvatarType)
	require.NotErrorIs(t, errors.New("other"), ErrTypeRejected)
}

func TestProfiles(t *testing.T) {
	t.Parallel()
	for _, p := range []Profile{ProfilePublic, ProfileRasterImage, ProfileImageOrSVG} {
		parsed, ok := ParseProfile(string(p))
		assert.True(t, ok)
		assert.Equal(t, p, parsed)
		assert.True(t, p.PublicSafe())
	}
	assert.False(t, ProfilePrivate.PublicSafe())
	assert.False(t, ProfileDefault.PublicSafe())
	_, ok := ParseProfile("anything")
	assert.False(t, ok)
	assert.Contains(t, ProfileImageOrSVG.Accept(), ".svg")
	assert.NotContains(t, ProfileRasterImage.Accept(), "svg")
	assert.Equal(t, AvatarAccept, ProfileRasterImage.Accept())
	for _, accept := range []string{ProfileRasterImage.Accept(), ProfileImageOrSVG.Accept()} {
		values := strings.Split(accept, ",")
		assert.Contains(t, values, ".apng")
		assert.Contains(t, values, "image/apng")
	}
}

// Every sniffed type the rules name must be one the detector produces, or the
// entry would never match.
func TestPolicyDetectorNamesExist(t *testing.T) {
	t.Parallel()
	for _, set := range []map[string]bool{executableContent, markupContent} {
		for name := range set {
			assert.NotNil(t, mimetype.Lookup(name), name)
		}
	}
	for ext, types := range imageExtensionTypes {
		for _, name := range types {
			assert.NotNil(t, mimetype.Lookup(name), "%s: %s", ext, name)
		}
	}
}

func TestPolicyCheck_ArchivesAndInstallers(t *testing.T) {
	t.Parallel()
	var jar bytes.Buffer
	zw := zip.NewWriter(&jar)
	w, err := zw.Create("META-INF/MANIFEST.MF")
	require.NoError(t, err)
	_, _ = w.Write([]byte("Manifest-Version: 1.0\nMain-Class: Main\n"))
	require.NoError(t, zw.Close())
	requireReason(t, DefaultPolicy().Check(ProfilePublic, "report.zip", jar.Bytes()), RejectExecutableContent)
	requireReason(t, DefaultPolicy().Check(ProfilePublic, "report.pdf", jar.Bytes()), RejectExecutableContent)

	// An MSI is an OLE compound file whose root entry names the installer class.
	msi := make([]byte, 2048)
	copy(msi, []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1})
	copy(msi[592:], []byte{0x84, 0x10, 0x0C, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46})
	if mimetype.Detect(msi).Is("application/x-ms-installer") {
		requireReason(t, DefaultPolicy().Check(ProfilePublic, "setup.pdf", msi), RejectExecutableContent)
	} else {
		t.Logf("synthetic MSI sniffed as %s; MSI by content is covered by the detector name test only", mimetype.Detect(msi))
	}
}
