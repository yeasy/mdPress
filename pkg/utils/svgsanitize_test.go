package utils

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSanitizeSVGRemovesActiveContent(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		mustNot []string
		must    []string
	}{
		{
			name:    "script element",
			in:      `<svg><script>alert(1)</script><text>中文</text></svg>`,
			mustNot: []string{"<script", "alert"},
			must:    []string{"<text>中文</text>"},
		},
		{
			name:    "event handler attributes",
			in:      `<svg onload="alert(1)"><rect ONCLICK="x()" width="1"/></svg>`,
			mustNot: []string{"onload", "onclick", "ONCLICK", "alert"},
			must:    []string{`width="1"`},
		},
		{
			name:    "foreignObject with html",
			in:      `<svg><foreignObject><div onmouseover="x()">hi</div><img src=x onerror=alert(1)></foreignObject></svg>`,
			mustNot: []string{"foreignObject", "<div", "onerror", "<img"},
		},
		{
			name:    "javascript href on anchor, including xlink and obfuscation",
			in:      `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a href="java&#x09;script:alert(1)"><text>a</text></a><a xlink:href=" JavaScript:alert(2)"><text>b</text></a><a href="https://example.com/"><text>c</text></a></svg>`,
			mustNot: []string{"script:", "alert"},
			must:    []string{`href="https://example.com/"`},
		},
		{
			name:    "external use is dropped, fragment use kept",
			in:      `<svg><use href="https://evil.example/x.svg#a"/><use xlink:href="#local"/></svg>`,
			mustNot: []string{"evil.example"},
			must:    []string{`xlink:href="#local"`},
		},
		{
			name:    "data href only for images",
			in:      `<svg><a href="data:text/html,<script>alert(1)</script>"><text>x</text></a><image href="data:image/png;base64,AAAA"/><image href="data:text/html;base64,AAAA"/></svg>`,
			mustNot: []string{"text/html"},
			must:    []string{"data:image/png;base64,AAAA"},
		},
		{
			name:    "style element with import is dropped",
			in:      `<svg><style>@import url(https://evil.example/x.css); text{fill:red}</style><text>x</text></svg>`,
			mustNot: []string{"@import", "evil.example"},
		},
		{
			name:    "style element with javascript url is dropped",
			in:      `<svg><style>text{background:url(javascript:alert(1))}</style></svg>`,
			mustNot: []string{"javascript"},
		},
		{
			name: "benign style element kept",
			in:   `<svg><style>text > tspan{fill:red}</style></svg>`,
			must: []string{"<style>", "fill:red"},
		},
		{
			name:    "external url in presentation attribute dropped, fragment kept",
			in:      `<svg><rect fill="url(https://evil.example/p#x)"/><rect fill="url(#grad)"/><rect style="fill:url( 'https://evil.example/' )"/></svg>`,
			mustNot: []string{"evil.example"},
			must:    []string{`fill="url(#grad)"`},
		},
		{
			name:    "animation elements cannot rewrite href",
			in:      `<svg><a href="#x"><set attributeName="href" to="javascript:alert(1)"/><animate attributeName="href" values="javascript:alert(1)"/><text>x</text></a></svg>`,
			mustNot: []string{"<set", "<animate", "javascript"},
		},
		{
			name:    "breakout html element ends svg",
			in:      `<svg><style><img src=x onerror=alert(1)></style></svg>`,
			mustNot: []string{"<img", "onerror"},
		},
		{
			name:    "xml declaration and doctype are dropped",
			in:      `<?xml version="1.0"?><!DOCTYPE svg><svg viewBox="0 0 10 10"><!-- c --><path d="M0 0"/></svg>`,
			mustNot: []string{"<?xml", "DOCTYPE", "<!--"},
			must:    []string{`viewBox="0 0 10 10"`, "<path"},
		},
		{
			name:    "feImage external reference dropped",
			in:      `<svg><filter id="f"><feImage href="https://evil.example/track.png"/></filter></svg>`,
			mustNot: []string{"evil.example"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SanitizeSVG(tt.in)
			if err != nil {
				t.Fatalf("SanitizeSVG: %v", err)
			}
			if !strings.HasPrefix(got, "<svg") {
				t.Errorf("output should start with <svg, got %q", got)
			}
			for _, s := range tt.mustNot {
				if strings.Contains(got, s) {
					t.Errorf("output contains %q: %s", s, got)
				}
			}
			for _, s := range tt.must {
				if !strings.Contains(got, s) {
					t.Errorf("output missing %q: %s", s, got)
				}
			}
		})
	}
}

