package upload

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
)

// cleanIconSVG is the shape of an editor-exported logo or icon: a gradient, a
// clip path, a <style> block, a fragment <use> and an embedded raster image.
const cleanIconSVG = `<?xml version="1.0" encoding="UTF-8"?>
<!-- Generator: vector editor -->
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"
     xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape"
     width="40" height="40" viewBox="0 0 40 40" fill="none">
  <defs>
    <style><![CDATA[ .cls-1 { fill: url(#grad); } /* brand */ ]]></style>
    <linearGradient id="grad" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#0057B8"/><stop offset="1" stop-color="#FFD700"/>
    </linearGradient>
    <clipPath id="clip"><rect width="40" height="40" rx="8"/></clipPath>
    <path id="car" d="M4 24h32v6H4z"/>
  </defs>
  <inkscape:grid id="grid1"/>
  <g clip-path="url(#clip)" style="opacity: 0.9">
    <rect class="cls-1" width="40" height="40"/>
    <use xlink:href="#car" fill="url('#grad')"/>
    <image width="8" height="8" href="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="/>
    <animate attributeName="opacity" from="0.5" to="1" dur="1s"/>
    <text x="4" y="14">Example &amp; Co</text>
  </g>
</svg>
`

func utf16WithBOM(s string) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xFF, 0xFE})
	for _, u := range utf16.Encode([]rune(s)) {
		_ = binary.Write(&b, binary.LittleEndian, u)
	}
	return b.Bytes()
}

// manyAttrs is n distinct attributes, a0="0" a1="1" ...
func manyAttrs(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, ` a%d="%d"`, i, i)
	}
	return b.String()
}

func utf16BEWithBOM(s string) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xFE, 0xFF})
	for _, u := range utf16.Encode([]rune(s)) {
		_ = binary.Write(&b, binary.BigEndian, u)
	}
	return b.Bytes()
}

// utf16WithUnit is a UTF-16LE document with the first '*' in s replaced by the
// raw code unit u, for unpaired surrogates utf16.Encode cannot produce.
func utf16WithUnit(s string, u uint16) []byte {
	units := utf16.Encode([]rune(s))
	for i, c := range units {
		if c == '*' {
			units[i] = u
			break
		}
	}
	var b bytes.Buffer
	b.Write([]byte{0xFF, 0xFE})
	for _, c := range units {
		_ = binary.Write(&b, binary.LittleEndian, c)
	}
	return b.Bytes()
}

