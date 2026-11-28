package typst

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/pkg/utils"
)

// TestConvertInlineHTML pins what inline HTML elements become.
func TestConvertInlineHTML(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"subscript", "H<sub>2</sub>O", "H#sub[2]O"},
		{"superscript", "x<sup>2</sup> y", "x#super[2] y"},
		{"bold and italic", "<b>b</b> <strong>s</strong> <i>i</i> <em>e</em>", "#strong[b] #strong[s] #emph[i] #emph[e]"},
		{"nested", "<b>a <i>b</i></b>", "#strong[a #emph[b]]"},
		{"markdown inside", "<sub>*x*</sub>", "#sub[#emph[x]]"},
		{"keys", "<kbd>Ctrl</kbd>+<kbd>C</kbd>", "#box(stroke: 0.5pt + luma(150), inset: (x: 0.25em), outset: (y: 0.2em), radius: 0.2em)[Ctrl]\\+#box(stroke: 0.5pt + luma(150), inset: (x: 0.25em), outset: (y: 0.2em), radius: 0.2em)[C]"},
		{"code", "run <code>go test ./...</code> now", "run `go test ./...` now"},
		{"code keeps markdown characters", "<code>a*b*c</code>", "`abc`"},
		{"strike underline mark", "<del>a</del><u>b</u><mark>c</mark>", "#strike[a]#underline[b]#highlight[c]"},
		{"external link", `<a href="https://e.com/x">site</a>`, `#link("https://e.com/x")[site]`},
		{"anchor link", "# Top\n\n<a href=\"#top\">up</a>", "= Top <mdpress:0:top>\n\n#link(<mdpress:0:top>)[up]"},
		{"named anchor keeps its text", `<a name="x">here</a>`, "here"},
		{"link to nothing keeps its text", `<a href="#nowhere">t</a>`, "t"},
		{"other elements keep their text", `a <span style="color:red">b</span> c`, "a b c"},
		{"unclosed element keeps its text", "<b>bold and more", "bold and more"},
		{"stray closing tag", "a</b> b", "a b"},
		{"line break", "a<br>b<br/>c<br />d", "a#linebreak()b#linebreak()c#linebreak()d"},
		{"image", `see <img src="pic.png" alt="A pic"> here`, `see #image("pic.png", alt: "A pic") here`},
		{"image width", `<img src="pic.png" width="200"> <img src="p.png" width="50%"> <img src="w.png" width="2000px">`, `#image("pic.png", width: 150pt) #image("p.png", width: 50%) #image("w.png", width: 100%)`},
		{"remote image falls back to alt", `<img src="https://e.com/x.png" alt="logo">`, "logo"},
		{"image without src", `<img alt="nothing">`, "nothing"},
		{"comment", "a <!-- hidden --> b", "a  b"},
		{"text in tags is escaped", "<b>// #x $5 [y]</b>", `#strong[\/\/ \#x \$5 \[y\]]`},
		{"call followed by paren", "<b>a</b>(b)", "#strong[a];(b)"},
	}
	for _, tt := range tests {
		if got := convert(tt.in); got != tt.want {
			t.Errorf("%s: Convert(%q)\n got: %q\nwant: %q", tt.name, tt.in, got, tt.want)
		}
	}
}

// TestConvertHTMLBlocks pins what block HTML becomes.
func TestConvertHTMLBlocks(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"centered logo", `<p align="center"><img src="logo.png" alt="Logo" width="120"></p>`, `#align(center)[#image("logo.png", width: 90pt, alt: "Logo")]`},
		{"center element", "<center>\nHi\n</center>", "#align(center)[Hi]"},
		{"formatting", "<div>\n<b>Note:</b> use <code>x &lt; y</code> and <a href=\"https://e.com\">this</a>.\n</div>", "#strong[Note:] use `x < y` and #link(\"https://e.com\")[this];."},
		{"paragraphs", "<div><p>One</p><p>Two</p></div>", "One\n\nTwo"},
		{"list items", "<ul>\n<li>a</li>\n<li>b</li>\n</ul>", "a\n\nb"},
		{"table cells", "<table><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>", "a b\n\nc"},
		{"details", "<details>\n<summary>More</summary>\nBody text\n</details>", "More\n\nBody text"},
		{"pre", "<pre>\nline 1\n  line &lt;2&gt;\n</pre>", "```\nline 1\n  line <2>\n```"},
		{"pre with code", "<pre><code>x := 1</code></pre>", "```\nx := 1\n```"},
		{"script and style dropped", "<div>\n<script>alert(1)</script><style>p{}</style>Kept\n</div>", "Kept"},
		{"comment block dropped", "<!-- note -->\n\ntext", "text"},
		{"line break", "<div>a<br>b</div>", "a#linebreak()b"},
		{"rule", "<div>a<hr>b</div>", "a\n\n#line(length: 100%)\n\nb"},
		{"image alone", `<img src="a.png">`, `#image("a.png")`},
		{"enumeration marker escaped", "<p>1. not a list</p>", `1\. not a list`},
		{"math in html", "<div>Area $\\pi r^2$</div>", "Area $π r^(2)$"},
		{"unclosed elements are closed", "<div><b>bold", "#strong[bold]"},
		{"mismatched closing tag", "<div><b>a</i> b</div>", "#strong[a b]"},
		{"empty block emits nothing", "a\n\n<div></div>\n\nb", "a\n\nb"},
	}
	for _, tt := range tests {
		if got := convert(tt.in); got != tt.want {
			t.Errorf("%s: Convert(%q)\n got: %q\nwant: %q", tt.name, tt.in, got, tt.want)
		}
	}
}

