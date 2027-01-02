package upload

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// The SVG check for ProfileImageOrSVG. An accepted SVG lands in the public
// uploads root; shown through <img> a browser runs no script in it, but opened
// as a document it would. An accepted SVG must therefore be inert as a
// document too: the file is refused, never rewritten, when anything in it
// could run script, load another resource or exhaust the parser.

const (
	// SVGMaxBytes is the largest SVG accepted; logos that embed a raster
	// image as a data: URI reach about a megabyte.
	SVGMaxBytes = 2 << 20
	// svgMaxDepth bounds element nesting.
	svgMaxDepth = 64
	// svgMaxTokens bounds the number of XML tokens read.
	svgMaxTokens = 200_000
)

const (
	svgNamespace   = "http://www.w3.org/2000/svg"
	xlinkNamespace = "http://www.w3.org/1999/xlink"
	xmlNamespace   = "http://www.w3.org/XML/1998/namespace"
)

// svgElements are the SVG elements an icon or logo uses. Anything else in the
// SVG namespace (script, foreignObject, a, cursor, font, ...) is refused, and
// names are matched case-sensitively, as XML does.
var svgElements = extensionSet(
	"svg", "g", "defs", "desc", "title", "metadata", "symbol", "use", "image", "switch", "view", "style",
	"path", "rect", "circle", "ellipse", "line", "polyline", "polygon",
	"text", "tspan", "textPath",
	"linearGradient", "radialGradient", "stop", "pattern", "clipPath", "mask", "marker",
	"filter", "feBlend", "feColorMatrix", "feComponentTransfer", "feComposite", "feConvolveMatrix",
	"feDiffuseLighting", "feDisplacementMap", "feDistantLight", "feDropShadow", "feFlood",
	"feFuncA", "feFuncB", "feFuncG", "feFuncR", "feGaussianBlur", "feMerge", "feMergeNode",
	"feMorphology", "feOffset", "fePointLight", "feSpecularLighting", "feSpotLight", "feTile", "feTurbulence",
	"animate", "animateTransform", "animateMotion", "set", "mpath",
)

// svgAnimationElements may change another attribute; they must not target a
// link or an event handler.
var svgAnimationElements = extensionSet("animate", "animateTransform", "animateMotion", "set")

// svgInertNamespaces are editor metadata namespaces (Inkscape, Illustrator,
// CorelDRAW, Sketch, Affinity, RDF/Dublin Core licence blocks) whose elements
// a browser does not render. Elements of any other foreign namespace — XHTML,
// MathML, XSLT, XInclude, ... — are refused: XHTML <script> runs in an SVG
// document wherever it is placed.
var svgInertNamespaces = []string{
	"http://www.inkscape.org/namespaces/inkscape",
	"http://sodipodi.sourceforge.net/DTD/sodipodi-0.dtd",
	"http://www.w3.org/1999/02/22-rdf-syntax-ns#",
	"http://purl.org/dc/elements/1.1/",
	"http://purl.org/dc/terms/",
	"http://creativecommons.org/ns#",
	"http://web.resource.org/cc/",
	"http://www.bohemiancoding.com/sketch/ns",
	"http://www.serif.com/",
}

// svgInertNamespacePrefixes cover vendor namespaces that carry a version in
// the URI (ns.adobe.com/AdobeIllustrator/10.0/, corel.com/coreldraw/odm/2003).
var svgInertNamespacePrefixes = []string{"http://ns.adobe.com/", "http://www.corel.com/"}

// svgDangerousSchemes are refused anywhere in an attribute or style value,
// after whitespace and control characters are removed and case is folded.
var svgDangerousSchemes = []string{"javascript:", "vbscript:", "livescript:", "data:text/html", "data:application/xhtml", "data:image/svg"}

// svgRasterDataURI is the only non-fragment link an <image> may carry.
var svgRasterDataURI = regexp.MustCompile(`^data:image/(png|jpeg|jpg|gif|webp);base64,[A-Za-z0-9+/=\s]*$`)

// svgCSSURL finds url( ... ) in CSS and presentation attributes.
var svgCSSURL = regexp.MustCompile(`(?i)url\(\s*(['"]?)([^'")]*)(['"]?)\s*\)`)

// svgCSSComment strips /* ... */ before CSS is checked.
var svgCSSComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// svgDoctype is the one DOCTYPE accepted: the public SVG 1.0 or 1.1 external
// identifier that design tools write, without an internal subset. Public and
// system identifiers must belong together.
var svgDoctype = regexp.MustCompile(`^DOCTYPE\s+svg\s+PUBLIC\s+("[^"]*"|'[^']*')\s+("[^"]*"|'[^']*')\s*$`)

