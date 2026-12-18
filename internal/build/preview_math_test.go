package build

import (
	"os"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/katex"
)

func TestPreviewMathCache(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	const inline = `<span class="math math-inline">$x$</span>`
	const display = `<span class="math math-display">$$x$$</span>`
	const bad = `<span class="math math-inline">$\invalid$</span>`
	cache := &previewMathCache{}
	doc := katex.Document{Cache: cache}
	got, errs := doc.RenderMathSpans(inline + " before " + display)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	markers := []string{inline, display}
	if spans := cache.Load(markers); len(spans) != 2 || spans[0]+" before "+spans[1] != got {
		t.Fatal("missing or incorrect cached formulas")
	}
	if cache.Load([]string{display, inline}) != nil {
		t.Fatal("reordered formulas hit the cache")
	}
	fresh := katex.Document{Cache: cache}
	after, errs := fresh.RenderMathSpans(inline + " after " + display)
	if len(errs) != 0 || strings.Replace(got, " before ", " after ", 1) != after {
		t.Fatal("changed prose or formulas lost")
	}
	if _, errs := doc.RenderMathSpans(bad); len(errs) != 1 || cache.Load([]string{bad}) != nil {
		t.Fatal("failed rendering cached")
	}
	path, _ := previewMathPath(markers)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if cache.Load(markers) != nil {
		t.Fatal("damaged entry trusted")
	}
}
