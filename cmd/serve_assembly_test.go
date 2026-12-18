package cmd

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
)

func TestServeKeepsSourceTitleAnchors(t *testing.T) {
	book, out := t.TempDir(), t.TempDir()
	writeProject(t, book, map[string]string{
		"SUMMARY.md":    "# Summary\n\n* [Overview](part/first.md)\n* [Overview](second.md)\n* [回程](end.md)\n",
		"part/first.md": "# Overview\n\n[Next](../second.md#overview)\n",
		"second.md":     "# Overview\n\n[Home](part/first.md#overview)\n",
		"end.md":        "# 回程\n\n[再次出发](#回程)\n",
	})
	cfg, err := config.Discover(t.Context(), book)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildSiteForServe(t.Context(), cfg, localTrust(), out, slog.New(slog.DiscardHandler), nil); err != nil {
		t.Fatal(err)
	}
	for file, id := range map[string]string{"index.html": "overview", "part/first.html": "overview", "second.html": "overview", "end.html": "回程"} {
		html := readProjectFile(t, out, file)
		if strings.Count(html, ` id="`+id+`"`) != 1 {
			t.Errorf("%s must retain a single target for the original title #%s", file, id)
		}
	}
}

func TestSiteTitlesDoNotDuplicateReadingControlsOrExistingTargets(t *testing.T) {
	book, out := t.TempDir(), t.TempDir()
	headings := []string{
		"Page TOC", "Page TOC Nav", "Search Input", "Search Results", "Search Status", "Search Overlay",
		"Header Search Btn", "Chapter Menu", "Sidebar Nav", "Sidebar Resize Handle", "Route Progress",
	}
	writeProject(t, book, map[string]string{
		"SUMMARY.md":      "# Summary\n\n* [Page TOC](reader.md)\n* [Manual](manual.md)\n* [Legacy](legacy.md)\n* [Main Content](main-content.md)\n",
		"reader.md":       "# " + strings.Join(headings, "\n\n## ") + "\n",
		"manual.md":       "# Manual\n\n<h2 id='manual'>More</h2>\n",
		"legacy.md":       "# Legacy\n\n<a name=\"legacy\"></a>\n",
		"main-content.md": "# Main Content\n",
	})
	cfg, err := config.Discover(t.Context(), book)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildSiteForServe(t.Context(), cfg, localTrust(), out, slog.New(slog.DiscardHandler), nil); err != nil {
		t.Fatal(err)
	}
	home := readProjectFile(t, out, "index.html")
	for _, heading := range headings {
		id := strings.ToLower(strings.ReplaceAll(heading, " ", "-"))
		if strings.Count(home, ` id="`+id+`"`) != 1 {
			t.Errorf("reader controls must not claim the heading #%s", id)
		}
	}
	for _, id := range []string{"manual", "legacy", "main-content"} {
		if strings.Contains(readProjectFile(t, out, id+".html"), `<h1 id="`+id+`"`) {
			t.Errorf("the chapter title must not claim the existing anchor #%s", id)
		}
	}
}

func TestServeReservedChapterPaths(t *testing.T) {
	book, out := t.TempDir(), t.TempDir()
	writeProject(t, book, map[string]string{
		"SUMMARY.md":    "# Summary\n\n* [Start](part/first.md)\n* [One](index.md)\n* [Two](404.md)\n* [Three](standalone.md)\n",
		"part/first.md": "# Start\n\n[One](../index.md#top) [Two](../404.md#top) [Three](../standalone.md#top)\n",
		"index.md":      "# One\n\n## Top\n\nIndex passage.\n",
		"404.md":        "# Two\n\n## Top\n\nError passage.\n",
		"standalone.md": "# Three\n\n## Top\n\nDownload passage.\n",
	})
	cfg, err := config.Discover(t.Context(), book)
	if err != nil {
		t.Fatal(err)
	}
	built, err := buildSiteForServe(t.Context(), cfg, localTrust(), out, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatal(err)
	}
	home := readProjectFile(t, out, "index.html")
	search := readProjectFile(t, out, "search-index.json")
	for stem, text := range map[string]string{"index": "Index passage", "404": "Error passage", "standalone": "Download passage"} {
		page := built.pages[stem+".md"]
		if page == "" || page == stem+".html" {
			t.Errorf("%s.md must have a distinct chapter page, got %q", stem, page)
			continue
		}
		if !strings.Contains(home, `href="`+page+`#top"`) || !strings.Contains(search, `"f":"`+page+`"`) ||
			!strings.Contains(readProjectFile(t, out, page), text) {
			t.Errorf("the home link, search and preview for %s.md must all reach %q", stem, page)
		}
	}
}