var svgDoctypeIDs = map[string]string{
	"-//W3C//DTD SVG 1.0//EN": "http://www.w3.org/TR/2001/REC-SVG-20010904/DTD/svg10.dtd",
	"-//W3C//DTD SVG 1.1//EN": "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd",
}

func isPublicSVGDoctype(directive []byte) bool {
	m := svgDoctype.FindSubmatch(directive)
	if m == nil {
		return false
	}
	system, ok := svgDoctypeIDs[string(m[1][1:len(m[1])-1])]
	return ok && system == string(m[2][1:len(m[2])-1])
}

// svgViolation is why an SVG is refused; Reason is the stable code and
// Detail names the rule for the log. It never quotes attribute values or text.
type svgViolation struct {
	Reason RejectReason
	Detail string
}

func svgUnsafe(format string, args ...any) *svgViolation {
	return &svgViolation{Reason: RejectSVGUnsafe, Detail: fmt.Sprintf(format, args...)}
}

func svgMalformed(format string, args ...any) *svgViolation {
	return &svgViolation{Reason: RejectSVGMalformed, Detail: fmt.Sprintf(format, args...)}
}

func svgTooLarge(format string, args ...any) *svgViolation {
	return &svgViolation{Reason: RejectSVGTooLarge, Detail: fmt.Sprintf(format, args...)}
}

// CheckSVG reads a whole SVG (at most SVGMaxBytes are read) and refuses it
// unless it is a well-formed SVG document with nothing in it that could run
// script, load another resource, or exhaust the parser.
func CheckSVG(fileName string, content io.Reader) *RejectionError {
	data, err := io.ReadAll(io.LimitReader(content, SVGMaxBytes+1))
	if err != nil {
		return &RejectionError{FileName: fileName, Profile: ProfileImageOrSVG, Reason: RejectSVGMalformed, Rule: "unreadable"}
	}
	if v := validateSVG(data); v != nil {
		return &RejectionError{FileName: fileName, Profile: ProfileImageOrSVG, Reason: v.Reason, Rule: v.Detail}
	}
	return nil
}

func validateSVG(data []byte) *svgViolation {
	if len(data) > SVGMaxBytes {
		return svgTooLarge("larger than %d bytes", SVGMaxBytes)
	}
	data, utf16Source, v := svgToUTF8(data)
	if v != nil {
		return v
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	dec.Entity = nil // only the five predefined entities and character references
	dec.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		// No other label: a browser decodes "us-ascii" as windows-1252, so the
		// text checked here would not be the text it runs.
		switch strings.ToLower(strings.TrimSpace(label)) {
		case "utf-16", "utf-16le", "utf-16be":
			if utf16Source {
				return input, nil // already transcoded to UTF-8 above
			}
		}
		return nil, errors.New("unsupported encoding")
	}

	var (
		stack     []xml.Name // open elements
		rootSeen  bool
		rootDone  bool
		tokens    int
		seenStart bool // any token other than the XML declaration
		doctype   bool
		// style collects a <style> body: text, CDATA sections and the text
		// either side of a comment come as separate tokens, but the browser
		// reads them as one stylesheet, so it is checked once, at </style>.
		style   strings.Builder
		inStyle bool
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var syntax *xml.SyntaxError
			if errors.As(err, &syntax) {
				return svgMalformed("XML syntax error on line %d", syntax.Line)
			}
			return svgMalformed("unreadable XML")
		}
		tokens++
		if tokens > svgMaxTokens {
			return svgTooLarge("more than %d XML tokens", svgMaxTokens)
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			// Only the XML declaration, and only first: <?xml-stylesheet?> loads
			// an external stylesheet.
			if t.Target != "xml" || seenStart {
				return svgUnsafe("processing instruction <?%s?>", truncate(t.Target, 32))
			}
			seenStart = true
		case xml.Directive:
			// <!DOCTYPE> with an internal subset and <!ENTITY>: XXE, entity
			// expansion. Only the bare public SVG DOCTYPE, once, before the root.
			if doctype || rootSeen || !isPublicSVGDoctype(t) {
				return svgUnsafe("DOCTYPE or entity declaration")
			}
			doctype = true
			seenStart = true
		case xml.Comment:
			seenStart = true
		case xml.CharData:
			seenStart = true
			if len(stack) == 0 {
				if len(bytes.TrimSpace(t)) != 0 {
					return svgMalformed("text outside the root element")
				}
				continue
			}
			if inStyle {
				style.Write(t)
			}
		case xml.StartElement:
			seenStart = true
			if inStyle {
				return svgUnsafe("element inside <style>")
			}
			if rootDone {
				return svgMalformed("more than one root element")
			}
			if !rootSeen {
				if t.Name.Space != svgNamespace || t.Name.Local != "svg" {
					return svgMalformed("root element is not <svg> in the SVG namespace")
				}
				rootSeen = true
			}
			if v := checkSVGElement(t); v != nil {
				return v
			}
			stack = append(stack, t.Name)
			if t.Name.Space == svgNamespace && t.Name.Local == "style" {
				inStyle = true
				style.Reset()
			}
			if len(stack) > svgMaxDepth {
				return svgTooLarge("nested deeper than %d elements", svgMaxDepth)
			}
		case xml.EndElement:
			if inStyle {
				inStyle = false
				if v := checkSVGCSS(style.String()); v != nil {
					return v
				}
			}
			stack = stack[:len(stack)-1] // Strict decoding guarantees the match
			if len(stack) == 0 {
				rootDone = true
			}
		}
	}
	if !rootSeen || !rootDone {
		return svgMalformed("no complete <svg> root element")
	}
	return nil
}

