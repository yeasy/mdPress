package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/yeasy/mdpress/internal/browsertest"
	"github.com/yeasy/mdpress/internal/pdf"
)

// booksElsewhere makes a folder with the books "one" and "two", and "notes".
func booksElsewhere(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "more")
	for _, id := range []string{"one", "two"} {
		writeShelfFile(t, filepath.Join(dir, id, "book.yaml"), "book:\n  title: Book "+id+"\n")
		writeShelfFile(t, filepath.Join(dir, id, "SUMMARY.md"), "# Contents\n\n* [One](one.md)\n")
		writeShelfFile(t, filepath.Join(dir, id, "one.md"), "# One\n")
	}
	writeShelfFile(t, filepath.Join(dir, "notes", "list.txt"), "milk")
	return dir
}

// chooser returns the page for choosing folders, and a function that posts to
// it or, for "remove", to the shelf.
func chooser(t *testing.T, shelf *Shelf, h http.Handler) (pick http.Handler, post func(what, value string, headers ...string) *httptest.ResponseRecorder) {
	t.Helper()
	const at = "127.0.0.1:9001"
	pick = shelf.chooserHandler(at)
	return pick, func(what, value string, headers ...string) *httptest.ResponseRecorder {
		handler, host, path, name := pick, at, "/add?at=localhost:9000", "folder"
		if what == "remove" {
			handler, host, path, name = h, "localhost:9000", shelfPath+"remove", "book"
		}
		body, _ := json.Marshal(map[string]string{name: value})
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(string(body)))
		r.Host, r.RemoteAddr = host, "127.0.0.1:5000"
		r.Header.Set("Origin", "http://"+host)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Mdpress-Shelf", "1")
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
}

func addedID(dir string) string {
	return addedMark + filepath.Base(dir) + "-" + revision([]byte(dir))[:8]
}

