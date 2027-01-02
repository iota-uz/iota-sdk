# Upload policy

Every file stored through `services.UploadService` (`Create`, `CreateMany`,
`CreateKeeping`, `CreatePrivate`) is checked by an acceptance policy before
anything is written. The SDK's upload routes (`POST /uploads`,
`POST /uploads/avatar`, `POST /api/uploads`) and the GraphQL mutations
`uploadFile` and `uploadFileWithSlug` go through the service, and so does any
consumer module that calls it directly. Files of the public uploads root are
served with protective headers.

Who may upload:

| Entry point | Signed-in user | Authorizer |
| --- | --- | --- |
| `POST /uploads` | required, `401` otherwise | `CanUploadFile` of `core.ModuleOptions.UploadsAuthorizer`, when set; `403` on refusal |
| `POST /uploads/avatar` | required, `401` otherwise | not asked: every user may change their own picture |
| `POST /api/uploads` | not required by itself | `CanUploadFile`, or `CanUploadFileWithSlug` for a request with a slug, of the same authorizer; `403` on refusal. Without one the default authorizer allows every upload without a slug |
| GraphQL `uploadFile` | not required by itself | `CanUploadFile` of the GraphQL resolver's own authorizer, set with `controllers.WithResolverOptions(graph.WithUploadsAuthorizer(...))`, not `core.ModuleOptions.UploadsAuthorizer` |
| GraphQL `uploadFileWithSlug` | required | `CanUploadFileWithSlug` of the same GraphQL authorizer |

`POST /api/uploads` exists only in an application that sets
`core.ModuleOptions.UploadsAuthorizer` or `DefaultTenantID`. Public uploads
belong there, not on the form routes. An anonymous request needs a tenant, from
`DefaultTenantID` or a middleware of the application, and a custom authorizer
that allows it. The route answers with JSON, while the
`UploadInput` widget expects the HTML of the form route, so a public page sends
the file with its own script.

The types live in `modules/core/domain/entities/upload` (`policy.go`,
`policy_svg.go`).

## Rules

Checks use the file name and the content sniffed with
`gabriel-vasile/mimetype`, the detector the service stores `Mimetype` with. A
client-declared `Content-Type` is never consulted.

Refused under every profile:

- executables and scripts by final extension (`exe dll msi bat cmd com scr ps1
  vbs js jar sh php phtml jsp asp aspx py rb pl cgi htaccess` and others);
- the same extensions hidden inside a name (`photo.php.jpg`). Segments that are
  also ordinary words or domains (`com`, `class`, `application`, `pl`, ...) are
  refused only as the final extension, so `user@mail.com.pdf` and
  `business.class.pdf` pass;
- executable content whatever the name: PE, ELF, Mach-O, MSI, JAR, shortcuts,
  PHP/Python/Perl/Lua/Tcl/shell sniffed as such, and any `#!` script;
- names with control characters.