// svgToUTF8 returns the document as UTF-8: a UTF-8 BOM is dropped and UTF-16
// with a BOM is transcoded, so every check below sees the same text a browser
// decodes. Anything else that is not valid UTF-8 is refused.
func svgToUTF8(data []byte) ([]byte, bool, *svgViolation) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		little := data[0] == 0xFF
		body := data[2:]
		if len(body)%2 != 0 {
			return nil, false, svgMalformed("odd-length UTF-16")
		}
		units := make([]uint16, len(body)/2)
		for i := range units {
			if little {
				units[i] = uint16(body[2*i]) | uint16(body[2*i+1])<<8
			} else {
				units[i] = uint16(body[2*i])<<8 | uint16(body[2*i+1])
			}
		}
		// Pairing is checked on the code units: utf16.Decode turns an unpaired
		// surrogate into U+FFFD, which is also a legal character on its own.
		if !validUTF16(units) {
			return nil, false, svgMalformed("invalid UTF-16")
		}
		runes := utf16.Decode(units)
		var b bytes.Buffer
		b.Grow(len(runes))
		for _, r := range runes {
			b.WriteRune(r)
		}
		return b.Bytes(), true, nil
	}
	if !utf8.Valid(data) {
		return nil, false, svgMalformed("not UTF-8 or UTF-16 with a byte order mark")
	}
	return data, false, nil
}

// validUTF16 reports whether every surrogate in units is a high surrogate
// followed by a low one.
func validUTF16(units []uint16) bool {
	for i := 0; i < len(units); i++ {
		u := rune(units[i])
		if !utf16.IsSurrogate(u) {
			continue
		}
		if u >= 0xDC00 || i+1 >= len(units) || units[i+1] < 0xDC00 || units[i+1] > 0xDFFF {
			return false
		}
		i++
	}
	return true
}

func checkSVGElement(el xml.StartElement) *svgViolation {
	name := el.Name
	switch {
	case name.Space == svgNamespace:
		if !svgElements[name.Local] {
			return svgUnsafe("element <%s>", truncate(name.Local, 32))
		}
	case isInertNamespace(name.Space):
		// Editor metadata; its attributes are still checked below.
	case name.Space == "":
		return svgUnsafe("element <%s> outside any namespace", truncate(name.Local, 32))
	case !strings.Contains(name.Space, ":"):
		// encoding/xml leaves an unbound prefix in Space.
		return svgUnsafe("element with an unbound prefix")
	default:
		return svgUnsafe("element <%s> in a foreign namespace", truncate(name.Local, 32))
	}
	isImage := name.Space == svgNamespace && name.Local == "image"
	isAnimation := name.Space == svgNamespace && svgAnimationElements[name.Local]
	for _, attr := range el.Attr {
		if v := checkSVGAttr(attr, isImage, isAnimation); v != nil {
			return v
		}
	}
	// encoding/xml does not refuse a repeated attribute, which makes the
	// document not well-formed: browsers refuse to render it and parsers
	// disagree on which copy wins. Every copy is checked above first, so an
	// unsafe one is refused as unsafe wherever it is. Names are compared after
	// namespace resolution, so two prefixes bound to one namespace also repeat.
	if len(el.Attr) > 1 {
		seen := make(map[xml.Name]struct{}, len(el.Attr))
		for _, attr := range el.Attr {
			if _, ok := seen[attr.Name]; ok {
				return svgMalformed("repeated attribute %s", truncate(attr.Name.Local, 32))
			}
			seen[attr.Name] = struct{}{}
		}
	}
	return nil
}

