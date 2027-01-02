package upload

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"path"
	"strings"
	"unicode"

	"github.com/gabriel-vasile/mimetype"
	"github.com/iota-uz/go-i18n/v2/i18n"

	"github.com/iota-uz/iota-sdk/pkg/intl"
)

// Profile names what an upload field accepts. The server enforces it; the
// browser accept attribute is derived from it (Profile.Accept).
type Profile string

const (
	// ProfileDefault lets the upload service choose: ProfilePublic for the
	// public uploads root, ProfilePrivate for CreatePrivate.
	ProfileDefault Profile = ""
	// ProfilePublic refuses executables and scripts, active markup (HTML,
	// XHTML, SVG, XML, JavaScript) and files named as raster images whose
	// content is not one.
	ProfilePublic Profile = "public"
	// ProfilePrivate refuses executables and scripts. Markup is accepted
	// unless PolicyOptions.PrivateRefusesMarkup is set, since files in the
	// private namespace are never served anonymously.
	ProfilePrivate Profile = "private"
	// ProfileRasterImage accepts only PNG, JPEG, GIF and WebP whose extension
	// agrees with the content (avatars).
	ProfileRasterImage Profile = "raster-image"
	// ProfileImageOrSVG accepts what ProfileRasterImage accepts plus an SVG
	// named .svg that passes CheckSVG (logos and icons).
	ProfileImageOrSVG Profile = "image-or-svg"
)

// ParseProfile returns the profile a name denotes.
func ParseProfile(name string) (Profile, bool) {
	switch p := Profile(strings.ToLower(strings.TrimSpace(name))); p {
	case ProfilePublic, ProfilePrivate, ProfileRasterImage, ProfileImageOrSVG:
		return p, true
	case ProfileDefault:
	}
	return ProfileDefault, false
}

// PublicSafe reports whether files accepted under the profile may be stored in
// the public uploads root. Only such profiles may be selected by a client.
func (p Profile) PublicSafe() bool {
	return p == ProfilePublic || p == ProfileRasterImage || p == ProfileImageOrSVG
}

// Accept is the value for the accept attribute of a file input of the
// profile; empty means any file.
func (p Profile) Accept() string {
	switch p {
	case ProfileRasterImage:
		return rasterAccept
	case ProfileImageOrSVG:
		return rasterAccept + ",.svg,image/svg+xml"
	case ProfileDefault, ProfilePublic, ProfilePrivate:
	}
	return ""
}

// RejectReason is a stable machine-readable code for why a file was refused.
type RejectReason string

const (
	RejectInvalidName         RejectReason = "invalid_name"
	RejectExecutableExtension RejectReason = "executable_extension"
	RejectDoubleExtension     RejectReason = "double_extension"
	RejectExecutableContent   RejectReason = "executable_content"
	RejectMarkup              RejectReason = "markup"
	RejectImageMismatch       RejectReason = "image_content_mismatch"
	RejectExtensionNotAllowed RejectReason = "extension_not_allowed"
	RejectNotRasterImage      RejectReason = "not_raster_image"
	// RejectSVGUnsafe: the SVG carries script, an event handler, a link to
	// another resource, a DOCTYPE other than the public SVG one, or an element
	// outside the allowed set.
	RejectSVGUnsafe RejectReason = "svg_unsafe"
	// RejectSVGMalformed: not a well-formed UTF-8/UTF-16 SVG document.
	RejectSVGMalformed RejectReason = "svg_malformed"
	// RejectSVGTooLarge: over the size, depth or token limit.
	RejectSVGTooLarge RejectReason = "svg_too_large"
	// RejectWrongTenant: the upload assigned to a field belongs to another
	// tenant. The upload service does not return it: it answers such an upload
	// as one that does not exist.
	RejectWrongTenant RejectReason = "wrong_tenant"
	// RejectInvalidSlug: the slug is not a plain name (see ValidateSlug).
	RejectInvalidSlug RejectReason = "invalid_slug"
)

// RejectionCode is the code JSON and GraphQL callers receive with a refusal.
const RejectionCode = "UPLOAD_TYPE_REJECTED"

// ErrTypeRejected matches every *RejectionError with errors.Is.
var ErrTypeRejected = errors.New("upload type rejected")

// RejectionError is the error a refused upload yields. It never carries file
// content: Rule names the check that refused it, for logs.
type RejectionError struct {
	FileName string
	Profile  Profile
	Reason   RejectReason
	Rule     string
}

