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

// TestServeSitePublishesTheGlossaryPage pins the preview to the build's
// chapter assembly. serve ran its own chapter loop without the glossary
// appendix, so the preview had no glossary page and every highlighted term
// linked to nothing.
func TestServeSitePublishesTheGlossaryPage(t *testing.T) {
	cfg := writeGlossaryBook(t)
	out := filepath.Join(t.TempDir(), "_book")
	if _, err := buildSiteForServe(context.Background(), cfg, out, slog.New(slog.DiscardHandler)); err != nil {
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
	render, err := buildSiteForServe(context.Background(), cfg, out, slog.New(handler))
	if err != nil {
		t.Fatalf("buildSiteForServe: %v", err)
	}
	if got := handler.count("Image could not be embedded; it will be broken in the output"); got != 0 {
		t.Errorf("the preview's site build embedded images (%d embedding warnings)", got)
	}
	if _, err := os.Stat(filepath.Join(out, "standalone.html")); err == nil {
		t.Error("standalone.html was written synchronously, on the save-to-reload path")
	}

	html, err := render(context.Background())
	if err != nil {
		t.Fatalf("render standalone: %v", err)
	}
	if !strings.Contains(string(html), `src="data:image/png;base64,`) {
		t.Error("standalone HTML does not embed the book's images")
	}
}

// TestStandaloneWriter checks the background writer: it writes the file once
// the render finishes, and a cancel stops a pending render without writing.
func TestStandaloneWriter(t *testing.T) {
	dir := t.TempDir()
	w := &standaloneWriter{logger: slog.New(slog.DiscardHandler)}

	w.Start(context.Background(), func(context.Context) ([]byte, error) { return []byte("<html>ok</html>"), nil }, dir)
	w.Wait()
	got, err := os.ReadFile(filepath.Join(dir, "standalone.html"))
	if err != nil || string(got) != "<html>ok</html>" {
		t.Fatalf("standalone.html = %q, %v; want the rendered page", got, err)
	}

	if err := os.Remove(filepath.Join(dir, "standalone.html")); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	w.Start(context.Background(), func(ctx context.Context) ([]byte, error) {
		close(started)
		<-ctx.Done()
		return []byte("stale"), nil
	}, dir)
	<-started
	canceled := make(chan struct{})
	go func() { w.Cancel(); close(canceled) }()
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("Cancel did not stop a pending render")
	}
	if _, err := os.Stat(filepath.Join(dir, "standalone.html")); err == nil {
		t.Error("a canceled render still wrote standalone.html")
	}
}