func TestSanitizeSVGNoSVG(t *testing.T) {
	if _, err := SanitizeSVG(`<p>not an svg</p>`); !errors.Is(err, ErrNoSVGElement) {
		t.Fatalf("expected ErrNoSVGElement, got %v", err)
	}
}

func FuzzSanitizeSVG(f *testing.F) {
	f.Add(`<svg onload=alert(1)><script>x</script></svg>`)
	f.Add(`<svg><a href="javascript:x"><text>t</text></a></svg>`)
	f.Add(`<svg><foreignObject><img src=x onerror=y></foreignObject></svg>`)
	f.Fuzz(func(t *testing.T, in string) {
		out, err := SanitizeSVG(in)
		if err != nil {
			return
		}
		// Re-parse the output the way a browser would and verify the
		// invariants still hold on the tree it builds: sanitizing is
		// idempotent and nothing active survived.
		root, err := sanitizeSVGTree(out)
		if err != nil {
			t.Fatalf("sanitized output no longer parses as svg: %v\n%s", err, out)
		}
		var check func(n *html.Node)
		check = func(n *html.Node) {
			if n.Type == html.ElementNode {
				if n != root && !svgElementAllowed(n) {
					t.Fatalf("disallowed element <%s> survived: %s", n.Data, out)
				}
				for _, a := range n.Attr {
					if strings.HasPrefix(strings.ToLower(a.Key), "on") || hasScriptScheme(normalizeURLish(a.Val)) {
						t.Fatalf("unsafe attribute %s=%q survived: %s", a.Key, a.Val, out)
					}
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				check(c)
			}
		}
		check(root)
		again, err := SanitizeSVG(out)
		if err != nil || again != out {
			t.Fatalf("sanitizing is not idempotent:\n%s\n%s", out, again)
		}
	})
}

// A local SVG with CJK text is inlined (so it can use the page's CJK fonts),
// which is exactly where script in it would run. It must be sanitized.
func TestProcessImagesInlinedLocalCJKSVGIsSanitized(t *testing.T) {
	dir := t.TempDir()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)" width="80"><script>alert(2)</script><text textLength="10">中文</text></svg>`
	if err := os.WriteFile(filepath.Join(dir, "d.svg"), []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := ProcessImagesWithOptions(`<p><img src="d.svg" alt="d"></p>`, dir, ImageProcessingOptions{EmbedLocalAsBase64: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "<svg") || !strings.Contains(out, "中文") {
		t.Fatalf("local CJK svg should still be inlined: %s", out)
	}
	for _, bad := range []string{"onload", "<script", "alert", "textLength"} {
		if strings.Contains(out, bad) {
			t.Errorf("inlined svg contains %q: %s", bad, out)
		}
	}
	if !strings.Contains(out, "CJK-Embedded") || !strings.Contains(out, "display:inline") {
		t.Errorf("inlined svg lost its CJK style/display tweaks: %s", out)
	}
}

// Remote SVGs are third-party content: never inline them, whatever they hold.
func TestProcessImagesNeverInlinesRemoteSVG(t *testing.T) {
	disableSSRF(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><script>alert(2)</script><text>中文</text></svg>`))
	}))
	defer server.Close()

	out, err := ProcessImagesWithOptions(`<img src="`+server.URL+`/badge.svg">`, t.TempDir(), ImageProcessingOptions{
		EmbedRemoteAsBase64: true,
		CacheDir:            t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "<svg") || strings.Contains(out, "<script") {
		t.Fatalf("remote svg was inlined into the page: %s", out)
	}
	if !strings.Contains(out, `src="data:image/svg+xml;base64,`) {
		t.Fatalf("remote svg should be embedded as an <img> data URI: %s", out)
	}
}