func TestShelfTakesBooksFromOtherFolders(t *testing.T) {
	shelf, _ := newTestShelf(t, nil)
	notes, more := t.TempDir(), booksElsewhere(t)
	one, two := addedID(filepath.Join(more, "one")), addedID(filepath.Join(more, "two"))
	shelf.KeepNotesIn(notes)
	h := shelf.handler()
	_, post := chooser(t, shelf, h)
	if w := post("add", more); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"next":"http://localhost:9000/"`) {
		t.Fatalf("adding two books: %d %s", w.Code, w.Body)
	}
	// The next page has the title, without another look at the book.
	if page := askShelf(h, "/").Body.String(); !strings.Contains(page, "Book two") {
		t.Error("the shelf does not know the title of an added book")
	}
	// Adding one of them again finds it where it is.
	if w := post("add", filepath.Join(more, "two")); !strings.Contains(w.Body.String(), `"next":"http://localhost:9000/`+two+`/"`) {
		t.Errorf("adding a book again: %s", w.Body)
	}
	if w := post("add", filepath.Join(more, "notes")); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("adding a folder without a book: %d %s", w.Code, w.Body)
	}
	if page := askShelf(h, "/"+one+"/"); page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "<p>"+one+"</p>") {
		t.Errorf("the added book: %d %s", page.Code, page.Body)
	}

	// Another server of the same folder has them too.
	again := NewShelf("127.0.0.1", 9000, shelf.dir, nil)
	again.ctx, again.local, again.namePatience = t.Context(), true, time.Minute
	again.KeepNotesIn(notes)
	h = again.handler()
	_, post = chooser(t, again, h)
	page := askShelf(h, "/").Body.String()
	for _, want := range []string{`data-id="` + one + `"`, "Book two", "data-added"} {
		if !strings.Contains(page, want) {
			t.Errorf("the shelf lacks %s", want)
		}
	}
	if w := post("remove", one); w.Code != http.StatusNoContent {
		t.Errorf("taking a book off: %d %s", w.Code, w.Body)
	}
	if page := askShelf(h, "/").Body.String(); strings.Contains(page, `data-id="`+one) || !strings.Contains(page, `data-id="`+two) {
		t.Error("the wrong book was taken off")
	}
	if _, err := os.Stat(filepath.Join(more, "one", "one.md")); err != nil {
		t.Errorf("taking a book off the shelf touched its folder: %v", err)
	}
	// Only books that were added can be taken off.
	if w := post("remove", "go"); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("taking off a book of the folder: %d", w.Code)
	}
}

// A book that was taken off is no longer watched or built.
func TestRemovedBookComesToRest(t *testing.T) {
	ended := make(chan struct{})
	shelf, _ := newTestShelf(t, func(ctx context.Context, id, dir string) (*OpenedBook, error) {
		context.AfterFunc(ctx, func() { close(ended) })
		return testBook(t, id, dir), nil
	})
	h := shelf.handler()
	_, post := chooser(t, shelf, h)
	dir := filepath.Join(booksElsewhere(t), "one")
	post("add", dir)
	askShelf(h, "/"+addedID(dir)+"/")
	post("remove", addedID(dir))
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Error("the book goes on after it was taken off the shelf")
	}
}

func TestOnlyTheReaderHereOpensFolders(t *testing.T) {
	shelf, dir := newTestShelf(t, nil)
	h := shelf.handler()
	pick, post := chooser(t, shelf, h)
	more := booksElsewhere(t)
	for name, headers := range map[string][]string{
		"another site":       {"Origin", "https://example.com"},
		"a book's script":    {"Origin", "http://localhost:9000"},
		"a plain form":       {"X-Mdpress-Shelf", "", "Content-Type", "text/plain"},
		"someone by a proxy": {"X-Forwarded-For", "203.0.113.5"},
	} {
		if w := post("add", more, headers...); w.Code != http.StatusForbidden {
			t.Errorf("%s added a book: %d", name, w.Code)
		}
	}
	folders := "/folders?in=" + url.QueryEscape(dir)
	ask := func(host, path string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		r.Host, r.RemoteAddr = host, "127.0.0.1:5000"
		for i := 0; i < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		pick.ServeHTTP(w, r)
		return w
	}
	const here = "127.0.0.1:9001"
	if w := ask(here, folders, "X-Mdpress-Shelf", "1"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"go"`) || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("the page cannot list folders, or others can: %d %s", w.Code, w.Body)
	}
	if w := ask(here, folders); w.Code != http.StatusForbidden {
		t.Errorf("a plain request lists folders: %d", w.Code)
	}
	if w := ask("rebound.example:9001", folders, "X-Mdpress-Shelf", "1"); w.Code != http.StatusForbidden {
		t.Errorf("another name lists folders: %d", w.Code)
	}
	if w := ask(here, "/?at=evil.example"); w.Code != http.StatusNotFound {
		t.Errorf("the page leads back to another site: %d", w.Code)
	}
	if w := ask(here, "/?at=localhost:9000"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `href="http://localhost:9000/"`) {
		t.Errorf("the page does not lead back: %d", w.Code)
	}
	// Nothing of it is at the address of the books, whose scripts run there.
	for _, path := range []string{folders, shelfPath + "folders?in=" + url.QueryEscape(dir), "/?at=localhost:9000"} {
		if w := askShelf(h, path, "X-Mdpress-Shelf", "1"); strings.Contains(w.Body.String(), `"path":`) || strings.Contains(w.Body.String(), `id="folders"`) {
			t.Errorf("%s shows folders at the shelf's own address", path)
		}
	}
	if !strings.Contains(askShelf(h, "/").Body.String(), `id="add"`) {
		t.Error("the reader here is not offered other folders")
	}
	if strings.Contains(askShelf(h, "/", "X-Forwarded-For", "203.0.113.5").Body.String(), `id="add"`) {
		t.Error("a visitor by a tunnel is offered other folders")
	}
	shelf.local = false
	if strings.Contains(askShelf(h, "/").Body.String(), `id="add"`) {
		t.Error("a visitor from the network is offered other folders")
	}
}

