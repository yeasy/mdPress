package build

import (
	"context"
	"crypto/rand"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/mermaid"
)

var (
	diagramID   = regexp.MustCompile(`mermaid-[0-9a-f]{12}`)
	description = regexp.MustCompile(`<meta (?:name|property)="(?:og:|twitter:)?description" content="[^"]*">`)
)

// draftMermaid is the fake engine with the cache that a draft needs.
func draftMermaid(t *testing.T) *atomic.Int64 {
	t.Helper()
	calls := installFakeMermaid(t, nil)
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	return calls
}

func writeDraftBook(t *testing.T, languages bool) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"SUMMARY.md":   "# Summary\n\n* [Start](README.md)\n* [Empty](empty.md)\n* [Plain](plain.md)\n* [Sums](part/sums.md)\n* [Both](part/both.md)\n",
		"README.md":    "# Start\n\n$a_{first}$\n\n```mermaid\nflowchart LR\n  first --> page\n```\n",
		"empty.md":     "",
		"plain.md":     "# Plain\n\nOnly words, see [Both](part/both.md).\n",
		"part/sums.md": "# Sums\n\n$$\\sum_{i=1}^{n} i$$\n\nand $\\mathbb{R}$\n\n`<div class=\"mermaid\">`\n",
		"part/both.md": "# Both\n\n$\\mathfrak{g}$\n\n```mermaid\nsequenceDiagram\n  A->>B: both\n```\n\n```mermaid\nflowchart LR\n  second --> one\n```\n",
	}
	if languages {
		files["LANGS.md"] = "# Languages\n\n* [One](.)\n* [English](en)\n"
		files["en/SUMMARY.md"] = "# Summary\n\n* [Start](README.md)\n* [More](more.md)\n"
		files["en/README.md"] = "# English\n\n$e_{n}$\n"
		files["en/more.md"] = "# More\n\n```mermaid\nflowchart LR\n  english --> page\n```\n"
	}
	tag := rand.Text() // The process remembers what it has drawn.
	for name, text := range files {
		text = strings.ReplaceAll(text, "flowchart LR\n", "flowchart LR\n  "+tag+"\n")
		text = strings.ReplaceAll(text, "sequenceDiagram\n", "sequenceDiagram\n  %% "+tag+"\n")
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func sitePages(t *testing.T, dir string) map[string]string {
	t.Helper()
	pages := map[string]string{}
	err := filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(file) != ".html" {
			return err
		}
		data, err := os.ReadFile(file)
		rel, _ := filepath.Rel(dir, file)
		pages[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return pages
}

// Every page a draft serves is the page a complete build makes, and the build
// that replaces the draft finds all of the work done.
func TestDraftServesTheFinishedPages(t *testing.T) {
	for name, languages := range map[string]bool{"one language": false, "two languages": true} {
		t.Run(name, func(t *testing.T) {
			drawn := draftMermaid(t)
			ctx, logger, dir := context.Background(), slog.New(slog.DiscardHandler), writeDraftBook(t, languages)
			load := func() *config.BookConfig {
				cfg, err := config.Discover(ctx, dir)
				if err != nil {
					t.Fatal(err)
				}
				return cfg
			}
			out := filepath.Join(t.TempDir(), "site")
			shared := Resources{Memory: NewPreviewMemory(out), Run: RunSettings{Quiet: true}}
			first := shared
			first.Draft = true
			built, err := BuildPreview(ctx, load(), first, out, logger, false)
			if err != nil {
				t.Fatal(err)
			}
			if built.Draft == nil || built.Standalone != nil {
				t.Fatalf("a book with formulas and diagrams was not built as a draft: %+v", built)
			}
			defer built.Draft.Close()
			if drawn.Load() != 0 {
				t.Errorf("the draft waited for %d diagrams", drawn.Load())
			}
			if index, err := os.ReadFile(filepath.Join(out, "search-index.json")); err != nil || strings.Contains(string(index), "flowchart") {
				t.Errorf("the draft's search finds the source of diagrams (%v)", err)
			}
			left, shown := sitePages(t, out), map[string]string{}
			for page, html := range left {
				shown[page] = built.Draft.Finish(page, html)
				if strings.Contains(shown[page], katex.SpanMarker) || mermaid.CountDiagrams(shown[page]) > 0 {
					t.Errorf("%s is served unfinished", page)
				}
			}
			if left["plain.html"] != shown["plain.html"] || left["part/both.html"] == shown["part/both.html"] {
				t.Error("the wrong pages were finished")
			}
			if fonts, _ := filepath.Glob(filepath.Join(out, "assets", "katex-*", "fonts", "*Fraktur*")); len(fonts) == 0 {
				t.Error("a formula of the draft has no font")
			}
			built.Draft.FinishAll(ctx)
			before := drawn.Load()

			next := filepath.Join(t.TempDir(), "next")
			if built, err = BuildPreview(ctx, load(), shared, next, logger, false); err != nil {
				t.Fatal(err)
			}
			if built.Draft != nil || drawn.Load() != before {
				t.Errorf("the complete build drew %d diagrams again", drawn.Load()-before)
			}
			for page, want := range sitePages(t, next) {
				if strings.HasPrefix(page, "en/") {
					// The ids of diagrams in the other languages are their own.
					want, shown[page] = diagramID.ReplaceAllString(want, ""), diagramID.ReplaceAllString(shown[page], "")
				}
				// The words in a drawing are part of a page's description, which
				// no reader sees. A draft has no drawings yet.
				want, shown[page] = description.ReplaceAllString(want, ""), description.ReplaceAllString(shown[page], "")
				if shown[page] != want {
					at := 0
					for at < min(len(want), len(shown[page])) && want[at] == shown[page][at] {
						at++
					}
					t.Errorf("%s changes once the draft is replaced, from\n%.200q to\n%.200q", page, shown[page][max(0, at-60):], want[max(0, at-60):])
				}
			}
			// Everything is in the cache now: the book opens complete.
			if built, err = BuildPreview(ctx, load(), first, filepath.Join(t.TempDir(), "again"), logger, false); err != nil || built.Draft != nil {
				t.Errorf("a finished book was opened as a draft (%v)", err)
			}
		})
	}
}

func TestFinishAllStopsWhenTheBookChanges(t *testing.T) {
	drawn := draftMermaid(t)
	dir, out := writeDraftBook(t, false), filepath.Join(t.TempDir(), "site")
	cfg, err := config.Discover(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	built, err := BuildPreview(context.Background(), cfg, Resources{Draft: true}, out, slog.New(slog.DiscardHandler), false)
	if err != nil || built.Draft == nil {
		t.Fatalf("no draft (%v)", err)
	}
	defer built.Draft.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	built.Draft.FinishAll(ctx)
	if drawn.Load() != 0 {
		t.Errorf("%d diagrams were drawn for a book that is built again", drawn.Load())
	}
}