// TestServeSitePublishesTheGlossaryPage pins the preview to the build's
// chapter assembly. serve ran its own chapter loop without the glossary
// appendix, so the preview had no glossary page and every highlighted term
// linked to nothing.
func TestServeSitePublishesTheGlossaryPage(t *testing.T) {
	cfg := writeGlossaryBook(t)
	out := filepath.Join(t.TempDir(), "_book")
	if _, err := buildSiteForServe(context.Background(), cfg, localTrust(), out, slog.New(slog.DiscardHandler), nil); err != nil {
		t.Fatalf("buildSiteForServe: %v", err)
	}

	glossaryPage, err := os.ReadFile(filepath.Join(out, siteGlossaryPageName))
	if err != nil {
		t.Fatalf("the preview has no glossary page: %v", err)
	}
	if !strings.Contains(string(glossaryPage), `id="glossary-api"`) {
		t.Error("the glossary page does not define the term anchors")
	}
	intro, err := os.ReadFile(filepath.Join(out, "intro.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(intro), `href="glossary.html#glossary-api"`) {
		t.Error("the chapter's glossary term does not link to the glossary page")
	}
}

// TestServeSiteBuildLeavesImagesAsFiles checks that a preview rebuild no
// longer base64-encodes the book's images: the site does not need it, and on
// a picture-heavy book that was most of the save-to-reload time. The
// standalone HTML still embeds them, from the render function serve runs in
// the background.
func TestServeSiteBuildLeavesImagesAsFiles(t *testing.T) {
	dir := writeImageBook(t)
	// An empty image cannot be embedded, so any attempt to embed one shows up
	// as a warning.
	if err := os.WriteFile(filepath.Join(dir, "assets", "empty.png"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\n![pic](assets/pic.png)\n\n![empty](assets/empty.png)\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	handler := &recordingHandler{counts: map[string]int{}}
	out := filepath.Join(t.TempDir(), "_book")
	built, err := buildSiteForServe(context.Background(), cfg, localTrust(), out, slog.New(handler), nil)
	if err != nil {
		t.Fatalf("buildSiteForServe: %v", err)
	}
	if got := handler.count("Image could not be embedded; it will be broken in the output"); got != 0 {
		t.Errorf("the preview's site build embedded images (%d embedding warnings)", got)
	}
	if _, err := os.Stat(filepath.Join(out, "standalone.html")); err == nil {
		t.Error("standalone.html was written synchronously, on the save-to-reload path")
	}

	html, err := built.standalone(context.Background())
	if err != nil {
		t.Fatalf("render standalone: %v", err)
	}
	if !strings.Contains(string(html), `src="data:image/png;base64,`) {
		t.Error("standalone HTML does not embed the book's images")
	}
}

// TestStandaloneWriter checks the background writer: it writes the file once
// the render finishes, and only the latest render ever writes.
func TestStandaloneWriter(t *testing.T) {
	dir := t.TempDir()
	w := &standaloneWriter{logger: slog.New(slog.DiscardHandler)}
	page := filepath.Join(dir, "standalone.html")

	w.Start(context.Background(), func(context.Context) ([]byte, error) { return []byte("<html>ok</html>"), nil }, dir)
	w.Wait()
	got, err := os.ReadFile(page)
	if err != nil || string(got) != "<html>ok</html>" {
		t.Fatalf("standalone.html = %q, %v; want the rendered page", got, err)
	}

	// A render that ignores cancellation and finishes late must not
	// overwrite the page of the render that superseded it, and Cancel must
	// not wait for it: the rebuild that cancels it would otherwise stall
	// behind a render of a book that is already stale.
	release := make(chan struct{})
	w.Start(context.Background(), func(context.Context) ([]byte, error) {
		<-release
		return []byte("stale"), nil
	}, dir)
	canceled := make(chan struct{})
	go func() { w.Cancel(); close(canceled) }()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel waited for a superseded render to finish")
	}
	w.Start(context.Background(), func(context.Context) ([]byte, error) { return []byte("fresh"), nil }, dir)
	close(release)
	w.Wait()
	if got, _ := os.ReadFile(page); string(got) != "fresh" {
		t.Errorf("standalone.html = %q, want the latest render's page", got)
	}
}

// The live preview keeps a page whose link points at a file a site does not
// publish, marking the link with the reason. A build still refuses it.
func TestServeToleratesUnpublishableAttachment(t *testing.T) {
	book, out := t.TempDir(), t.TempDir()
	writeProject(t, book, map[string]string{
		"SUMMARY.md":         "# Summary\n\n* [One](one.md)\n",
		"one.md":             "# One\n\nSee [the config](examples/site.yaml) and [the data](examples/data.csv).\n",
		"examples/site.yaml": "a: 1\n",
		"examples/data.csv":  "a,b\n",
	})
	cfg, err := config.Discover(t.Context(), book)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := buildSiteForServe(t.Context(), cfg, localTrust(), out, slog.New(slog.DiscardHandler), nil); err != nil {
		t.Fatalf("the live preview must survive the link: %v", err)
	}
	page, err := os.ReadFile(filepath.Join(out, "one.html"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(page)
	if !strings.Contains(text, `<span class="attachment-unavailable" title="site does not package this file type;`) ||
		!strings.Contains(text, `>the config</span>`) || strings.Contains(text, `href="examples/site.yaml"`) {
		t.Errorf("the unpublishable link should be marked text:\n%s", text)
	}
	if !strings.Contains(text, `data.csv"`) || strings.Contains(text, `>the data</span>`) {
		t.Errorf("a publishable download on the same page must stay a link")
	}
}
