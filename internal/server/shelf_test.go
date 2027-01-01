package server

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// newTestShelf serves the books "go", "a b&c" and "tech/rust" from files made
// up by open, or by a plain page of the book's name.
func newTestShelf(t *testing.T, open func(ctx context.Context, id, dir string) (*OpenedBook, error)) (*Shelf, string) {
	t.Helper()
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	dir := t.TempDir()
	for _, id := range []string{"go", "a b&c", "tech/rust", "tech/zig"} {
		book := filepath.Join(dir, filepath.FromSlash(id))
		if err := os.MkdirAll(book, 0o755); err != nil {
			t.Fatal(err)
		}
		writeShelfFile(t, filepath.Join(book, "SUMMARY.md"), "# Contents\n\n* [One](one.md)\n")
		writeShelfFile(t, filepath.Join(book, "one.md"), "# One\n")
	}
	writeShelfFile(t, filepath.Join(dir, "notes", "secret.txt"), "secret")
	writeShelfFile(t, filepath.Join(dir, "todo.md"), "secret")
	shelf := NewShelf("127.0.0.1", 9000, dir, nil)
	shelf.ctx, shelf.local = t.Context(), true
	shelf.openPatience, shelf.namePatience = time.Minute, time.Minute // A busy computer takes its time.
	shelf.Open = open
	if open == nil {
		shelf.Open = func(_ context.Context, id, dir string) (*OpenedBook, error) { return testBook(t, id, dir), nil }
	}
	return shelf, dir
}

func testBook(t *testing.T, id, dir string) *OpenedBook {
	site := t.TempDir()
	page := `<!DOCTYPE html><html lang="en"><head></head><body><div class="sidebar-header"></div><a id="notfound-home" href="/index.html">Home</a>` +
		`<span hidden data-reader-chapter="index.html"></span><p>` + id + `</p></body></html>`
	writeShelfFile(t, filepath.Join(site, "index.html"), page)
	writeShelfFile(t, filepath.Join(site, "404.html"), page)
	writeShelfFile(t, filepath.Join(site, "style.css"), "p{}")
	return &OpenedBook{Server: NewServer("127.0.0.1", 0, dir, site, nil)}
}

