package build

import (
	"archive/zip"
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// A missing image is reported once per build, by the chapter pipeline. The
// embedding pass for the standalone HTML walks the same <img> tags again and
// must not repeat the warning.
func TestBuildReportsMissingImageOnce(t *testing.T) {
	dir := writeImageBook(t)
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\n![pic](assets/pic.png)\n\n![gone](assets/missing.png)\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	handler := &recordingHandler{counts: map[string]int{}}
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	if err := executeBuildForConfig(context.Background(), cfg, localResources(), []string{"html"}, out, "", slog.New(handler)); err != nil {
		t.Fatalf("build: %v", err)
	}
	const msg = "Image reference could not be resolved; it will be broken in the output"
	if got := handler.count(msg); got != 1 {
		t.Errorf("missing image reported %d times, want once", got)
	}
}

// imageWarningHandler records the chapter and source of every unresolved-image
// warning, wherever it is logged from.
type imageWarningHandler struct {
	mu   sync.Mutex
	seen []string
}

func (h *imageWarningHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *imageWarningHandler) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelWarn || !strings.Contains(strings.ToLower(r.Message), "image") {
		return nil
	}
	var file, src string
	r.Attrs(func(a slog.Attr) bool {
		switch a.Key {
		case "file":
			file = a.Value.String()
		case "src":
			src = a.Value.String()
		}
		return true
	})
	h.mu.Lock()
	h.seen = append(h.seen, file+" "+src)
	h.mu.Unlock()
	return nil
}
func (h *imageWarningHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *imageWarningHandler) WithGroup(string) slog.Handler      { return h }

// Every format resolves local images through internal/assets, so an image
// that cannot be used is reported once, by the chapter pipeline and with the
// chapter that references it -- not again by each format that walks the same
// <img> tags. This covers a missing file, one outside the project, a symlink
// that leaves it, and single-quoted src attributes in raw HTML.
func TestBuildWarnsOncePerImageAcrossFormats(t *testing.T) {
	dir := writeImageBook(t)
	outside := filepath.Join(t.TempDir(), "secret.png")
	writeTestFile(t, outside, "not really a png")
	linked := true
	if err := os.Symlink(outside, filepath.Join(dir, "assets", "link.png")); err != nil {
		linked = false
	}
	body := "# Two\n\n![pic](../assets/pic.png)\n\n![gone](../assets/missing.png)\n\n" +
		"![up](../../secret.png)\n\n<img src='../assets/nothere.png'>\n\n<img src='../assets/pic.png'>\n"
	want := []string{"part/two.md ../assets/missing.png", "part/two.md ../../secret.png", "part/two.md ../assets/nothere.png"}
	if linked {
		body += "\n![link](../assets/link.png)\n"
		want = append(want, "part/two.md ../assets/link.png")
	}
	writeTestFile(t, filepath.Join(dir, "part", "two.md"), body)
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}

	handler := &imageWarningHandler{}
	prev := slog.Default()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() { slog.SetDefault(prev) })

	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	if err := executeBuildForConfig(context.Background(), cfg, localResources(), []string{"html", "site", "epub"}, out, "", slog.New(handler)); err != nil {
		t.Fatalf("build: %v", err)
	}
	got := append([]string(nil), handler.seen...)
	sort.Strings(got)
	sort.Strings(want)
	if !stringSlicesEqual(got, want) {
		t.Errorf("image warnings:\n got: %q\nwant: %q", got, want)
	}
}

// Docsify books write image paths from the book's directory, whatever folder
// the chapter is in. Every format finds them there, and nothing is reported.
func TestBuildFindsImagesWrittenFromTheBookDirectory(t *testing.T) {
	dir := writeImageBook(t)
	writeTestFile(t, filepath.Join(dir, "part", "two.md"), "# Two\n\n![pic](assets/pic.png)\n\n<img src=\"assets/pic.png\" width=\"75%\">\n")
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	handler := &imageWarningHandler{}
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	if err := executeBuildForConfig(t.Context(), cfg, localResources(), []string{"html", "site", "epub"}, out, "", slog.New(handler)); err != nil {
		t.Fatalf("build: %v", err)
	}
	if len(handler.seen) != 0 {
		t.Errorf("image warnings: %q", handler.seen)
	}
	pages := map[string]string{}
	err = filepath.WalkDir(out, func(path string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch filepath.Ext(path) {
		case ".html":
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			pages[path] = string(data)
		case ".epub":
			book, err := zip.OpenReader(path)
			if err != nil {
				return err
			}
			defer book.Close() //nolint:errcheck
			for _, file := range book.File {
				if filepath.Ext(file.Name) != ".xhtml" {
					continue
				}
				data, err := fs.ReadFile(book, file.Name)
				if err != nil {
					return err
				}
				pages[path+"/"+file.Name] = string(data)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	formats := map[string]bool{}
	for name, page := range pages {
		if strings.Contains(page, `src="assets/pic.png"`) {
			t.Errorf("%s keeps the reference as written", name)
		}
		switch {
		case strings.Contains(name, ".epub") && strings.Contains(page, `src="assets/pic-`):
			formats["epub"] = true
		case strings.HasSuffix(name, "two.html") && strings.Contains(page, `src="../assets/img-`):
			formats["site"] = true
		case strings.Contains(page, `src="data:image/png`):
			formats["html"] = true
		}
	}
	if len(formats) != 3 {
		t.Errorf("formats that show the picture: %v of %d pages", formats, len(pages))
	}
}
