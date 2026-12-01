package katex

import (
	"regexp"
	"strings"
	"testing"
)

func renderForTest(t *testing.T, tex string, display bool) string {
	t.Helper()
	r, err := NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	out, err := r.Render(tex, display)
	if err != nil {
		t.Fatalf("render %q: %v", tex, err)
	}
	return out
}

func TestUsedFontFamilies(t *testing.T) {
	cases := []struct {
		tex  string
		want []string
	}{
		{`E = mc^2`, []string{"KaTeX_Main", "KaTeX_Math"}},
		{`\mathbb{R}`, []string{"KaTeX_AMS", "KaTeX_Main"}},
		{`\mathcal{L}`, []string{"KaTeX_Caligraphic", "KaTeX_Main"}},
		{`\mathfrak{g}`, []string{"KaTeX_Fraktur", "KaTeX_Main"}},
		{`\texttt{x}`, []string{"KaTeX_Main", "KaTeX_Typewriter"}},
		{`\mathsf{A}`, []string{"KaTeX_Main", "KaTeX_SansSerif"}},
		{`\mathscr{F}`, []string{"KaTeX_Main", "KaTeX_Script"}},
		{`\left(\frac{a}{b}\right)`, []string{"KaTeX_Main", "KaTeX_Math", "KaTeX_Size1"}},
		{`\Bigg(`, []string{"KaTeX_Main", "KaTeX_Size4"}},
		{`\sum_{i=1}^n`, []string{"KaTeX_Main", "KaTeX_Math", "KaTeX_Size1"}},
	}
	for _, tc := range cases {
		markup := renderForTest(t, tc.tex, false)
		used, err := UsedFontFamilies(markup)
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(SortedFamilies(used), ",")
		for _, w := range tc.want {
			if !used[w] {
				t.Errorf("%s: missing %s (got %s)", tc.tex, w, got)
			}
		}
		if len(used) > len(tc.want)+1 {
			t.Errorf("%s: too many families %s, want about %v", tc.tex, got, tc.want)
		}
	}
	if used, _ := UsedFontFamilies(`<p class="plain">no math</p>`); len(used) != 0 {
		t.Errorf("markup without KaTeX needs no fonts, got %v", used)
	}
}

// TestSubsetAssets: the stylesheet only declares the faces that ship, so a
// self-contained format never references a missing file.
func TestSubsetAssets(t *testing.T) {
	assets, err := SubsetAssets(renderForTest(t, `x^2`, false))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	var css string
	for _, a := range assets {
		files[a.Path] = true
		if a.Path == "katex.min.css" {
			css = string(a.Data)
		}
		if strings.HasSuffix(a.Path, ".js") {
			t.Errorf("scripts must not ship: %s", a.Path)
		}
	}
	if !files["LICENSE"] || css == "" {
		t.Fatalf("license and stylesheet must ship: %v", files)
	}
	refs := regexp.MustCompile(`url\((fonts/[^)]+)\)`).FindAllStringSubmatch(css, -1)
	if len(refs) != 6 {
		t.Errorf("want 6 faces (Main + Math) declared, got %d", len(refs))
	}
	for _, m := range refs {
		if !files[m[1]] {
			t.Errorf("stylesheet references %s but it is not shipped", m[1])
		}
	}
	for p := range files {
		if strings.HasPrefix(p, "fonts/") && !strings.Contains(css, "url("+p+")") {
			t.Errorf("%s ships but nothing references it", p)
		}
	}
}