func (r *RejectionError) Error() string {
	msg := "upload rejected: " + string(r.Reason)
	if r.Rule != "" {
		msg += " (" + r.Rule + ")"
	}
	return msg
}

// Is matches ErrTypeRejected, and ErrAvatarType for raster-image refusals.
func (r *RejectionError) Is(target error) bool {
	return target == ErrTypeRejected || (target == ErrAvatarType && r.Profile == ProfileRasterImage)
}

// RefusalReason is the reason code, for callers that recognise a refusal
// without importing this package (the automation connectors' Refusal).
func (r *RejectionError) RefusalReason() string { return string(r.Reason) }

// AsRejection returns the *RejectionError in err's chain.
func AsRejection(err error) (*RejectionError, bool) {
	var r *RejectionError
	if errors.As(err, &r) {
		return r, true
	}
	return nil, false
}

// LogFileName is the file name quoted and bounded for a log line.
func (r *RejectionError) LogFileName() string {
	name := r.FileName
	if len(name) > 128 {
		name = name[:128]
	}
	return name
}

var rejectionFallbacks = map[string]string{
	"UploadPolicy.Refused":      "This file type cannot be uploaded.",
	"UploadPolicy.NotImage":     "The file must be a PNG, JPEG, GIF or WebP image.",
	"UploadPolicy.NotImageSVG":  "The file must be a PNG, JPEG, GIF or WebP image or an SVG.",
	"UploadPolicy.SVGUnsafe":    "This SVG contains scripts, links or elements that are not allowed. Export it as a plain SVG.",
	"UploadPolicy.SVGMalformed": "This file is not a valid SVG image.",
	"UploadPolicy.SVGTooLarge":  "This SVG is too large or too complex.",
	"UploadPolicy.InvalidSlug":  "The slug may contain only Latin letters, digits, '-' and '_' (at most 128).",
}

// MessageKey is the translation key of the message shown for the refusal.
func (r *RejectionError) MessageKey() string {
	switch r.Reason {
	case RejectSVGUnsafe:
		return "UploadPolicy.SVGUnsafe"
	case RejectSVGMalformed:
		return "UploadPolicy.SVGMalformed"
	case RejectSVGTooLarge:
		return "UploadPolicy.SVGTooLarge"
	case RejectWrongTenant:
		return "UploadPolicy.Refused"
	case RejectInvalidSlug:
		return "UploadPolicy.InvalidSlug"
	case RejectInvalidName, RejectExecutableExtension, RejectDoubleExtension, RejectExecutableContent,
		RejectMarkup, RejectImageMismatch, RejectExtensionNotAllowed, RejectNotRasterImage:
	}
	switch r.Profile {
	case ProfileRasterImage:
		return "UploadPolicy.NotImage"
	case ProfileImageOrSVG:
		return "UploadPolicy.NotImageSVG"
	case ProfileDefault, ProfilePublic, ProfilePrivate:
	}
	return "UploadPolicy.Refused"
}

// Message is the refusal translated for the request's locale, with an
// English fallback when no localizer or translation is available.
func (r *RejectionError) Message(ctx context.Context) string {
	key := r.MessageKey()
	if localizer, ok := intl.UseLocalizer(ctx); ok {
		if msg, err := localizer.Localize(&i18n.LocalizeConfig{MessageID: key}); err == nil && msg != "" {
			return msg
		}
	}
	return rejectionFallbacks[key]
}

// PolicyOptions adjust the built-in rules. The zero value is the default:
// denylist plus content checks, markup accepted in the private namespace.
type PolicyOptions struct {
	// AllowedExtensions, when non-empty, turns ProfilePublic and
	// ProfilePrivate into a strict allowlist: a file's final extension must be
	// listed. All other checks still apply. In every list an entry may hold
	// several comma-separated extensions, with or without the dot.
	AllowedExtensions []string
	// DeniedExtensions are refused under every profile, in addition to the
	// built-in executable extensions.
	DeniedExtensions []string
	// PermittedExtensions are removed from the built-in executable and markup
	// extension lists. A file whose final extension is permitted is also not
	// refused as markup by its content. Executable content (PE, ELF, Mach-O,
	// shebang scripts, ...) is refused regardless.
	PermittedExtensions []string
	// PrivateRefusesMarkup makes ProfilePrivate refuse markup (HTML, SVG,
	// XML, ...) as ProfilePublic does.
	PrivateRefusesMarkup bool
}