func writeShelfFile(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func askShelf(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	r.Host, r.RemoteAddr = "localhost:9000", "127.0.0.1:5000"
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestShelfShowsItsBooks(t *testing.T) {
	shelf, dir := newTestShelf(t, nil)
	h := shelf.handler()
	// The one other address is the page for adding books.
	page := strings.ReplaceAll(askShelf(h, "/").Body.String(), `"http://127.0.0.1:`, "")
	for _, want := range []string{`<html lang="en">`, `4 books`, `href="/go/"`, `href="/a%20b%26c/"`, `<h2>tech</h2>`, `href="/tech/rust/"`, `data-words="rust tech/rust"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the shelf lacks %s", want)
		}
	}
	for _, other := range []string{"notes", "todo", "secret", "http://", "https://"} {
		if other = `"` + other; strings.Contains(page, other) {
			t.Errorf("the shelf shows %s", other)
		}
	}
	if !strings.Contains(askShelf(h, "/", "Accept-Language", "zh-CN,zh").Body.String(), "4 本") {
		t.Error("the shelf is not in Chinese for a Chinese browser")
	}
	if got := askShelf(h, "/", "Cookie", "mdpress-theme=dark").Body.String(); !strings.Contains(got, `data-theme="dark"`) {
		t.Error("the shelf does not open in the theme of the books")
	}

	// A book that is added shows at the next visit, and one removed is gone.
	writeShelfFile(t, filepath.Join(dir, "new", "one.md"), "# One\n")
	writeShelfFile(t, filepath.Join(dir, "new", "book.yaml"), "book: {title: Newest}\nchapters: [{title: One, file: one.md}]\n")
	if err := os.RemoveAll(filepath.Join(dir, "go")); err != nil {
		t.Fatal(err)
	}
	page = askShelf(h, "/").Body.String()
	if !strings.Contains(page, `href="/new/"`) || strings.Contains(page, `href="/go/"`) {
		t.Error("the shelf does not follow its folder")
	}
}

func TestShelfListIsSentOnlyWhenItChanged(t *testing.T) {
	shelf, dir := newTestShelf(t, nil)
	h := shelf.handler()
	first := askShelf(h, shelfPath+"books")
	revision := first.Header().Get("X-Mdpress-Revision")
	if first.Code != http.StatusOK || revision == "" {
		t.Fatalf("got %d with revision %q", first.Code, revision)
	}
	if again := askShelf(h, shelfPath+"books?revision="+revision); again.Code != http.StatusNoContent {
		t.Errorf("an unchanged shelf is sent again: %d", again.Code)
	}
	writeShelfFile(t, filepath.Join(dir, "new", "one.md"), "# One\n")
	writeShelfFile(t, filepath.Join(dir, "new", "book.yaml"), "book: {title: Newest}\nchapters: [{title: One, file: one.md}]\n")
	shelf.readMu.Lock()
	shelf.readAt = time.Time{}
	shelf.readMu.Unlock()
	if now := askShelf(h, shelfPath+"books?revision="+revision); now.Code != http.StatusOK || !strings.Contains(now.Body.String(), "Newest") {
		t.Errorf("a changed shelf is not sent: %d", now.Code)
	}
	// The next run shows the titles at once.
	next := NewShelf("127.0.0.1", 9000, dir, nil)
	if got := next.loadVolumes()["new"].Title; got != "Newest" {
		t.Errorf("the title kept is %q", got)
	}
}

func TestShelfServesEachBookBelowItsName(t *testing.T) {
	shelf, _ := newTestShelf(t, nil)
	h := shelf.handler()
	for path, id := range map[string]string{"/go/": "go", "/a%20b%26c/": "a b&amp;c", "/tech/rust/": "tech/rust"} {
		w := askShelf(h, path)
		page := w.Body.String()
		base := strings.TrimSuffix(path, "/")
		if w.Code != http.StatusOK || !strings.Contains(strings.ReplaceAll(page, "a b&c", id), "<p>"+id+"</p>") {
			t.Errorf("%s: got %d without the book", path, w.Code)
		}
		if !strings.Contains(page, `'`+base+`/__mdpress_ws'`) || strings.Contains(page, `'/__mdpress_ws'`) {
			t.Errorf("%s: live reload does not ask below the book", path)
		}
		if !strings.Contains(page, `class="mdpress-shelf-link" href="/"`) {
			t.Errorf("%s: there is no way back to the shelf", path)
		}
		if got := askShelf(h, base+"/style.css"); got.Code != http.StatusOK || got.Body.String() != "p{}" {
			t.Errorf("%s: a file of the book is missing: %d", path, got.Code)
		}
		if got := askShelf(h, base); got.Code != http.StatusMovedPermanently || got.Header().Get("Location") != base+"/" && id != "a b&amp;c" {
			t.Errorf("%s: got %d to %q", base, got.Code, got.Header().Get("Location"))
		}
		if got := askShelf(h, base+"/missing.html"); got.Code != http.StatusNotFound || !strings.Contains(got.Body.String(), `href="`+base+`/index.html"`) {
			t.Errorf("%s: a missing page does not lead to the book: %d", path, got.Code)
		}
	}
	// A page may name a file from the root of its book's site.
	got := askShelf(h, "/style.css", "Referer", "http://localhost:9000/tech/rust/index.html")
	if got.Header().Get("Location") != "/tech/rust/style.css" {
		t.Errorf("a file named from the root leads to %q", got.Header().Get("Location"))
	}
}

func TestShelfServesOnlyBooks(t *testing.T) {
	var opened atomic.Int32
	shelf, dir := newTestShelf(t, func(_ context.Context, id, dir string) (*OpenedBook, error) {
		opened.Add(1)
		return testBook(t, id, dir), nil
	})
	h := shelf.handler()
	outside := filepath.Join(filepath.Dir(dir), "outside-"+filepath.Base(dir))
	writeShelfFile(t, filepath.Join(outside, "book.yaml"), "book: {title: Outside}\n")
	defer os.RemoveAll(outside)
	for _, path := range []string{
		"/notes/secret.txt", "/todo.md", "/notes/", "/tech/", "/GO2/", "/..%2f" + filepath.Base(outside) + "/", "/%2e%2e/" + filepath.Base(outside) + "/",
		"//notes/", shelfPath + "cover/..%2foutside", shelfPath + "cover/notes", shelfPath + "open?book=../" + filepath.Base(outside),
	} {
		w := askShelf(h, path)
		if strings.Contains(w.Body.String(), "secret") || w.Code == http.StatusOK {
			t.Errorf("%s: got %d", path, w.Code)
		}
	}
	for path, dest := range map[string]string{"/go/": "iframe", shelfPath + "open?book=go": "document"} {
		if got := askShelf(h, path, "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", dest); got.Code != http.StatusForbidden {
			t.Errorf("%s as %s of another site gives %d", path, dest, got.Code)
		}
	}
	if got := askShelf(h, "/go/", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"); got.Code != http.StatusForbidden {
		t.Errorf("another site can have a book built: %d", got.Code)
	}
	if n := opened.Load(); n != 0 {
		t.Errorf("%d books were opened", n)
	}
	// The host guard stands before all books.
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/go/", nil)
	r.Host = "evil.example"
	w := httptest.NewRecorder()
	shelf.front.hostGuard(h).ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("a foreign host name got %d", w.Code)
	}
}