func TestScanHTMLTag(t *testing.T) {
	s := `<IMG SRC = "a b.png" alt='x &amp; y' data-x=1 hidden/>`
	tag, ok := scanHTMLTag(s, 0)
	if !ok || tag.name != "img" || !tag.selfClosing || tag.end != len(s) {
		t.Fatalf("scan = %+v, %v", tag, ok)
	}
	if got := tag.attr("src"); got != "a b.png" {
		t.Errorf("src = %q", got)
	}
	if got := tag.attr("alt"); got != "x & y" {
		t.Errorf("alt = %q", got)
	}
	if a, _ := tag.attrSpan("src"); s[a.start:a.end] != `"a b.png"` {
		t.Errorf("src span = %q", s[a.start:a.end])
	}
	for _, bad := range []string{"<", "< b>", "<1>", `<a href="x>`, "<a"} {
		if _, ok := scanHTMLTag(bad, 0); ok {
			t.Errorf("scanHTMLTag(%q) accepted", bad)
		}
	}
}

func TestRewriteHTMLImages(t *testing.T) {
	rewrite := func(d string) (string, bool) {
		if d == "missing.png" {
			return "", false
		}
		return "/root/" + d, true
	}
	tests := []struct {
		name, in, want string
	}{
		{"inline", `a <img src="pic.png" alt="x"> b`, `a <img src="/root/pic.png" alt="x"> b`},
		{"unquoted", `<img src=pic.png>`, `<img src="/root/pic.png">`},
		{"block", "<p align=\"center\">\n  <img alt=\"x\" src='a&amp;b.png'>\n</p>", "<p align=\"center\">\n  <img alt=\"x\" src=\"/root/a&amp;b.png\">\n</p>"},
		{"in a quote", "> <div><img src=\"q.png\"></div>", "> <div><img src=\"/root/q.png\"></div>"},
		{"missing becomes its alt text", `see <img src="missing.png" alt="the *chart*"> here`, `see the &#42;chart&#42; here`},
		{"in code untouched", "`<img src=\"pic.png\">`\n\n```html\n<img src=\"pic.png\">\n```", "`<img src=\"pic.png\">`\n\n```html\n<img src=\"pic.png\">\n```"},
		{"in a comment untouched", "<!-- <img src=\"pic.png\"> -->", "<!-- <img src=\"pic.png\"> -->"},
		{"next to a markdown image", `![m](pic.png) <img src="pic.png">`, `![m](</root/pic.png>) <img src="/root/pic.png">`},
	}
	for _, tt := range tests {
		if got := RewriteImages(tt.in, rewrite); got != tt.want {
			t.Errorf("%s: RewriteImages(%q)\n got: %q\nwant: %q", tt.name, tt.in, got, tt.want)
		}
	}
	// What the rewrite writes converts back to the rewritten path, and the
	// alt text of a missing image reads as written.
	out := RewriteImages(`<img src="my pic.png"> <img src="missing.png" alt="a *b* <c>">`, rewrite)
	if got, want := convert(out), `#image("/root/my pic.png") a \*b\* \<c\>`; got != want {
		t.Errorf("round trip = %q, want %q", got, want)
	}
}

func TestStageHTMLImages(t *testing.T) {
	utils.DisableSSRFCheck()
	t.Cleanup(utils.EnableSSRFCheck)
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	pngData := onePixelPNG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pngData)
	}))
	defer srv.Close()

	root := t.TempDir()
	md := `<p align="center"><img src="` + srv.URL + `/logo.png" alt="Logo"></p>` + "\n\nInline <img src=\"" + srv.URL + "/i.png\">"
	stager, cleanup, err := stageImages([]byte(md), root)
	defer cleanup()
	if err != nil {
		t.Fatal(err)
	}
	for _, dest := range []string{srv.URL + "/logo.png", srv.URL + "/i.png"} {
		path, ok := stager.resolve(dest)
		if !ok {
			t.Fatalf("%s was not staged", dest)
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err != nil {
			t.Errorf("%s: %v", dest, err)
		}
	}
}

// TestHTMLDocumentCompiles compiles a document full of raw HTML with the
// real typst CLI.
func TestHTMLDocumentCompiles(t *testing.T) {
	requireTypst(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), onePixelPNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	var md strings.Builder
	for _, tt := range []string{
		`<p align="center"><img src="pic.png" alt="Logo" width="120"></p>`,
		"<div align=\"right\">\n<b>Bold <i>both</i></b> <kbd>Ctrl</kbd>+<kbd>]</kbd> H<sub>2</sub>O x<sup>[1]</sup>\n</div>",
		"<details>\n<summary>Click</summary>\n\nMarkdown *inside*.\n\n</details>",
		"<table>\n<tr><th>a // b</th><td>#c $d</td></tr>\n</table>",
		"<pre>\n```\nfence inside pre\n```\n</pre>",
		"Inline <b>unclosed and <i>nested</b> text</i> with <a href=\"#x\">dead</a> and <code>`tick`</code>.",
		"<div>Text <img src=\"pic.png\" width=\"50%\"> and <br> more</div>",
		"<!-- a comment --><span>after</span>",
		"<div><b>1. </b>looks like a list</div>",
		"<center>\n<a href=\"https://example.com\"><img src=\"pic.png\" alt=\"linked\"></a>\n</center>",
	} {
		md.WriteString(tt + "\n\n")
	}
	body := convert(md.String())
	typ := filepath.Join(dir, "doc.typ")
	if err := os.WriteFile(typ, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	compileTypstFile(t, dir, typ, body)
}