// Policy decides which uploaded files are stored. Build it with NewPolicy or
// DefaultPolicy; the zero value behaves as DefaultPolicy.
type Policy struct {
	allowed              map[string]bool
	denied               map[string]bool
	permitted            map[string]bool
	privateRefusesMarkup bool
}

// DefaultPolicy is the SDK default: denylist plus content checks, markup
// accepted in the private namespace.
func DefaultPolicy() Policy {
	return NewPolicy(PolicyOptions{
		AllowedExtensions:    nil,
		DeniedExtensions:     nil,
		PermittedExtensions:  nil,
		PrivateRefusesMarkup: false,
	})
}

func NewPolicy(opts PolicyOptions) Policy {
	return Policy{
		allowed:              normalizedExtensionSet(opts.AllowedExtensions),
		denied:               normalizedExtensionSet(opts.DeniedExtensions),
		permitted:            normalizedExtensionSet(opts.PermittedExtensions),
		privateRefusesMarkup: opts.PrivateRefusesMarkup,
	}
}

// Check decides whether a file may be stored under profile. content is the
// whole file (the SVG check reads all of it; the other checks the first
// bytes). ProfileDefault is checked as ProfilePublic. The client-declared
// Content-Type is never consulted.
func (p Policy) Check(profile Profile, fileName string, content []byte) error {
	return p.check(profile, fileName, mimetype.Detect(content), content, true)
}

