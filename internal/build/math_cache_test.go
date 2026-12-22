package build

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/katex"
)

func TestMathCache(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	const inline = `<span class="math math-inline">$x$</span>`
	const display = `<span class="math math-display">$$x$$</span>`
	const bad = `<span class="math math-inline">$\invalid$</span>`
	cache := newMathCache()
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
	path, _ := mathCachePath(markers)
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

// Every format reuses formulas typeset for another one.
func TestFormatsShareTypesetFormulas(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	const reused = `<span class="katex">REUSED</span>`
	newMathCache().Store([]string{`<span class="math math-inline">$x^2$</span>`}, []string{reused})
	out := buildLanguages(t, "", []string{"site", "html", "epub"},
		[3]any{"en", "English", [][2]string{{"one.md", "# One\n\nBefore $x^2$ after.\n"}}})

	var reusedIn []string
	note := func(name string, data []byte) {
		if strings.Contains(string(data), "REUSED") {
			reusedIn = append(reusedIn, path.Base(name))
		}
	}
	err := filepath.WalkDir(out, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		note(filepath.ToSlash(name), data)
		if filepath.Ext(name) != ".epub" {
			return nil
		}
		book, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return err
		}
		for _, file := range book.File {
			r, err := file.Open()
			if err != nil {
				return err
			}
			chapter, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			note(file.Name, chapter)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"index.html", "English-Book.html", "ch001.xhtml"} {
		if !slices.Contains(reusedIn, want) {
			t.Errorf("%s has the formula typeset again; reused in %v", want, reusedIn)
		}
	}
}

// Formulas survive an update of mdPress; caching can still be turned off.
func TestMathCacheKey(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("MDPRESS_CACHE_DIR", cache)
	path, _ := mathCachePath([]string{"a"})
	previous := Version
	defer func() { Version = previous }()
	Version = "99.0.0"
	if updated, _ := mathCachePath([]string{"a"}); updated != path {
		t.Error("a new mdPress version discards the typeset formulas")
	}
	if other, _ := mathCachePath([]string{"a", "b"}); other == path {
		t.Error("different formulas share an entry")
	}
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	if newMathCache() != nil {
		t.Error("a disabled cache must stay unused")
	}
}
