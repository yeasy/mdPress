package build

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/renderer"
	"github.com/yeasy/mdpress/pkg/utils"
)

// hangingImageServer serves an image URL that never answers until the client
// gives up. requested is closed on the first request.
func hangingImageServer(t *testing.T) (url string, requested <-chan struct{}) {
	t.Helper()
	got := make(chan struct{})
	var once sync.Once
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(got) })
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	utils.DisableSSRFCheck()
	t.Cleanup(utils.EnableSSRFCheck)
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	return srv.URL + "/slow.png", got
}

// writeRemoteImageBook writes a one-chapter book whose only image is remote.
func writeRemoteImageBook(t *testing.T, imageURL string) *config.BookConfig {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: \"Remote\"\nchapters:\n  - title: One\n    file: one.md\n")
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\n![remote]("+imageURL+")\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// cancelDuringDownload cancels a build once it waits for the image and returns
// its error. Only the time after the cancel is limited: a loaded machine can
// take long to reach the download.
func cancelDuringDownload(t *testing.T, requested <-chan struct{}, cancel context.CancelFunc, done <-chan error) error {
	t.Helper()
	select {
	case <-requested:
	case err := <-done:
		t.Fatalf("the build ended before it asked for the image: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("canceling the build did not abort the image download")
		return nil
	}
}

// Canceling a build (Ctrl+C) must abort remote image downloads in the chapter
// pipeline instead of waiting out the HTTP timeout and its retries.
func TestChapterPipelineCancelAbortsImageDownload(t *testing.T) {
	imageURL, requested := hangingImageServer(t)
	cfg := writeRemoteImageBook(t, imageURL)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	orchestrator, err := newBuildOrchestrator(cfg, LocalTrust(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer orchestrator.cleanupPlugins()

	done := make(chan error, 1)
	go func() {
		_, err := assembleBook(ctx, orchestrator)
		done <- err
	}()
	if err := cancelDuringDownload(t, requested, cancel, done); !errors.Is(err, context.Canceled) {
		t.Errorf("assembleBook() error = %v, want context.Canceled", err)
	}
}

// The ePub generator downloads remote images itself while packaging; it must
// stop when the build is canceled too.
func TestEpubBuildCancelAbortsImageDownload(t *testing.T) {
	imageURL, requested := hangingImageServer(t)
	cfg := writeRemoteImageBook(t, imageURL)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The pipeline inlines remote images it can download; one it could not
	// reaches the ePub builder as a plain URL, which the builder retries.
	bc := &buildContext{
		Config: cfg,
		ChaptersHTML: []renderer.ChapterHTML{{
			Title:   "One",
			ID:      "one",
			Content: `<h2>One</h2><p><img src="` + imageURL + `" alt="remote"></p>`,
		}},
		ChapterFiles: []string{"one.md"},
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	out := filepath.Join(t.TempDir(), "book")
	done := make(chan error, 1)
	go func() { done <- (&epubBuilder{}).Build(ctx, bc, out) }()
	if err := cancelDuringDownload(t, requested, cancel, done); !errors.Is(err, context.Canceled) {
		t.Errorf("epub Build() error = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(out + ".epub"); err == nil {
		t.Error("a canceled ePub build should not write the book")
	}
}