func svgDoc(body string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` + body + `</svg>`
}

// validateSVG is a pure function over bytes: one case per attack class the
// check must refuse, and the legitimate exports it must keep.
//
// What would make this falsely green: a validator that refuses everything
// (the clean cases, including UTF-16 and a BOM, must pass) or one that refuses
// for an unrelated reason (each case asserts the reason code, and the attack
// payloads are otherwise well-formed SVG that passes once the attack is
// removed — see the clean cases built from the same svgDoc wrapper).
func TestValidateSVG(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		svg  []byte
		want RejectReason // "" means accepted
	}{
		{"clean editor export", []byte(cleanIconSVG), ""},
		{"clean minimal", []byte(svgDoc(`<path d="M0 0h1v1z"/>`)), ""},
		{"utf-8 bom", append([]byte{0xEF, 0xBB, 0xBF}, cleanIconSVG...), ""},
		{"utf-16 with bom", utf16WithBOM(strings.Replace(cleanIconSVG, `encoding="UTF-8"`, `encoding="UTF-16"`, 1)), ""},
		{"set of an ordinary attribute", []byte(svgDoc(`<set attributeName="fill" to="red"/>`)), ""},
		{"same local name in two namespaces", []byte(svgDoc(`<use href="#a" xlink:href="#a"/>`)), ""},
		{"utf-16le with a replacement character", utf16WithBOM(svgDoc("<title>a\uFFFDb</title>")), ""},
		{"utf-16be with a replacement character", utf16BEWithBOM(svgDoc("<title>a\uFFFDb</title>")), ""},
		{"utf-16 with a surrogate pair", utf16WithBOM(svgDoc("<title>a\U0001F600b</title>")), ""},

		// Script.
		{"script element", []byte(svgDoc(`<script>alert(1)</script>`)), RejectSVGUnsafe},
		{"script in cdata", []byte(svgDoc(`<script><![CDATA[alert(1)]]></script>`)), RejectSVGUnsafe},
		{"mixed-case script", []byte(svgDoc(`<SCRIPT>alert(1)</SCRIPT>`)), RejectSVGUnsafe},
		{"prefixed svg script", []byte(`<s:svg xmlns:s="http://www.w3.org/2000/svg"><s:script>alert(1)</s:script></s:svg>`), RejectSVGUnsafe},
		{"xhtml script", []byte(svgDoc(`<h:script xmlns:h="http://www.w3.org/1999/xhtml">alert(1)</h:script>`)), RejectSVGUnsafe},
		{"utf-16 hides a script", utf16WithBOM(svgDoc(`<script>alert(1)</script>`)), RejectSVGUnsafe},
		{"foreignObject", []byte(svgDoc(`<foreignObject><div xmlns="http://www.w3.org/1999/xhtml">x</div></foreignObject>`)), RejectSVGUnsafe},
		{"iframe", []byte(svgDoc(`<iframe src="https://evil.example"/>`)), RejectSVGUnsafe},
		{"embed", []byte(svgDoc(`<embed src="x.swf"/>`)), RejectSVGUnsafe},
		{"object", []byte(svgDoc(`<object data="x"/>`)), RejectSVGUnsafe},
		{"audio", []byte(svgDoc(`<audio src="x.mp3"/>`)), RejectSVGUnsafe},
		{"video", []byte(svgDoc(`<video src="x.mp4"/>`)), RejectSVGUnsafe},
		{"unbound prefix", []byte(svgDoc(`<x:script>alert(1)</x:script>`)), RejectSVGUnsafe},
		{"no-namespace element", []byte(svgDoc(`<script xmlns="">alert(1)</script>`)), RejectSVGUnsafe},

		// Event handlers.
		{"onload", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), RejectSVGUnsafe},
		{"mixed-case handler", []byte(svgDoc(`<rect OnClick="alert(1)"/>`)), RejectSVGUnsafe},
		{"handler on editor metadata", []byte(svgDoc(`<inkscape:grid xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" onmouseover="alert(1)"/>`)), RejectSVGUnsafe},

		// Script and markup URLs.
		{"javascript href", []byte(svgDoc(`<use href="javascript:alert(1)"/>`)), RejectSVGUnsafe},
		{"entity-encoded javascript in use", []byte(svgDoc(`<use href="&#106;ava&#x73;cript:alert(1)"/>`)), RejectSVGUnsafe},
		{"whitespace-split javascript in fill", []byte(svgDoc(`<rect fill="java&#9;script:alert(1)"/>`)), RejectSVGUnsafe},
		{"vbscript xlink", []byte(svgDoc(`<image xlink:href="vbscript:msgbox(1)"/>`)), RejectSVGUnsafe},
		{"data html image", []byte(svgDoc(`<image href="data:text/html;base64,PHNjcmlwdD4="/>`)), RejectSVGUnsafe},
		{"nested svg data image", []byte(svgDoc(`<image href="data:image/svg+xml;base64,PHN2Zz4="/>`)), RejectSVGUnsafe},
		{"javascript in css url", []byte(svgDoc(`<rect style="fill: url(javascript:alert(1))"/>`)), RejectSVGUnsafe},
		{"src attribute", []byte(svgDoc(`<image src="x.png"/>`)), RejectSVGUnsafe},

		// External references.
		{"external use", []byte(svgDoc(`<use href="https://evil.example/sprite.svg#icon"/>`)), RejectSVGUnsafe},
		{"protocol-relative image", []byte(svgDoc(`<image xlink:href="//evil.example/x.png"/>`)), RejectSVGUnsafe},
		{"relative image path", []byte(svgDoc(`<image href="../static/x.png"/>`)), RejectSVGUnsafe},
		{"external css url", []byte(svgDoc(`<rect style="fill: url(https://evil.example/x)"/>`)), RejectSVGUnsafe},
		{"external presentation url", []byte(svgDoc(`<rect filter="url(other.svg#f)"/>`)), RejectSVGUnsafe},
		{"style import", []byte(svgDoc(`<style>@import url(https://evil.example/x.css);</style>`)), RejectSVGUnsafe},
		{"style import split by comment", []byte(svgDoc(`<style>@im/**/port 'https://evil.example/x.css';</style>`)), RejectSVGUnsafe},
		{"import split by cdata", []byte(svgDoc(`<style>@im<![CDATA[port]]> "https://evil.example/x.css";</style>`)), RejectSVGUnsafe},
		{"url split by xml comment", []byte(svgDoc(`<style>.a{fill:u<!-- -->rl(https://evil.example/x)}</style>`)), RejectSVGUnsafe},
		{"element inside style", []byte(svgDoc(`<style><g/></style>`)), RejectSVGUnsafe},
		{"css escape", []byte(svgDoc(`<style>.a { background: \75 rl(https://evil.example/x) }</style>`)), RejectSVGUnsafe},
		{"xml-stylesheet", []byte(`<?xml version="1.0"?><?xml-stylesheet href="https://evil.example/x.xsl"?>` + svgDoc(``)), RejectSVGUnsafe},
		{"xml:base", []byte(`<svg xmlns="http://www.w3.org/2000/svg" xml:base="https://evil.example/"/>`), RejectSVGUnsafe},
		{"xinclude", []byte(svgDoc(`<xi:include xmlns:xi="http://www.w3.org/2001/XInclude" href="/etc/passwd"/>`)), RejectSVGUnsafe},

		// DOCTYPE and entities: only the bare public SVG 1.0/1.1 DOCTYPE.
		{"svg 1.1 doctype", []byte(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + "\n" + svgDoc(`<path d="M0 0h1v1z"/>`)), ""},
		{"svg 1.0 doctype", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "http://www.w3.org/TR/2001/REC-SVG-20010904/DTD/svg10.dtd">` + svgDoc(``)), ""},
		{"doctype with single quotes", []byte(`<!DOCTYPE svg PUBLIC '-//W3C//DTD SVG 1.1//EN' 'http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd'>` + svgDoc(``)), ""},
		{"public doctype with internal subset", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [<!ENTITY x "y">]>` + svgDoc(`<text>&x;</text>`)), RejectSVGUnsafe},
		{"public doctype with empty internal subset", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" []>` + svgDoc(``)), RejectSVGUnsafe},
		{"system-only doctype", []byte(`<!DOCTYPE svg SYSTEM "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + svgDoc(``)), RejectSVGUnsafe},
		{"doctype with a foreign system id", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "https://evil.example/x.dtd">` + svgDoc(``)), RejectSVGUnsafe},
		{"doctype with mismatched ids", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + svgDoc(``)), RejectSVGUnsafe},
		{"doctype with an unknown public id", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1 Tiny//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11-tiny.dtd">` + svgDoc(``)), RejectSVGUnsafe},
		{"html doctype", []byte(`<!DOCTYPE html>` + svgDoc(``)), RejectSVGUnsafe},
		{"bare svg doctype", []byte(`<!DOCTYPE svg>` + svgDoc(``)), RejectSVGUnsafe},
		{"doctype twice", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd"><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">` + svgDoc(``)), RejectSVGUnsafe},
		{"entity declaration directive", []byte(`<!ENTITY x "y">` + svgDoc(``)), RejectSVGUnsafe},
		{"xxe", []byte(`<!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]>` + svgDoc(`<text>&x;</text>`)), RejectSVGUnsafe},
		{"billion laughs", []byte(`<!DOCTYPE svg [<!ENTITY a "lol"><!ENTITY b "&a;&a;&a;&a;&a;&a;&a;&a;&a;&a;">]>` + svgDoc(`<text>&b;</text>`)), RejectSVGUnsafe},

		// Animation of links and handlers.
		{"set href", []byte(svgDoc(`<use href="#a"><set attributeName="href" to="#b"/></use>`)), RejectSVGUnsafe},
		{"animate xlink:href", []byte(svgDoc(`<use href="#a"><animate attributeName="xlink:href" values="#b;#c"/></use>`)), RejectSVGUnsafe},
		{"unsafe copy of a repeated attribute first", []byte(svgDoc(`<use href="https://evil.example/x.svg#a" href="#a"/>`)), RejectSVGUnsafe},
		{"unsafe copy of a repeated attribute last", []byte(svgDoc(`<use href="#a" href="https://evil.example/x.svg#a"/>`)), RejectSVGUnsafe},
		{"unsafe attribute after a harmless repeat", []byte(svgDoc(`<use href="#a" href="#a" fill="url(https://evil.example/x.svg#p)"/>`)), RejectSVGUnsafe},
		{"set an event handler", []byte(svgDoc(`<rect><set attributeName="onmouseover" to="alert(1)"/></rect>`)), RejectSVGUnsafe},

		// Not an SVG document.
		{"html root", []byte(`<html><body><script>alert(1)</script></body></html>`), RejectSVGMalformed},
		{"svg root without namespace", []byte(`<svg><rect/></svg>`), RejectSVGMalformed},
		{"not well-formed", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect></svg>`), RejectSVGMalformed},
		{"two roots", []byte(svgDoc(``) + svgDoc(``)), RejectSVGMalformed},
		{"undeclared entity", []byte(svgDoc(`<text>&nbsp;</text>`)), RejectSVGMalformed},
		{"latin-1 bytes", []byte(svgDoc("<text>\xe9</text>")), RejectSVGMalformed},
		{"declared us-ascii", []byte(`<?xml version="1.0" encoding="US-ASCII"?>` + svgDoc(``)), RejectSVGMalformed},
		{"repeated attribute", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" width="20"/>`), RejectSVGMalformed},
		{"repeated harmless style", []byte(svgDoc(`<rect style="fill: red" style="opacity: 0.5"/>`)), RejectSVGMalformed},
		{"repeated attribute through two prefixes", []byte(svgDoc(`<use xmlns:a="http://www.w3.org/1999/xlink" xlink:href="#a" a:href="#b"/>`)), RejectSVGMalformed},
		{"repeated namespace declaration", []byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:x="urn:a" xmlns:x="urn:a"/>`), RejectSVGMalformed},
		{"utf-16 unpaired high surrogate", utf16WithUnit(svgDoc("<title>a*b</title>"), 0xD800), RejectSVGMalformed},
		{"utf-16 lone low surrogate", utf16WithUnit(svgDoc("<title>a*b</title>"), 0xDC00), RejectSVGMalformed},
		{"utf-16 high surrogate at the end", utf16WithUnit(svgDoc("")+"*", 0xDBFF), RejectSVGMalformed},
		{"declared foreign encoding", []byte(`<?xml version="1.0" encoding="ISO-8859-1"?>` + svgDoc(``)), RejectSVGMalformed},

		// Resource bounds.
		{"too deep", []byte(svgDoc(strings.Repeat("<g>", svgMaxDepth+1) + strings.Repeat("</g>", svgMaxDepth+1))), RejectSVGTooLarge},
		{"too many tokens", []byte(svgDoc(strings.Repeat("<g/>", svgMaxTokens))), RejectSVGTooLarge},
		{"many attributes on one element", []byte(svgDoc(`<rect` + manyAttrs(50_000) + `/>`)), ""},
		{"too large", []byte(svgDoc(`<!--` + strings.Repeat("x", SVGMaxBytes) + `-->`)), RejectSVGTooLarge},
		{"escaped url in fill", []byte(svgDoc(`<rect fill="u\72l(https://evil.example/p.svg#g)"/>`)), RejectSVGUnsafe},
		{"escaped url in cursor", []byte(svgDoc(`<rect cursor="u\72l(https://evil.example/c.png),auto"/>`)), RejectSVGUnsafe},
		{"escaped url in filter", []byte(svgDoc(`<rect filter="ur\l(https://evil.example/f.svg#f)"/>`)), RejectSVGUnsafe},
		{"escaped url in mask", []byte(svgDoc(`<rect mask="\75 rl(https://evil.example/m.svg#m)"/>`)), RejectSVGUnsafe},
		{"escaped url set by animation", []byte(svgDoc(`<rect><set attributeName="fill" to="u\72l(https://evil.example/p.svg#g)"/></rect>`)), RejectSVGUnsafe},
		{"escaped url in animation from", []byte(svgDoc(`<rect><animate attributeName="fill" from="u\72l(https://evil.example/p.svg#g)" to="red" dur="1s"/></rect>`)), RejectSVGUnsafe},
		{"escaped url in animation values", []byte(svgDoc(`<rect><animate attributeName="fill" values="red;u\72l(https://evil.example/p.svg#g)" dur="1s"/></rect>`)), RejectSVGUnsafe},
		{"escaped url in animation by", []byte(svgDoc(`<rect><animate attributeName="fill" by="u\72l(https://evil.example/p.svg#g)" dur="1s"/></rect>`)), RejectSVGUnsafe},
		{"escaped attribute name of animation", []byte(svgDoc(`<rect><set attributeName="\66 ill" to="red"/></rect>`)), RejectSVGUnsafe},
		{"editor path with backslashes", []byte(svgDoc(`<g xmlns:inkscape="http://www.inkscape.org/namespaces/inkscape" xmlns:sodipodi="http://sodipodi.sourceforge.net/DTD/sodipodi-0.dtd" inkscape:export-filename="C:\Users\me\logo.png" sodipodi:docname="D:\work\logo.svg"><path d="M0 0h1v1z"/></g>`)), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := CheckSVG("icon.svg", bytes.NewReader(tc.svg))
			if tc.want == "" {
				if !assert.Nil(t, got) {
					t.Logf("rule: %s", got.Rule)
				}
				return
			}
			if assert.NotNil(t, got) {
				assert.Equal(t, tc.want, got.Reason, got.Rule)
				assert.Equal(t, "icon.svg", got.FileName)
			}
		})
	}
}

// Refusal rules go to logs, so they must never quote attribute values or text
// from the file.
func TestValidateSVG_RulesDoNotQuoteContent(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{
		svgDoc(`<use href="https://secret.example/token"/>`),
		svgDoc(`<rect style="fill: url(https://secret.example/token)"/>`),
		svgDoc(`<use href="#a"><set attributeName="href" to="https://secret.example/token"/></use>`),
		`<svg xmlns="http://www.w3.org/2000/svg"><rect></svg>secret.example/token`,
	} {
		got := CheckSVG("icon.svg", strings.NewReader(doc))
		if assert.NotNil(t, got) {
			assert.NotContains(t, got.Rule, "secret")
			assert.NotContains(t, got.Error(), "secret")
		}
	}
}