func TestShelfBuildsABookOnce(t *testing.T) {
	var opened atomic.Int32
	release := make(chan struct{})
	shelf, _ := newTestShelf(t, func(_ context.Context, id, dir string) (*OpenedBook, error) {
		opened.Add(1)
		<-release
		return testBook(t, id, dir), nil
	})
	shelf.openPatience = 50 * time.Millisecond
	h := shelf.handler()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			w := askShelf(h, "/go/chapter.html")
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "data-waiting") || w.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("got %d instead of the page that waits", w.Code)
			}
		})
	}
	wg.Wait()
	// The shelf and the other books go on meanwhile.
	if w := askShelf(h, "/"); w.Code != http.StatusOK {
		t.Errorf("the shelf waits for a book: %d", w.Code)
	}
	style := make(chan string)
	go func() { style <- askShelf(h, "/go/style.css").Body.String() }()
	close(release)
	if got := <-style; got != "p{}" {
		t.Errorf("a file asked for too early is %q", got)
	}
	if got := askShelf(h, shelfPath+"open?book=go").Body.String(); !strings.Contains(got, `"ready"`) {
		t.Errorf("the book is %s", got)
	}
	if n := opened.Load(); n != 1 {
		t.Errorf("the book was built %d times", n)
	}
}

func TestShelfTellsWhyABookFails(t *testing.T) {
	var fixed atomic.Bool
	shelf, _ := newTestShelf(t, func(_ context.Context, id, dir string) (*OpenedBook, error) {
		if id == "tech/zig" {
			panic("a bug")
		}
		if fixed.Load() {
			return testBook(t, id, dir), nil
		}
		return nil, errors.New("book.yaml: <line 3>")
	})
	h := shelf.handler()
	w := askShelf(h, "/go/")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "book.yaml: &lt;line 3&gt;") {
		t.Errorf("got %d without the reason", w.Code)
	}
	if w := askShelf(h, "/tech/zig/"); w.Code != http.StatusInternalServerError {
		t.Errorf("a panic in one book gave %d", w.Code)
	}
	if w := askShelf(h, "/"); w.Code != http.StatusOK {
		t.Errorf("a broken book took the shelf with it: %d", w.Code)
	}
	fixed.Store(true)
	shelf.mu.Lock()
	shelf.books["go"].failed = time.Time{}
	shelf.mu.Unlock()
	if w := askShelf(h, "/go/"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<p>go</p>") {
		t.Errorf("the book is not tried again: %d", w.Code)
	}
}

