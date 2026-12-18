package output

import (
	"strings"
	"testing"
)

// Obsolete presentational HTML is valid in a browser and rendered by the site
// and PDF, but the XHTML content-document schema rejects it (RSC-005).
func TestNormalizeHTMLForXHTMLRewritesObsoletePresentation(t *testing.T) {
	cases := []struct {
		name, in string
		want     []string
		gone     []string
	}{
		{"div align", `<div align="center">x</div>`, []string{`<div style="text-align: center">x</div>`}, []string{"align="}},
		{"img align float + hspace", `<img src="a.png" align="right" hspace="4">`, []string{`float: right; margin-left: 4px; margin-right: 4px`}, []string{"align=", "hspace="}},
		{"center element", `<center>c</center>`, []string{`<div style="text-align: center">c</div>`}, []string{"<center"}},
		{"font element", `<font color="red" size="+1" face="Georgia">r</font>`, []string{`<span style="color: red; font-family: Georgia; font-size: large">r</span>`}, []string{"<font"}},
		{"font color injection", `<font color="red;background:url(x)">r</font>`, []string{`<span>r</span>`}, []string{"url("}},
		{"tt strike acronym", `<tt>a</tt><strike>b</strike><acronym title="t">c</acronym>`, []string{"<code>a</code>", "<s>b</s>", `<abbr title="t">c</abbr>`}, nil},
		{"table attrs", `<table border="1" cellspacing="0" cellpadding="4" width="80%" align="center" bgcolor="#eee" summary="s"><tr valign="top"><td nowrap width="50">a</td></tr></table>`,
			[]string{`border: 1px solid`, `border-collapse: collapse`, `width: 80%`, `margin-left: auto; margin-right: auto`, `background-color: #eee`, `<tr style="vertical-align: top">`, `<td style="white-space: nowrap; width: 50px">`},
			[]string{"cellpadding", "summary=", "bgcolor=", "valign=", "nowrap="}},
		{"img percent width", `<img src="a.png" width="50%" height="10">`, []string{`height="10"`, `style="width: 50%"`}, []string{`width="50%"`}},
		{"img integer width kept", `<img src="a.png" width="20">`, []string{`width="20"`}, []string{"style="}},
		{"a name becomes id", `<a name="legacy"></a>`, []string{`<a id="legacy"></a>`}, []string{"name="}},
		{"a name keeps existing id", `<a id="real" name="legacy"></a>`, []string{`<a id="real"></a>`}, nil},
		{"ul type", `<ul type="square"><li>x</li></ul>`, []string{`<ul style="list-style-type: square">`}, []string{"type="}},
		{"hr and br", `<hr noshade size="2"><br clear="all">`, []string{"<hr />", "<br />"}, []string{"noshade", "clear="}},
		{"author style wins", `<p align="center" style="text-align: left">x</p>`, []string{`style="text-align: center; text-align: left"`}, nil},
		{"svg align untouched", `<svg><text align="x">t</text></svg>`, nil, nil},
	}
	for _, tc := range cases {
		got, _ := normalizeHTMLForXHTML(tc.in)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: output lacks %q:\n%s", tc.name, w, got)
			}
		}
		for _, g := range tc.gone {
			if strings.Contains(got, g) {
				t.Errorf("%s: output still contains %q:\n%s", tc.name, g, got)
			}
		}
	}
}

// A remote image that could not be downloaded used to stay a remote <img>,
// which epubcheck rejects (RSC-006) even with remote-resources declared.
func TestDegradeFailedRemoteImages(t *testing.T) {
	failed := map[string]bool{"https://e.com/gone.png": true}
	in := `<p><img src="https://e.com/gone.png" alt="Gone"> <img alt="" src="https://e.com/gone.png"> <img src="https://e.com/ok.png" alt="Ok"> <img src="local.png"></p>`
	got := degradeFailedRemoteImages(in, failed)
	for _, w := range []string{
		`<a class="missing-image" href="https://e.com/gone.png">Gone</a>`,
		`<a class="missing-image" href="https://e.com/gone.png">https://e.com/gone.png</a>`,
		`<img src="https://e.com/ok.png" alt="Ok">`,
		`<img src="local.png">`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("output lacks %q:\n%s", w, got)
		}
	}
	if strings.Contains(got, `<img src="https://e.com/gone.png"`) {
		t.Errorf("failed image kept as <img>:\n%s", got)
	}
	if got := degradeFailedRemoteImages(in, nil); got != in {
		t.Errorf("no failures must leave the chapter untouched")
	}
}

// A chapter's leading heading is replaced by its book title, so links to it
// (and to any id that does not exist) used to fail epubcheck with RSC-012.
func TestRepairDanglingFragments(t *testing.T) {
	docs := map[string]string{
		"a.xhtml":  `<p id="here"><a href="b.xhtml#there">ok</a> <a href="b.xhtml#gone">gone</a> <a href="#here">self</a> <a href="#nope">self gone</a> <a href="https://e.com/#x">ext</a> <a href="style.css#x">asset</a></p>`,
		"b.xhtml":  `<h2 id="there">T</h2> <a href="%E5%BC%95%E8%A8%80.xhtml#%E5%BC%95%E8%A8%80">intro</a> <a href="%E5%BC%95%E8%A8%80.xhtml#%E5%B0%8F%E8%8A%82">sub</a>`,
		"引言.xhtml": `<h2 id="小节">S</h2>`,
	}
	got := repairDanglingFragments(docs, nil)
	for name, want := range map[string][]string{
		"a.xhtml": {`href="b.xhtml#there"`, `href="b.xhtml">gone`, `href="#here"`, `href="a.xhtml">self gone`, `href="https://e.com/#x"`, `href="style.css#x"`},
		"b.xhtml": {`href="%E5%BC%95%E8%A8%80.xhtml">intro`, `href="%E5%BC%95%E8%A8%80.xhtml#%E5%B0%8F%E8%8A%82">sub`},
	} {
		for _, w := range want {
			if !strings.Contains(got[name], w) {
				t.Errorf("%s lacks %q:\n%s", name, w, got[name])
			}
		}
	}
}