// A book that is served alone keeps its address, and has its shelf beside it.
func TestShelfBesideABook(t *testing.T) {
	shelf, dir := newTestShelf(t, nil)
	front := testBook(t, "go", filepath.Join(dir, "go")).Server
	front.StandOn(shelf, "go")
	shelf.ctx, shelf.local = t.Context(), true
	h := front.handler(t.Context())
	page := askShelf(h, "/").Body.String()
	if !strings.Contains(page, "<p>go</p>") || !strings.Contains(page, `href="`+besidePath+`"`) {
		t.Errorf("the book does not lead to its shelf: %s", page)
	}
	if list := askShelf(h, besidePath).Body.String(); !strings.Contains(list, `href="/" data-id="go"`) || !strings.Contains(list, `href="`+besidePath+`tech/rust/"`) {
		t.Errorf("the shelf beside the book has other addresses: %s", list)
	}
	if other := askShelf(h, besidePath+"tech/rust/").Body.String(); !strings.Contains(other, "<p>tech/rust</p>") || !strings.Contains(other, `href="`+besidePath+`"`) {
		t.Errorf("another book: %s", other)
	}
	if w := askShelf(h, besidePath+"go/one.html?q=1"); w.Header().Get("Location") != "/one.html?q=1" {
		t.Errorf("the book is at two addresses: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := askShelf(h, shelfPath+"open?book=go"); !strings.Contains(w.Body.String(), "ready") || len(shelf.books) != 1 {
		t.Errorf("the book was built a second time: %s, %d books", w.Body, len(shelf.books))
	}

	// A tunnel to the book leads to this book only.
	if page := askShelf(h, "/", "X-Forwarded-For", "203.0.113.5").Body.String(); strings.Contains(page, "mdpress-shelf-link") {
		t.Error("a visitor by a tunnel is led to the shelf")
	}
	for _, path := range []string{besidePath, besidePath + "tech/rust/", shelfPath + "list"} {
		if w := askShelf(h, path, "X-Forwarded-For", "203.0.113.5"); w.Code != http.StatusNotFound {
			t.Errorf("a visitor by a tunnel sees %s: %d", path, w.Code)
		}
	}

	front.leaveShelf()
	h = front.handler(t.Context())
	if page := askShelf(h, "/").Body.String(); strings.Contains(page, "mdpress-shelf-link") {
		t.Error("a visitor from the network is led to the shelf")
	}
	if w := askShelf(h, besidePath); w.Code != http.StatusNotFound {
		t.Errorf("a visitor from the network sees the shelf: %d", w.Code)
	}
}

func TestRestingOnACoverBuildsNothing(t *testing.T) {
	shelf, _ := newTestShelf(t, nil)
	h := shelf.handler()
	look := shelfPath + "open?look&book=go"
	if w := askShelf(h, look); !strings.Contains(w.Body.String(), "closed") || len(shelf.books) != 0 {
		t.Errorf("looking opened the book: %s", w.Body)
	}
	askShelf(h, "/go/")
	if w := askShelf(h, look); !strings.Contains(w.Body.String(), "ready") {
		t.Errorf("an open book: %s", w.Body)
	}
}

func TestShelfMenusInBrowser(t *testing.T) {
	if testing.Short() {
		t.Skip("browser test skipped in short mode")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chrome/Chromium unavailable: %v", err)
	}
	browser, closeBrowser := chromedp.NewContext(t.Context())
	defer closeBrowser()
	ctx, cancel := context.WithTimeout(browser, time.Minute)
	defer cancel()
	if err := chromedp.Do(ctx); err != nil {
		t.Skipf("Chrome/Chromium failed to start: %v", err)
	}
	shelf, _ := newTestShelf(t, nil)
	more := booksElsewhere(t)
	two := addedID(filepath.Join(more, "two"))
	host := httptest.NewServer(shelf.handler())
	defer host.Close()

	do := func(name string, actions ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, actions...); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	until := func(name, js string) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(25 * time.Millisecond) {
			if done, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`Boolean(`+js+`)`)); done {
				return
			} else if time.Now().After(deadline) {
				page, _ := chromedp.Run(browser, chromedp.Evaluate[string](`location.href + "\n" + document.body.innerText.slice(0, 800)`))
				t.Fatalf("%s never came (%v): %s\n%s", name, err, js, page)
			}
		}
	}
	pick := func(text string) {
		t.Helper()
		until("the menu with "+text, `document.querySelector('#menu').matches(':popover-open') && [...document.querySelectorAll('#menu button')].some(b => b.textContent === '`+text+`')`)
		do("choose "+text, chromedp.Evaluate[chromedp.Void](`[...document.querySelectorAll('#menu button')].find(b => b.textContent === '`+text+`').click()`))
	}
	more1 := func(id string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('.book[data-id="` + id + `"]').parentNode.querySelector('.more').click()`)
	}
	const shown = `[...document.querySelectorAll('#books .book')].filter(b => b.getClientRects().length).map(b => b.dataset.id).join()`

	do("open the shelf", chromedp.EmulateViewport(1280, 900), chromedp.Navigate(host.URL))
	until("the shelf", shown+` === 'a b&c,go,tech/rust,tech/zig' && document.querySelector('#states').hidden`)
	do("open a menu", more1("go"))
	pick("Mark as finished")
	until("a finished book", `document.querySelector('.book[data-id="go"] .meta').textContent === 'Finished' && !document.querySelector('#states').hidden && document.querySelector('#reading').hidden`)
	do("show what is unread", chromedp.Click(chromedp.CSS(`[data-state="new"]`)))
	until("the unread", shown+` === 'a b&c,tech/rust,tech/zig'`)
	do("show all", chromedp.Click(chromedp.CSS(`[data-state=""]`)), chromedp.Click(chromedp.CSS(`#sort`)))
	pick("Recently read")
	until("the recent first", shown+` === 'go,a b&c,tech/rust,tech/zig'`)
	do("sort by progress", chromedp.Click(chromedp.CSS(`#sort`)))
	pick("By progress")
	until("the finished last", shown+` === 'a b&c,tech/rust,tech/zig,go'`)
	do("pin a book", more1("tech/zig"))
	pick("Pin to the front")
	until("the pinned first", shown+` === 'tech/zig,a b&c,tech/rust,go'`)
	do("start over", more1("go"))
	pick("Start over")
	until("no progress", `document.querySelector('.book[data-id="go"] .bar').hidden`)
	until("the way back", `document.querySelector('#states').hidden === true`)
	do("undo", chromedp.Click(chromedp.CSS(`#notice button`)))
	until("the progress again", `!document.querySelector('.book[data-id="go"] .bar').hidden`)

	// The last book of a filter does not leave the reader on an empty shelf.
	do("show the finished", chromedp.Click(chromedp.CSS(`[data-state="done"]`)))
	until("the finished", shown+` === 'go'`)
	do("start over again", more1("go"))
	pick("Start over")
	until("all books", shown+` === 'a b&c,go,tech/zig,tech/rust'`)
	do("undo again", chromedp.Click(chromedp.CSS(`#notice button`)))

	// The keys work the menu, and give the focus back.
	do("open by key", chromedp.Evaluate[chromedp.Void](`document.querySelector('#sort').focus()`), browsertest.Keys("\r"))
	until("the chosen item in focus", `document.activeElement.getAttribute('aria-checked') === 'true'`)
	do("close by key", browsertest.Keys("\x1b"))
	until("the focus back", `document.activeElement.id === 'sort' && !document.querySelector('#menu').matches(':popover-open')`)

	do("open the folders", chromedp.Click(chromedp.CSS(`#add`)))
	until("the folder above the shelf", `location.origin !== '`+host.URL+`' && document.querySelectorAll('#folders li').length > 0`)
	path, _ := json.Marshal(more)
	do("go to a folder", chromedp.Evaluate[chromedp.Void](`document.querySelector('#folders input').value = `+string(path)+`; document.querySelector('#folders input').focus()`), browsertest.Keys("\r"))
	until("its books", `document.querySelector('#folders footer button').textContent === 'Add 2 books' && document.querySelectorAll('#folders .kind').length === 2`)
	do("choose one", chromedp.Evaluate[chromedp.Void](`[...document.querySelectorAll('#folders li button')].find(b => b.textContent.startsWith('two')).click()`))
	until("one book", `document.querySelector('#folders footer button').textContent === 'Open this book'`)
	do("open it", chromedp.Click(chromedp.CSS(`#folders footer button`)))
	until("the book", `location.href === '`+host.URL+`/`+two+`/' && !document.documentElement.matches(':active-view-transition')`)

	// On to another book without a visit to the shelf.
	do("another book", browsertest.Keys("b"))
	until("the other books", `document.querySelectorAll('.mdpress-books a').length === 4 && document.activeElement.type === 'search'`)
	do("find it", browsertest.Keys("rust"))
	until("the match", `document.querySelectorAll('.mdpress-books a').length === 1`)
	do("go there", browsertest.Keys("\r"))
	// The browser takes no clicks for the fifth of a second that one page fades into the next.
	until("the other book", `location.pathname === '/tech/rust/' && document.visibilityState === 'visible' && !document.documentElement.matches(':active-view-transition')`)
	do("back to the shelf", chromedp.Click(chromedp.CSS(`.mdpress-shelf-link`)))
	until("the added book", `location.pathname === '/' && document.querySelector('.book[data-id="`+two+`"] .title').textContent === 'Book two'`)
	do("its menu", more1(two))
	pick("Take off the shelf")
	until("the shelf without it", `!document.querySelector('.book[data-id="`+two+`"]')`)
}