func TestShelfCovers(t *testing.T) {
	shelf, dir := newTestShelf(t, nil)
	h := shelf.handler()
	pixel, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	if err := os.WriteFile(filepath.Join(dir, "go", "cover.png"), pixel, 0o600); err != nil {
		t.Fatal(err)
	}
	writeShelfFile(t, filepath.Join(dir, "go", "book.yaml"), "book:\n  title: Go\n  cover:\n    image: cover.png\nchapters: [{title: One, file: one.md}]\n")
	page := askShelf(h, "/").Body.String()
	_, picture, found := strings.Cut(page, `<img src="`)
	if !found {
		t.Fatal("the cover is not shown")
	}
	picture, _, _ = strings.Cut(picture, `"`)
	w := askShelf(h, picture)
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/") || w.Header().Get("Cache-Control") != maxEditorAssetAge {
		t.Errorf("%s: got %d, %s, %s", picture, w.Code, w.Header().Get("Content-Type"), w.Header().Get("Cache-Control"))
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Error("a drawing opened by itself may run scripts")
	}
	if got := askShelf(h, shelfPath+"cover/tech/rust"); got.Code != http.StatusNotFound {
		t.Errorf("a book without a cover gave %d", got.Code)
	}
	// What the cache names is not served when it lies elsewhere.
	outside := filepath.Join(t.TempDir(), "other.png")
	if err := os.WriteFile(outside, pixel, 0o600); err != nil {
		t.Fatal(err)
	}
	volume := shelf.known["go"]
	volume.Cover = outside
	if shelf.coverVersion(volume) != "" {
		t.Error("a picture outside the folder counts as a cover")
	}
}

func TestBasePathReachesTheAuthorsTools(t *testing.T) {
	shelf, _ := newTestShelf(t, func(_ context.Context, id, dir string) (*OpenedBook, error) {
		book := testBook(t, id, dir)
		book.Server.Editor = &SourceEditor{}
		book.Server.Editor.SetPages(dir, map[string]string{"index.html": "one.md"})
		book.Server.ReaderAI = NewReaderAI(dir)
		return book, nil
	})
	h := shelf.handler()
	// Only the shelf itself is at the root.
	page := strings.ReplaceAll(askShelf(h, "/go/").Body.String(), "'/__mdpress_shelf/", "")
	if strings.Contains(page, `"/__mdpress`) || strings.Contains(page, `'/__mdpress`) {
		t.Error("the page asks for the preview's files at the root")
	}
	if !strings.Contains(page, `"/go/__mdpress_edit`) {
		t.Error("the page has no editor")
	}
	for _, asset := range strings.Split(page, `src="`)[1:] {
		asset, _, _ = strings.Cut(asset, `"`)
		w := askShelf(h, asset)
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d", asset, w.Code)
		}
		if script := w.Body.String(); strings.Contains(script, `'/__mdpress`) {
			t.Errorf("%s asks for the preview's files at the root", asset)
		}
	}
	// Without loopback there is no reader's AI on the shelf either.
	shelf.local = false
	askShelf(h, "/tech/rust/")
	if shelf.books["tech/rust"].opened.Server.ReaderAI != nil {
		t.Error("a shelf open to the network offers the reader's AI")
	}
}

func TestShelfFollowsAFolderPutBackAnew(t *testing.T) {
	var opened, closed atomic.Int32
	shelf, dir := newTestShelf(t, func(_ context.Context, id, dir string) (*OpenedBook, error) {
		if opened.Add(1) != closed.Load()+1 {
			t.Error("the preview of the old folder is still running")
		}
		book := testBook(t, id, dir)
		book.Close = func() { closed.Add(1) }
		return book, nil
	})
	h, book := shelf.handler(), filepath.Join(dir, "go")
	ask := func(want int) {
		t.Helper()
		if got := askShelf(h, "/go/"); got.Code != want {
			t.Fatalf("the book gives %d, want %d", got.Code, want)
		}
	}
	ask(http.StatusOK)
	// Hold the old folder, so that the new one cannot get its number.
	if err := os.Rename(book, filepath.Join(t.TempDir(), "old")); err != nil {
		t.Fatal(err)
	}
	ask(http.StatusNotFound)
	writeShelfFile(t, filepath.Join(book, "SUMMARY.md"), "* [One](one.md)\n")
	ask(http.StatusOK)
	ask(http.StatusOK)
	if opened.Load() != 2 {
		t.Errorf("opened %d times, want 2", opened.Load())
	}
	shelf.close()
	if closed.Load() != 2 {
		t.Errorf("closed %d of 2", closed.Load())
	}
}