// Remote audio/video in a core media type must be declared in the manifest
// (RSC-008); remote iframes and non-core media are not allowed at all
// (RSC-006) and become links.
func TestRemoteEmbedsAndMedia(t *testing.T) {
	in := `<iframe src="https://e.com/player" title="Player"></iframe>` +
		`<object data="https://e.com/x.swf"></object>` +
		`<video controls><source src="https://e.com/b.mov"></video>` +
		`<audio controls src="https://e.com/a.mp3"></audio>` +
		`<video controls src="https://e.com/v.mp4"></video>`
	got := degradeRemoteEmbeds(in)
	for _, w := range []string{
		`<a class="remote-media" href="https://e.com/player">Player</a>`,
		`<a class="remote-media" href="https://e.com/x.swf">https://e.com/x.swf</a>`,
		`<a class="remote-media" href="https://e.com/b.mov">https://e.com/b.mov</a>`,
		`<audio controls src="https://e.com/a.mp3"></audio>`,
		`<video controls src="https://e.com/v.mp4"></video>`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("output lacks %q:\n%s", w, got)
		}
	}
	gen := NewEpubGenerator(EpubMeta{Title: "Media"})
	opf := gen.generateOPF([]EpubChapter{{Title: "M", ID: "m", Filename: "m.xhtml", HTML: got}}, nil, nil, nil)
	for _, w := range []string{
		`href="https://e.com/a.mp3" media-type="audio/mpeg"`,
		`href="https://e.com/v.mp4" media-type="video/mp4"`,
		`href="m.xhtml" media-type="application/xhtml+xml" properties="remote-resources"`,
	} {
		if !strings.Contains(opf, w) {
			t.Errorf("manifest lacks %q:\n%s", w, opf)
		}
	}
	if strings.Contains(opf, "b.mov") || strings.Contains(opf, "player") {
		t.Errorf("manifest declares a resource that was turned into a link:\n%s", opf)
	}
}

// KaTeX wraps the body of \overset (and \mathrel{...} generally) in a token
// element, which the MathML schema forbids (RSC-005).
func TestNormalizeHTMLForXHTMLUnnestsMathTokens(t *testing.T) {
	in := `<math xmlns="http://www.w3.org/1998/Math/MathML"><semantics><mrow><mi>x</mi>` +
		`<mo lspace="0.2em"><mover><mo><mo>=</mo></mo><mi>d</mi></mover></mo>` +
		`<mtext>iid</mtext><mo stretchy="false">(</mo></mrow>` +
		`<annotation encoding="application/x-tex">x \overset{d}{=}</annotation></semantics></math>`
	got, _ := normalizeHTMLForXHTML(in)
	want := `<mrow><mover><mrow><mo>=</mo></mrow><mi>d</mi></mover></mrow><mtext>iid</mtext><mo stretchy="false">(</mo>`
	if !strings.Contains(got, want) {
		t.Fatalf("nested tokens not unwrapped:\n got: %s\nwant: %s", got, want)
	}
	if strings.Contains(got, "lspace") {
		t.Errorf("operator attribute kept on <mrow>: %s", got)
	}
	if strings.Count(got, "xmlns=") != 1 {
		t.Errorf("unwrapped children were written outside MathML: %s", got)
	}
	if err := validateXHTML("t.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body>`+got+`</body></html>`); err != nil {
		t.Errorf("not well-formed: %v", err)
	}
}

// HTML inside <mtext> is real HTML content, not misfiled MathML.
func TestNormalizeHTMLForXHTMLLeavesHTMLInMathText(t *testing.T) {
	got, _ := normalizeHTMLForXHTML(`<math><mtext><span>a</span></mtext></math>`)
	if !strings.Contains(got, `<mtext><span xmlns="http://www.w3.org/1999/xhtml">a</span></mtext>`) && !strings.Contains(got, `<mtext><span>a</span></mtext>`) {
		t.Errorf("HTML inside <mtext> changed: %s", got)
	}
}

// Raw HTML that is not an XHTML element fails epubcheck (RSC-005); the tags
// go and the reader keeps their text.
func TestNormalizeHTMLForXHTMLUnwrapsUnknownElements(t *testing.T) {
	got, _ := normalizeHTMLForXHTML(`<h2>Use <special>this</special> &amp; <my-widget class="x"><em>that</em></my-widget></h2>` +
		`<p><svg viewBox="0 0 1 1"><foreignObject><p>f</p></foreignObject><circle r="1"/></svg></p>`)
	for _, gone := range []string{"<special", "</special>", "<my-widget", "</my-widget>"} {
		if strings.Contains(got, gone) {
			t.Errorf("output keeps %s: %s", gone, got)
		}
	}
	for _, want := range []string{"<h2>Use this &amp; <em>that</em></h2>", "<foreignObject>", "<circle r=\"1\" />"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %s: %s", want, got)
		}
	}
}
