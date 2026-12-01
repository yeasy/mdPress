package output

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestEpubManifestPropertiesDetection pins what each chapter document must
// declare. A formula used to ship without "mathml" and an inline diagram
// without "svg", so epubcheck reported OPF-014 for every book with either.
func TestEpubManifestPropertiesDetection(t *testing.T) {
	cases := []struct {
		name string
		html string
		want string
	}{
		{"plain", `<p>text</p>`, ""},
		{"mathml", `<p><math xmlns="http://www.w3.org/1998/Math/MathML"><mi>x</mi></math></p>`, "mathml"},
		{"svg", `<figure><svg viewBox="0 0 1 1"><rect/></svg></figure>`, "svg"},
		{"svg image is not inline svg", `<img src="diagram.svg" alt="d"/>`, ""},
		{"escaped code sample", `<pre><code>&lt;svg&gt;&lt;math&gt;&lt;script&gt;</code></pre>`, ""},
		{"script", `<script>1</script>`, "scripted"},
		{"remote image", `<img src="https://example.com/a.png"/>`, "remote-resources"},
		{"hyperlink is not a resource", `<a href="https://example.com">x</a>`, ""},
		{"all", `<math><mi>x</mi></math><svg/><img src="http://x/y.png"/>`, "mathml remote-resources svg"},
	}
	for _, tc := range cases {
		if got := strings.Join(epubManifestProperties(tc.html), " "); got != tc.want {
			t.Errorf("%s: properties = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestEpubManifestDeclaresSVGChapter checks the property reaches the OPF.
func TestEpubManifestDeclaresSVGChapter(t *testing.T) {
	gen := NewEpubGenerator(EpubMeta{Title: "SVG"})
	chapters := []EpubChapter{
		{Title: "D", ID: "d", Filename: "d.xhtml", HTML: `<svg viewBox="0 0 10 10"><circle r="4"/></svg>`},
	}
	opf := gen.generateOPF(chapters, nil, nil, nil)
	if !strings.Contains(opf, `href="d.xhtml" media-type="application/xhtml+xml" properties="svg"`) {
		t.Errorf("inline-SVG chapter must declare svg:\n%s", opf)
	}
}

// TestEpubcheckFeatureRichBook runs the reference validator over a book that
// exercises math, inline SVG, footnotes, tables, code, figures and CJK text.
// It only runs where epubcheck is installed.
func TestEpubcheckFeatureRichBook(t *testing.T) {
	out := filepath.Join(t.TempDir(), "rich.epub")
	gen := NewEpubGenerator(EpubMeta{Title: "Rich", Author: "A", Language: "zh-CN", IncludeCover: true})
	gen.AddChapter(EpubChapter{Title: "数学", ID: "math", Filename: "math.xhtml", HTML: `<h1>数学</h1>` +
		`<p>Inline <span class="math math-inline">$\frac{a}{b}$</span> and display:</p>` +
		`<p><span class="math math-display">$$\int_0^1 x\,dx = \mathbb{R}$$</span></p>` +
		`<p>Note<sup id="fnref:1"><a href="#fn:1" class="footnote-ref" role="doc-noteref">1</a></sup>.</p>` +
		`<div class="footnotes" role="doc-endnotes"><ol><li id="fn:1"><p>A note. <a href="#fnref:1" class="footnote-backref" role="doc-backlink">↩</a></p></li></ol></div>`})
	gen.AddChapter(EpubChapter{Title: "Diagram", ID: "diagram", Filename: "diagram.xhtml", HTML: `<h1>Diagram</h1>` +
		`<figure><svg viewBox="0 0 10 10" width="100" height="100"><circle cx="5" cy="5" r="4"/></svg><figcaption>Circle</figcaption></figure>` +
		`<table><thead><tr><th>A</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table>` +
		`<pre><code class="language-go">func main() {}</code></pre>` +
		`<p><a href="https://example.com">external link</a></p>`})
	if err := gen.Generate(out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	cmd := epubcheckCmd(t, out)
	report, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("epubcheck failed: %v\n%s", err, report)
	}
	if strings.Contains(string(report), "ERROR") || strings.Contains(string(report), "WARNING") {
		t.Errorf("epubcheck reported problems:\n%s", report)
	}
}

// epubcheckCmd runs the W3C validator on path: `java -jar $EPUBCHECK_JAR` (how
// CI pins it) or an epubcheck on PATH. The test is skipped without either.
func epubcheckCmd(t *testing.T, path string) *exec.Cmd {
	t.Helper()
	if jar := os.Getenv("EPUBCHECK_JAR"); jar != "" {
		return exec.CommandContext(t.Context(), "java", "-jar", jar, path)
	}
	bin, err := exec.LookPath("epubcheck")
	if err != nil {
		t.Skip("epubcheck not installed (set EPUBCHECK_JAR or put epubcheck on PATH)")
	}
	return exec.CommandContext(t.Context(), bin, path)
}