// CheckReader checks a seekable file and rewinds it, as Check would. It reads
// only what the checks read: the content-type detector's prefix, or at most
// SVGMaxBytes+1 bytes of an SVG that ProfileImageOrSVG verifies.
func (p Policy) CheckReader(profile Profile, fileName string, file io.ReadSeeker) error {
	var prefix bytes.Buffer
	detected, err := mimetype.DetectReader(io.TeeReader(file, &prefix))
	if err != nil {
		return err
	}
	content := prefix.Bytes()
	if final, _, ok := uploadExtensions(fileName); ok && profile == ProfileImageOrSVG && final == "svg" {
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if content, err = io.ReadAll(io.LimitReader(file, SVGMaxBytes+1)); err != nil {
			return err
		}
		detected = mimetype.Detect(content)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return p.check(profile, fileName, detected, content, true)
}

// CheckServed checks a stored upload against profile by the base name of its
// stored path, the name it is served under, and its content. An upload reused
// for new content of the same bytes is checked this way: the name the new
// content arrives with is checked separately, and the earlier display name
// does not decide.
func (p Policy) CheckServed(profile Profile, file Upload, content []byte) error {
	detected, haveContent := file.Mimetype(), content != nil
	if haveContent {
		detected = mimetype.Detect(content)
	}
	return p.check(profile, path.Base(LayoutPath(file.Path())), detected, content, haveContent)
}

// CheckStored checks a stored upload against profile, by its original name
// and its stored path. Without content (nil) the type sniffed when the upload
// was stored is used, which suffices for every rule except the SVG check: an
// SVG is refused unless its content is given.
func (p Policy) CheckStored(profile Profile, file Upload, content []byte) error {
	detected, haveContent := file.Mimetype(), content != nil
	if haveContent {
		detected = mimetype.Detect(content)
	}
	if err := p.check(profile, file.Name(), detected, content, haveContent); err != nil {
		return err
	}
	return p.check(profile, path.Base(LayoutPath(file.Path())), detected, content, haveContent)
}

func (p Policy) check(profile Profile, fileName string, detected *mimetype.MIME, content []byte, haveContent bool) error {
	if profile == ProfileDefault {
		profile = ProfilePublic
	}
	reject := func(reason RejectReason, rule string) error {
		return &RejectionError{FileName: fileName, Profile: profile, Reason: reason, Rule: rule}
	}
	final, inner, ok := uploadExtensions(fileName)
	if !ok {
		return reject(RejectInvalidName, "control character in name")
	}
	if p.denied[final] || (executableExtensions[final] && !p.permitted[final]) {
		return reject(RejectExecutableExtension, "extension ."+final)
	}
	for _, ext := range inner {
		if p.denied[ext] || (executableExtensions[ext] && !innerOnlyFinal[ext] && !p.permitted[ext]) {
			return reject(RejectDoubleExtension, "inner extension ."+ext)
		}
	}
	if isShebang(content) || mimeMatches(detected, executableContent) {
		return reject(RejectExecutableContent, "content "+mediaType(detected))
	}
	switch profile {
	case ProfileRasterImage:
		if !rasterTypes[final] || !mimeIn(detected, imageExtensionTypes[final]) {
			return reject(RejectNotRasterImage, "raster image required")
		}
		return nil
	case ProfileImageOrSVG:
		if final == "svg" {
			if !haveContent {
				return reject(RejectSVGUnsafe, "SVG not verified")
			}
			if r := CheckSVG(fileName, bytes.NewReader(content)); r != nil {
				r.Profile = profile
				return r
			}
			return nil
		}
		if !rasterTypes[final] || !mimeIn(detected, imageExtensionTypes[final]) {
			return reject(RejectNotRasterImage, "raster image or SVG required")
		}
		return nil
	case ProfileDefault, ProfilePublic, ProfilePrivate:
	}
	if len(p.allowed) > 0 && !p.allowed[final] {
		return reject(RejectExtensionNotAllowed, "extension ."+final+" not in allowlist")
	}
	refusesMarkup := profile == ProfilePublic || (profile == ProfilePrivate && p.privateRefusesMarkup)
	if refusesMarkup && !p.permitted[final] {
		if markupExtensions[final] {
			return reject(RejectMarkup, "extension ."+final)
		}
		if mimeMatches(detected, markupContent) {
			return reject(RejectMarkup, "content "+mediaType(detected))
		}
	}
	// Any raster image behind any raster extension is fine (cameras and
	// editors mislabel PNG/JPEG/HEIC); content that is no raster image is not.
	if _, claimsImage := imageExtensionTypes[final]; claimsImage && !isRasterImage(detected) {
		return reject(RejectImageMismatch, "named ."+final+", content "+mediaType(detected))
	}
	return nil
}

// rasterAccept is the accept value of ProfileRasterImage.
const rasterAccept = ".png,.apng,.jpg,.jpeg,.gif,.webp,image/png,image/apng,image/jpeg,image/gif,image/webp"

// rasterTypes are the final extensions ProfileRasterImage accepts.
var rasterTypes = extensionSet("png", "apng", "jpg", "jpeg", "jpe", "jfif", "gif", "webp")

// executableExtensions are programs, installers and server-side or shell scripts.
var executableExtensions = extensionSet(
	"exe", "dll", "msi", "msp", "msix", "appx", "bat", "cmd", "com", "scr", "pif", "cpl", "msc",
	"ps1", "psm1", "psd1", "vbs", "vbe", "js", "jse", "mjs", "cjs", "wsf", "wsh", "hta",
	"lnk", "reg", "inf", "scf", "gadget", "application",
	"jar", "class", "war", "ear", "sh", "bash", "zsh", "csh", "ksh", "run", "elf", "so",
	"dylib", "app", "command", "apk",
	"php", "php3", "php4", "php5", "php7", "php8", "phtml", "phar", "pht", "phps",
	"jsp", "jspx", "asp", "aspx", "asa", "asax", "ascx", "ashx", "asmx",
	"py", "pyc", "pyw", "rb", "pl", "pm", "cgi", "lua", "tcl",
	"htaccess", "htpasswd",
)

// innerOnlyFinal are executable extensions that are also ordinary words or
// domains inside file names ("user@mail.com.pdf", "business.class.pdf"):
// refused only as the final extension.
var innerOnlyFinal = extensionSet(
	"com", "app", "application", "class", "run", "command", "so", "pm", "pl", "reg", "inf", "bin",
)

// markupExtensions are documents a browser renders with script.
var markupExtensions = extensionSet(
	"html", "htm", "shtml", "xhtml", "xht", "mht", "mhtml", "svg", "svgz", "xml", "xsl", "xslt",
)

// executableContent are sniffed types that run as programs whatever the file
// is called. Shell scripts, which the detector reports as text, are caught by
// their "#!" prefix.
var executableContent = map[string]bool{
	"application/vnd.microsoft.portable-executable": true,
	"application/x-elf":                             true,
	"application/x-executable":                      true,
	"application/x-sharedlib":                       true,
	"application/x-object":                          true,
	"application/x-mach-binary":                     true,
	"application/x-ms-installer":                    true,
	"application/x-ms-shortcut":                     true,
	"application/jar":                               true,
	"application/x-java-applet":                     true,
	"text/x-php":                                    true,
	"text/x-python":                                 true,
	"text/x-perl":                                   true,
	"text/x-lua":                                    true,
	"text/x-tcl":                                    true,
}

// markupContent are sniffed types a browser would run. A detected type
// matches when it or any parent is listed, so every XML dialect falls under
// text/xml.
var markupContent = map[string]bool{
	"text/html":       true,
	"image/svg+xml":   true,
	"text/xml":        true,
	"text/javascript": true,
}

// imageExtensionTypes maps extensions that claim a raster image to the
// sniffed types that may sit behind them.
var imageExtensionTypes = map[string][]string{
	"png":  {"image/png", "image/vnd.mozilla.apng"},
	"apng": {"image/vnd.mozilla.apng", "image/png"},
	"jpg":  {"image/jpeg"},
	"jpeg": {"image/jpeg"},
	"jpe":  {"image/jpeg"},
	"jfif": {"image/jpeg"},
	"gif":  {"image/gif"},
	"webp": {"image/webp"},
	"bmp":  {"image/bmp"},
	"tif":  {"image/tiff"},
	"tiff": {"image/tiff"},
	"heic": {"image/heic", "image/heic-sequence", "image/heif", "image/heif-sequence"},
	"heif": {"image/heif", "image/heif-sequence", "image/heic", "image/heic-sequence"},
	"avif": {"image/avif"},
	"ico":  {"image/x-icon"},
}

// uploadExtensions returns the final and inner extensions of a client file
// name, lower-cased, without the trailing dots and spaces Windows ignores.
// ok is false for names with control characters.
func uploadExtensions(fileName string) (string, []string, bool) {
	for _, r := range fileName {
		if unicode.IsControl(r) {
			return "", nil, false
		}
	}
	name := strings.ReplaceAll(fileName, `\`, "/")
	name = path.Base("/" + name)
	name = strings.ToLower(strings.TrimRight(name, ". "))
	if name == "" || name == "/" {
		return "", nil, true
	}
	segments := strings.Split(name, ".")
	if len(segments) < 2 {
		return "", nil, true
	}
	exts := segments[1:]
	for i := range exts {
		exts[i] = strings.TrimSpace(exts[i])
	}
	return exts[len(exts)-1], exts[:len(exts)-1], true
}

func extensionSet(exts ...string) map[string]bool {
	set := make(map[string]bool, len(exts))
	for _, ext := range exts {
		set[ext] = true
	}
	return set
}

func normalizedExtensionSet(exts []string) map[string]bool {
	set := make(map[string]bool, len(exts))
	for _, entry := range exts {
		for _, ext := range strings.Split(entry, ",") {
			ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
			if ext != "" {
				set[ext] = true
			}
		}
	}
	return set
}

func isRasterImage(detected *mimetype.MIME) bool {
	for _, types := range imageExtensionTypes {
		if mimeIn(detected, types) {
			return true
		}
	}
	return false
}

func isShebang(head []byte) bool {
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	return bytes.HasPrefix(head, []byte("#!"))
}

func mimeMatches(detected *mimetype.MIME, set map[string]bool) bool {
	for m := detected; m != nil; m = m.Parent() {
		if set[mediaType(m)] {
			return true
		}
	}
	return false
}

func mediaType(m *mimetype.MIME) string {
	if m == nil {
		return ""
	}
	t, _, err := mime.ParseMediaType(m.String())
	if err != nil {
		return m.String()
	}
	return t
}

func mimeIn(detected *mimetype.MIME, types []string) bool {
	if detected == nil {
		return false
	}
	for _, t := range types {
		if detected.Is(t) {
			return true
		}
	}
	return false
}

func isSlugByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
}

// SlugMaxLength bounds a caller-chosen slug.
const SlugMaxLength = 128

// ValidateSlug refuses a caller-chosen slug that is not a plain name: only
// ASCII letters, digits, '-' and '_', at most SlugMaxLength bytes. The slug
// becomes the stored file's base name, so a separator, a dot or a traversal
// would choose the stored extension or a path outside the uploads root. An
// empty slug is valid: the content hash is used.
func ValidateSlug(slug string) error {
	if len(slug) > SlugMaxLength {
		return &RejectionError{FileName: "", Profile: ProfileDefault, Reason: RejectInvalidSlug, Rule: "slug longer than 128"}
	}
	for i := 0; i < len(slug); i++ {
		if !isSlugByte(slug[i]) {
			return &RejectionError{FileName: "", Profile: ProfileDefault, Reason: RejectInvalidSlug, Rule: "slug character"}
		}
	}
	return nil
}