The stored file's name is checked as well as the display name: it is
`<tenant id>-<slug><extension of the name>` ([Stored files](#stored-files)),
and with no slug the slug is the content hash.

A caller-chosen slug (`CreateDTO.Slug`) must be ASCII letters, digits, `-` and
`_`, at most 128 bytes (`upload.ValidateSlug`); anything else (a dot, a
separator, `..`) is refused with `invalid_slug` before anything is stored, by
every `Create*` call and by `Check`. The HTTP and GraphQL entry points already
validate the DTO with the same rule (`CreateDTO.Ok`), so a slug such as
`brand-logo_v2` is accepted there too. Code that builds slugs must keep to the same
rule: `automations/services.NewPrivateAttachments` appends 40 hex digits to its
`slugPrefix`, so a prefix of more than 88 bytes or with a `.`, `:` or a
separator makes every `Save` fail with `invalid_slug` (the SDK's own prefix,
`emailattachment`, passes). The filesystem storage also refuses to write,
rename or delete a path outside the uploads root
(`persistence.ErrPathOutsideUploadsRoot`). The check is lexical first, then
resolves the symlinks of the deepest existing ancestor directory against the
resolved root, so a symlinked directory inside the root that points outside it
does not carry a write out; `Save` also refuses a symlink as the final
component (and opens with `O_NOFOLLOW` on Unix). Rename and delete act on a
final symlink itself, not its target. The check and the operation are separate
steps: a process that can replace directories inside the uploads root between
them is outside this guarantee, so keep the root writable only by the
application. Reads are not confined, so records stored under an earlier
uploads root stay readable.

Content that byte-matches an upload the tenant already has resolves to that
upload, for `Create`, `CreateKeeping` and `CreateMany`. `CreatePrivate` does
not deduplicate by content, only by its deterministic slug. The content hash is
unique per tenant, so storing the same bytes under a second private slug fails
with a unique violation when the first upload has a SHA-256. `CreateMany` checks every file, and every upload it would
resolve to, before it stores the first one: it replays what `Create` does to
the earlier files of the batch (new uploads, a slug moved to an upload of the
same content, a holder overwritten) without storing anything, so each file is
checked against the uploads as they will stand when it is created. It is checked by the name it arrives with and by the path the existing
upload is served from (`Policy.CheckServed`), not by the existing upload's
display name, which the record keeps: other references show that name. An
existing upload whose stored extension the profile refuses (for example an
extensionless file for a raster-image field) is still refused.

"The same content" means the same bytes, see [Content identity](#content-identity).

Refused on public uploads: active markup, by extension and by content (HTML,
XHTML, SVG, XML and every XML dialect, JavaScript).

A file named as a raster image (`png jpg jpeg gif webp bmp tiff heic avif ico`)
must contain a raster image. One raster type under another raster extension
(PNG bytes in `photo.jpg`) is accepted.

## Content identity

`Upload.Hash()` of a new upload is the lower-case hex SHA-256 of its content
(`upload.ContentHash`), and so is its default slug. A tenant has one upload per
hash. The same value is the `hash` field of `POST /api/uploads` and of the
GraphQL uploads, and what `upload.FindParams.Hash` is compared with: a client
that stores or compares these hashes sees 64 characters for new uploads and 32
for older ones.

Uploads stored by releases that used MD5 keep their hash, slug and path, and
stay readable; there is no migration. When their content is uploaded again,
`Create`, `CreateKeeping`, `CreateMany` and `AdoptLocalFile` return the existing
upload, as for a new one. `CreatePrivate` and `AdoptLocalFilePrivate` return the
private upload under the same slug; without a slug they also look for the
default slug of those releases, the MD5, in the same private namespace.

The MD5 only finds the candidate: the stored file is read and compared with
SHA-256. The record keeps its MD5, so its file is read again each time the same
content is uploaded. If the bytes differ, the file is gone, or it is in an
object store or a bucket the deployment is not configured for, the candidate is
not used: the content gets an upload of its own, or `ErrUploadSlugConflict` when
a call that does not replace slugs names the candidate's slug. Any other read
error fails the call, which can be repeated.

A store that answers "access denied" for a missing object, as S3 does without
the permission to list the bucket, looks like such an error: grant the upload
credentials `s3:ListBucket`.

Calls that store a public file (`Create`, `CreateKeeping`, `CreateMany` and
`AdoptLocalFile`) prefer a public upload when the tenant has the content both
publicly and privately. They do not use a private upload with an MD5, unless the
call names its slug: the content gets a public upload of its own. A private
upload with a SHA-256 is returned as it is, because the hash is unique per
tenant; if the call would have to give it the slug of another upload, it fails
with `ErrUploadSlugConflict`. The address of a private upload is not served
publicly, see [Stored files](#stored-files).

For the same reason `CreatePrivate` and `AdoptLocalFilePrivate` cannot store a
content again that the tenant has only as a public upload with a SHA-256. They
fail with `ErrUploadSlugConflict` if the slug is the one the public upload has,
which without a slug is its default slug; otherwise the insert fails with a
unique violation. A public upload with an MD5 is an obstacle only if the call
names its slug: otherwise the content gets a private upload of its own.

When an upload takes the slug of another one whose file is gone, the other one
still gives the slug up. If the file is in an object store or a bucket the
deployment is not configured for, the other one gives the slug up too and keeps
its path.

When the file of an upload with an MD5 is gone and the same content arrives
under its slug in a call that does not replace slugs, such as `CreatePrivate`,
the bytes are written to the path of the upload, and the upload is returned. The
same goes for the default slug of those releases in a private call without one.
A file that is there but damaged is not repaired: its content differs, so the
slug is a conflict.

To look for a stored upload by content, call
`UploadService.GetByContent(ctx, reader)`. It finds uploads of both kinds with
the same comparison and returns `persistence.ErrUploadNotFound` otherwise.

Code that computes an MD5 itself has to change:

```go
// before: finds nothing for uploads stored from this release on
sum := md5.Sum(content)
existing, err := uploads.GetByHash(ctx, hex.EncodeToString(sum[:]))

// after
existing, err := uploads.GetByContent(ctx, bytes.NewReader(content))
```

The same goes for code that compares `Upload.Hash()` with its own MD5, or
expects a hash or a default slug of 32 characters: use `upload.ContentHash`, and
allow 64. `UploadService.GetByHash` is deprecated; for a hash read from an
upload use `GetPaginated` with `FindParams.Hash`.

Releases that use MD5 do not recognize a SHA-256 hash. While both run during a
rolling deployment, and after a rollback, the older one answers
`ErrUploadSlugConflict` for a private file under a fixed slug that the newer one
stored, and a content uploaded publicly to both can get two uploads. Keep the
overlap short.

## Stored files

An upload of one tenant never replaces, moves or removes the stored file of an
upload of another tenant. This holds for every `Create*` and `AdoptLocalFile*`
call, resumable uploads included, on the filesystem and on S3, for public and
private files:

- A new file is stored as `<tenant id>-<slug><extension>` in the uploads
  directory of the call (`upload.StoredFileName`), so two tenants never get the
  same path. An extension of more than 64 bytes is left out of the stored name.
  The address of a new public file therefore contains the UUID of the tenant.
- Before the service writes, renames or removes a stored file it asks the
  repository whether another upload, of any tenant, has that path. It does not
  write there: the call fails with `services.ErrUploadPathInUse`, or the content
  goes to the tenant's own path. A file that several uploads are stored at is
  copied instead of renamed.
- The check compares paths as text, in their relative and absolute forms. It
  does not resolve symbolic links, so do not reach one uploads directory under
  two names.
- `UploadService.Delete` deletes the record and leaves the file.

The guarantee holds once every running instance has this release. Files stored by
earlier releases keep their path and URL, and no file is moved.
Replacing the content of an upload keeps its path, unless the extension or the
directory changes or another upload has the same path. When an upload takes the
slug of another one, both files stay in the directories they are in.

A tenant has one upload per content hash, so a call that stores a public file can
return a private upload of the same content ([Content identity](#content-identity)):
it stays private, and its address is not served publicly. Check the result with
`UploadService.DownloadableByRoute(upload.Path())` before publishing its
address. Such a call never gives the slug of another upload to a private one: it
fails with `ErrUploadSlugConflict`, and nothing changes.

Private files have to be stored below `uploadsconfig.Config.PrivatePath()`, and
the uploads root has to be written the same way, relative or absolute, as in the
stored paths. A file kept elsewhere is not recognized as private.

Take the path of a file from `Upload.Path()` and its address from
`Upload.URL()`; do not build them from the slug.

`upload.PathUsageRepository` is the optional interface behind the path check,
and the repository of the SDK implements it. A custom `upload.Repository` should
implement it too: without it the tenant in the file name still separates new
files, but the service cannot tell whether another upload has a path. It then
writes replaced content to the tenant's own path and copies instead of renaming,
which leaves the old file behind.

A custom `upload.Storage` over an object store should implement
`upload.CopyingStorage`, which copies an object on the server. Without it the
service reads the source and writes the target.

The check reads `uploads` by `path`. Migration
`changes-1798888000-uploads-path-index.sql` adds the index `uploads_path_idx`
for it, without blocking writes. An application that keeps its own copies of the
SDK migrations has to add this one; without the index the check works, but
reads the whole table on every upload.

## Profiles

`upload.Profile` names what a field accepts. `CreateDTO.Profile` carries it to
the service.

| Profile | Accepts |
| --- | --- |
| `ProfileDefault` (`""`) | `ProfilePublic` for `Create*`, `ProfilePrivate` for `CreatePrivate` |
| `ProfilePublic` (`public`) | everything the rules above allow |
| `ProfilePrivate` (`private`) | as public, plus markup unless `PrivateRefusesMarkup` is set |
| `ProfileRasterImage` (`raster-image`) | PNG, JPEG, GIF, WebP whose extension agrees with the content |
| `ProfileImageOrSVG` (`image-or-svg`) | the raster images above, or an SVG named `.svg` that passes the SVG check |

The public root never stores a file under a profile that is not
`Profile.PublicSafe()` (public, raster-image, image-or-svg): `Create` with
`ProfilePrivate` is checked as `ProfilePublic`.

A refusal is a `*upload.RejectionError` (`errors.Is(err, upload.ErrTypeRejected)`;
raster-image refusals also match `upload.ErrAvatarType`). `Reason` is a stable
code (`executable_extension`, `double_extension`, `executable_content`,
`markup`, `image_content_mismatch`, `extension_not_allowed`,
`not_raster_image`, `svg_unsafe`, `svg_malformed`, `svg_too_large`,
`wrong_tenant`, `invalid_name`, `invalid_slug`). `RefusalReason()` returns it
for callers that do not import the package. `Message(ctx)` is the translated text
(`UploadPolicy.*` keys of the core locales). `Rule` names the check for logs;
it never quotes file content. The service logs one `upload refused` warning
with the reason, profile, rule and file name.

## Configuration

| Key (env) | Default | Effect |
| --- | --- | --- |
| `uploads.allowedextensions` (`UPLOADS_ALLOWEDEXTENSIONS`) | empty | non-empty: public and private uploads accept only these final extensions; every other rule still applies |
| `uploads.deniedextensions` (`UPLOADS_DENIEDEXTENSIONS`) | empty | refused under every profile, in addition to the built-in list |
| `uploads.permittedextensions` (`UPLOADS_PERMITTEDEXTENSIONS`) | empty | removed from the built-in executable and markup lists; a file with such a final extension is also not refused as markup by its content. Executable content is refused regardless |
| `uploads.privaterefusesmarkup` (`UPLOADS_PRIVATEREFUSESMARKUP`) | `false` | the private namespace refuses HTML, SVG and XML as the public root does |

Lists are comma-separated, with or without the dot. `NewConfiguredUploadService`
builds the policy from the configuration (`services.PolicyFromConfig`);
`UploadService.SetPolicy(upload.NewPolicy(...))` replaces it in code.

To keep accepting a markup type in the public root, permit it, for example
`UPLOADS_PERMITTEDEXTENSIONS=xml`. The file is still served as a sandboxed
attachment. Permitting `svg` skips the SVG check: prefer `ProfileImageOrSVG` on
the fields that need SVG. HTML that must be stored belongs in the private
namespace (`CreatePrivate`).

## Per-field profiles

An upload field declares its profile once; the server enforces it and the
browser `accept` attribute is derived from it.

```go
@components.UploadInput(&components.UploadInputProps{
	Name:    "BrandMarkID",
	Profile: upload.ProfileImageOrSVG, // Accept defaults to Profile.Accept()
})
```

The widget posts `_profile` with the file. `POST /uploads` honours a
`_profile` that is `PublicSafe`; any other value falls back to the field
defaults (`AvatarID` raster-image, `LogoID` and `LogoCompactID` image-or-svg)
and then to `public`. `POST /uploads/avatar` is always raster-image.
`POST /api/uploads` reads the optional `profile` form field the same way. A
GraphQL resolver or REST handler of a consumer sets `CreateDTO.Profile`.

The profile sent with the upload is a client hint. Where an upload id is
assigned to a typed field, the server checks the stored upload again:

- `UploadService.VerifyAssignable(ctx, tenantID, id, profile)` loads the
  upload of that tenant, re-reads the stored bytes and checks
  them and the stored path's name (not the display name), including the SVG
  check. An upload of another tenant is `persistence.ErrUploadNotFound`, the
  same answer as for an id that does not exist. The tenant logo page calls it for `LogoID` and
  `LogoCompactID` when the id changes.
- Avatars are checked by the user repository on create and update by the type
  sniffed when the upload was stored; an unchanged legacy avatar stays usable.

## Tenant scope

`upload.Repository` and the reads and `Delete` of `UploadService` work on the
uploads of the tenant in the context (`composables.WithTenantID`):

- an upload of another tenant is `persistence.ErrUploadNotFound`, for `GetByID`
  as for every other read;
- without a tenant every call fails with `composables.ErrNoTenantIDFound`.
  There is no unscoped read.

Requests that pass `middleware.ProvideUser` have a tenant. Code that runs
outside them (background handlers, scheduled jobs, CLI commands, public
endpoints) must take the tenant from the record it works on and set it before
it reads an upload:

```go
ctx = composables.WithTenantID(ctx, order.TenantID())
file, err := uploads.GetByID(ctx, order.FileID())
```

A record and the upload it references must belong to the same tenant. Before
upgrading, look for references that cross tenants: they now resolve to not
found.

```sql
SELECT o.id FROM orders o JOIN uploads u ON u.id = o.file_id
WHERE u.tenant_id IS DISTINCT FROM o.tenant_id;
```

The path-based calls (`Open`, `OpenReader`, `PresignGetURL`) do no
authorization: pass the path of an upload read through the repository.

## SVG check

`upload.CheckSVG` refuses, never rewrites. An SVG passes only when it is:

- a strict XML document (UTF-8, or UTF-16/UTF-8 with a BOM) with one `<svg>`
  root in the SVG namespace, at most 2 MiB, nesting depth 64, 200 000 tokens;
- made of icon and logo elements (shapes, text, gradients, patterns, masks,
  filters, `use`, `image`, `style`, animation) plus inert editor metadata
  namespaces; `script`, `foreignObject`, `a`, `iframe`, `embed`, `object`,
  `audio`, `video`, XHTML, MathML, XInclude and every other element are refused;
- free of `on*` attributes, `xml:base`, `src`, `action`, `formaction`, `data`,
  `codebase`;
- free of backslashes in attribute values, animation `to`/`from`/`values`/`by`
  included: presentation attributes are parsed as CSS, which decodes escapes
  in a function name (`fill="u\72l(...)"` is `url(...)`). Attributes of the
  inert editor namespaces are exempt, since editors write Windows paths there;
- linking only to `#id` with `href`/`xlink:href`, except an `<image>` with a
  base64 PNG, JPEG, GIF or WebP `data:` URI;
- free of `javascript:`, `vbscript:`, `livescript:`, `data:text/html`,
  `data:application/xhtml` and `data:image/svg` in any value after entity
  decoding, whitespace removal and case folding;
- styled without `@import`, `@namespace`, CSS escapes, `expression(`,
  `-moz-binding`, `behavior:`, `image-set(` or a `url()` outside the document;
  a `<style>` body is checked as one stylesheet, so `@im<![CDATA[port]]>` and
  `u<!-- -->rl(...)` are caught;
- without entity declarations or processing instructions other than the
  leading XML declaration;
- without animation elements whose `attributeName` is a link or an event
  handler.

The only DOCTYPE accepted is the public SVG 1.0 or 1.1 one, without an
internal subset, once, before the root:

```xml
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "http://www.w3.org/TR/2001/REC-SVG-20010904/DTD/svg10.dtd">
```

## Serving headers

The upload controller serves the public uploads root with:

| Content type | Headers |
| --- | --- |
| every `GET` or `HEAD` response of the file server | `X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`; any page `Content-Security-Policy(-Report-Only)` and `Reporting-Endpoints` removed |
| raster images, video, audio | inline, `Content-Security-Policy: sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'self'` |
| `application/pdf` | inline, `Content-Security-Policy: frame-ancestors 'self'` only (browsers refuse to render a sandboxed PDF) |
| everything else (HTML, SVG, XML, text, archives, ...) | `Content-Disposition: attachment`, `Content-Security-Policy: sandbox; default-src 'none'; frame-ancestors 'self'` |

Only `GET` and `HEAD` reach the files; any other method answers a plain-text
`405` with `Allow: GET, HEAD` and `X-Content-Type-Options: nosniff` only, and
no file content (`http.FileServer` ignores the method, so a cross-site form
`POST` would otherwise receive the file without these headers). CORS preflights
are answered by the CORS middleware before the handler.

Only pages of the same origin may frame a file. The BiChat artifact preview
frames PDFs from `<origin>/<uploads>/bichat/...`, built from the configured
HTTP origin; if that origin differs from the one the page is served on, the
preview frame is refused and the file opens through its download link.

The type is the one `http.FileServer` chose. A `304` and a multi-range answer
are classified by the extension; for a file without a known extension the
conditional and multi-range headers are dropped so the full response is
sniffed. A single range keeps its `206`.

The handler is the innermost writer, so its headers replace a page policy that
an outer middleware set before it. `pkg/middleware.CSP` skips the uploads
prefix and sends nothing there. The private namespace answers `404` on every
filesystem: the handler refuses a path with a segment that names the private
directory compared case-insensitively, with trailing dots and spaces and an
NTFS stream suffix (`:...`) removed, and refuses an opened file that is, or
lies in, the private directory by file identity once symlinks are resolved
(covering case folding, Windows short names and symlinked directories). A hard
link to a private file placed in the public root is served: only code that can
already write to the uploads root can make one. The
signed-in download route `GET /uploads/{id}` keeps its own headers
(`nosniff`, `sandbox`, `private, no-store`, inline disposition).

## Responses

| Caller | Refusal |
| --- | --- |
| upload widget (`POST /uploads`, `/uploads/avatar`) | `422`, the translated message as a short `text/plain` body, which the widget shows |
| `POST /api/uploads` | `422`, `{"error": "<message>", "code": "UPLOAD_TYPE_REJECTED", "reason": "<reason>"}` |
| GraphQL `uploadFile`, `uploadFileWithSlug` | an error with `extensions.code = "UPLOAD_TYPE_REJECTED"` and `extensions.reason`; the HTTP status stays `200` as for every GraphQL error |
| `/account` avatar save | `422` with `Onboarding.Errors.AvatarNotImage` |
| users form, logo page | the form again with the message on the field |