func isInertNamespace(ns string) bool {
	for _, known := range svgInertNamespaces {
		if ns == known {
			return true
		}
	}
	for _, prefix := range svgInertNamespacePrefixes {
		if strings.HasPrefix(ns, prefix) {
			return true
		}
	}
	return false
}

func checkSVGAttr(attr xml.Attr, isImage, isAnimation bool) *svgViolation {
	space, local := attr.Name.Space, strings.ToLower(attr.Name.Local)
	if space == "xmlns" || (space == "" && local == "xmlns") {
		return nil // namespace declarations; the elements using them are checked
	}
	value := attr.Value
	if strings.ContainsRune(value, '\\') && !isInertNamespace(space) {
		// Presentation attributes and animation values are parsed as CSS,
		// which decodes escapes in a function name (u\72l( is url().
		// Attributes of editor namespaces are never parsed and keep their
		// Windows paths.
		return svgUnsafe("backslash in attribute %s", truncate(attr.Name.Local, 32))
	}
	switch {
	case strings.HasPrefix(local, "on"):
		return svgUnsafe("event handler attribute %s", truncate(attr.Name.Local, 32))
	case local == "base" && (space == xmlNamespace || space == "xml"):
		return svgUnsafe("xml:base")
	case local == "href":
		if !isFragmentRef(value) && (!isImage || !svgRasterDataURI.MatchString(strings.TrimSpace(value))) {
			return svgUnsafe("link outside the document")
		}
	case local == "src" || local == "action" || local == "formaction" || local == "data" || local == "codebase":
		return svgUnsafe("attribute %s", local)
	case local == "style":
		if v := checkSVGCSS(value); v != nil {
			return v
		}
	case isAnimation && local == "attributename":
		target := strings.ToLower(strings.TrimSpace(value))
		if i := strings.LastIndexByte(target, ':'); i >= 0 {
			target = target[i+1:]
		}
		if target == "href" || strings.HasPrefix(target, "on") {
			return svgUnsafe("animation of a link or event handler")
		}
	}
	if v := checkSVGValue(value); v != nil {
		return v
	}
	return nil
}

// checkSVGValue refuses script schemes and non-local url() in any value.
func checkSVGValue(value string) *svgViolation {
	folded := foldSVGValue(value)
	for _, scheme := range svgDangerousSchemes {
		if strings.Contains(folded, scheme) {
			return svgUnsafe("%s URL", strings.TrimSuffix(scheme, ":"))
		}
	}
	if strings.Contains(folded, "url(") {
		return checkCSSURLs(value)
	}
	return nil
}

// checkSVGCSS checks a <style> body or a style attribute: no @import, no
// escapes (which could spell either), no legacy script hooks, and url() only
// to a fragment of the same document.
func checkSVGCSS(css string) *svgViolation {
	if strings.ContainsRune(css, '\\') {
		return svgUnsafe("CSS escape")
	}
	stripped := svgCSSComment.ReplaceAllString(css, " ")
	folded := foldSVGValue(stripped)
	for _, banned := range []string{"@import", "expression(", "-moz-binding", "behavior:", "image-set(", "@namespace"} {
		if strings.Contains(folded, banned) {
			return svgUnsafe("CSS %s", banned)
		}
	}
	if v := checkSVGValue(stripped); v != nil {
		return v
	}
	return checkCSSURLs(stripped)
}

func checkCSSURLs(value string) *svgViolation {
	matches := svgCSSURL.FindAllStringSubmatch(value, -1)
	// Every url( must be one this pattern understood and point to a fragment.
	if len(matches) != strings.Count(foldSVGValue(value), "url(") {
		return svgUnsafe("unparsed CSS url()")
	}
	for _, m := range matches {
		if !isFragmentRef(m[2]) {
			return svgUnsafe("CSS url() outside the document")
		}
	}
	return nil
}

// isFragmentRef reports a same-document reference: "#id".
func isFragmentRef(value string) bool {
	v := strings.TrimSpace(value)
	if len(v) < 2 || v[0] != '#' {
		return false
	}
	for _, r := range v[1:] {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '#' || r == '/' || r == ':' {
			return false
		}
	}
	return true
}

// foldSVGValue removes whitespace and control characters and folds case, the
// way a URL parser ignores "java\tscript:" and "JaVaScRiPt:". Entities and
// character references are already decoded by the XML parser.
func foldSVGValue(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '\u200b' || r == '\ufeff' {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
