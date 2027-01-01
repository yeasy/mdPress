package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/yeasy/mdpress/internal/library"
	"github.com/yeasy/mdpress/internal/webassets"
	"github.com/yeasy/mdpress/pkg/utils"
)

//go:embed assets/shelf.html assets/shelf.css assets/shelf_cover.css assets/shelf.js assets/shelf_place.js assets/shelf_link.css assets/shelf_switch.js assets/shelf_folders.js
var shelfFiles embed.FS

const (
	shelfPath = "/__mdpress_shelf/"
	// besidePath is where the shelf is when one of its books has the root of
	// the server; see StandOn.
	besidePath = "/__mdpress_library/"
	// defaultOpenPatience is how long a reader waits for a book without being told.
	defaultOpenPatience = 250 * time.Millisecond
	// defaultNamePatience is how long the very first visit waits for titles and
	// covers before it shows the names of the folders.
	defaultNamePatience = 600 * time.Millisecond
	// shelfPoll ends a request that waits for a book before proxies do.
	shelfPoll = 25 * time.Second
	// readAgain keeps several visits in a row from reading every book anew.
	readAgain = 2 * time.Second
)

// OpenedBook is the preview of one book on a shelf.
type OpenedBook struct {
	Server *Server
	Close  func()
}

// Shelf serves a folder of books: the shelf itself at "/", and each book's
// preview below its folder's name. A book is built when it is first opened.
// The shelf only reads the folder; it never moves, renames or changes a file.
type Shelf struct {
	// notes is the file that lists the books added from other folders. They
	// are forgotten when the server stops if it is "".
	notes string

	// Open builds the preview of the book in dir. BasePath is set on its
	// server afterwards, before it serves a page.
	Open func(ctx context.Context, id, dir string) (*OpenedBook, error)

	// How long to wait before showing a page without the book, or without the
	// titles and covers of the books.
	openPatience, namePatience time.Duration

	front *Server
	// home is the address of the shelf. start is the book that is served at
	// the root instead of below home, if any.
	home, start string
	dir         string
	name        string
	// ctx ends with the server. Books outlive the request that opens them.
	ctx    context.Context
	local  bool
	logger *slog.Logger

	mu    sync.Mutex
	books map[string]*shelfBook
	left  map[string]*shelfBook // books whose folder has gone, until they are opened again
	added []addedBook
	// haveAdded is set once added was read.
	haveAdded bool
	// chooser is the page for choosing a folder; see chooserFor.
	chooser     string
	chooserOnce sync.Once

	readMu  sync.Mutex
	known   map[string]library.Volume
	reading chan struct{} // closed when the read under way is done
	readAt  time.Time

	scaling chan struct{}
}

type shelfBook struct {
	id      string
	done    chan struct{} // closed when the book is open or has failed
	opened  *OpenedBook
	handler http.Handler
	folder  os.FileInfo        // what was there when the book was opened
	stop    context.CancelFunc // Ends the watching of its files and the work on them.
	closing sync.Once
	gone    chan struct{} // closed when its preview has ended
	err     error
	failed  time.Time
}

// NewShelf creates the server of the books below dir.
func NewShelf(host string, port int, dir string, logger *slog.Logger) *Shelf {
	front := NewServer(host, port, dir, "", logger)
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	return &Shelf{
		openPatience: defaultOpenPatience, namePatience: defaultNamePatience,
		front: front, home: "/", dir: dir, name: filepath.Base(dir), logger: front.logger,
		books: map[string]*shelfBook{}, left: map[string]*shelfBook{}, scaling: make(chan struct{}, max(2, runtime.GOMAXPROCS(0)/2)),
	}
}

// Front is the server that listens for the shelf. Its host, its allowed hosts
// and its AutoOpen apply to all books.
func (s *Shelf) Front() *Server { return s.front }

// StartWithListener serves the shelf until the context is canceled.
func (s *Shelf) StartWithListener(ctx context.Context, ln net.Listener) error {
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.front.Port = tcpAddr.Port
	}
	s.ctx, s.local = ctx, s.front.localOnly(ln)
	return s.front.run(ctx, ln, s.handler(), func() {
		fmt.Printf("\n📚 mdpress Library\n\n")
		s.front.printAddresses()
		fmt.Printf("  Folder:  %s (%d books)\n", s.dir, len(library.Detect(s.dir).Books))
		fmt.Printf("\n  A book is built when you open it, and then follows your edits\n")
		fmt.Printf("  Press Ctrl+C to stop the server\n\n")
	}, s.close)
}

func (s *Shelf) close() {
	s.mu.Lock()
	books := slices.Concat(slices.Collect(maps.Values(s.books)), slices.Collect(maps.Values(s.left)))
	s.mu.Unlock()
	for _, book := range books {
		book.close()
	}
}

// close ends the preview of a book, once.
func (b *shelfBook) close() {
	<-b.done
	b.closing.Do(b.end)
}

func (b *shelfBook) end() {
	defer close(b.gone)
	if b.opened == nil {
		return
	}
	b.stop()
	b.opened.Server.closeClients()
	// Do not let a rebuild swap pages that are being put away.
	b.opened.Server.buildMu.Lock()
	defer b.opened.Server.buildMu.Unlock()
	if b.opened.Close != nil {
		b.opened.Close()
	}
}

func (s *Shelf) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", securityHeaders(http.HandlerFunc(s.serve)))
	mux.Handle("GET "+shelfPath+"books", securityHeaders(http.HandlerFunc(s.serveBooks)))
	mux.Handle("GET "+shelfPath+"open", securityHeaders(http.HandlerFunc(s.serveOpen)))
	mux.Handle("GET "+shelfPath+"cover/{id...}", securityHeaders(http.HandlerFunc(s.serveCover)))
	mux.Handle("GET "+shelfPath+"list", securityHeaders(http.HandlerFunc(s.serveList)))
	mux.Handle("POST "+shelfPath+"remove", securityHeaders(http.HandlerFunc(s.serveRemove)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Another site may link to a book, but not have one built unseen.
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" &&
			(r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Sec-Fetch-Dest") != "document" || strings.HasPrefix(r.URL.Path, shelfPath)) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// serve answers with the shelf or hands the request to one of its books.
func (s *Shelf) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == s.home {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Use GET.", http.StatusMethodNotAllowed)
			return
		}
		renewReadingChoices(w, r)
		s.writePage(w, r, http.StatusOK, "shelf", s.view(r, s.volumes()))
		return
	}
	id, rest, ok := s.find(r.URL.Path)
	if ok && id == s.start {
		http.Redirect(w, r, (&url.URL{Path: "/" + strings.TrimPrefix(rest, "/"), RawQuery: r.URL.RawQuery}).String(), http.StatusFound)
		return
	}
	if !ok {
		// A chapter may name a file from the root of its book's site.
		if base := s.bookOfReferer(r); base != "" {
			http.Redirect(w, r, base+"/"+strings.TrimPrefix(r.URL.EscapedPath(), s.home), http.StatusTemporaryRedirect) //nolint:gosec // base begins with the address of a book here.
			return
		}
		if isPageRequest(r.URL.Path) {
			s.writePage(w, r, http.StatusNotFound, "missing", s.view(r, nil))
			return
		}
		http.NotFound(w, r)
		return
	}
	if rest == "" {
		target := url.URL{Path: s.home + id + "/", RawQuery: r.URL.RawQuery}
		http.Redirect(w, r, target.String(), http.StatusMovedPermanently)
		return
	}
	// Only a page shows that its book is being built; its pictures and styles
	// are asked for by pages that are there already.
	page := (r.Method == http.MethodGet || r.Method == http.MethodHead) && isPageRequest(rest) && !strings.HasPrefix(rest, "/__mdpress") && r.Header.Get("Sec-Fetch-Mode") != "cors"
	patience := shelfPoll
	if page {
		patience = s.openPatience
	}
	book := s.openBook(id)
	if !book.wait(r.Context(), patience) {
		if !page {
			http.Error(w, "The book is being built.", http.StatusServiceUnavailable)
			return
		}
		s.writeBookPage(w, r, http.StatusOK, id, "")
		return
	}
	if book.err != nil {
		if !page {
			http.Error(w, "The book could not be built.", http.StatusBadGateway)
			return
		}
		s.writeBookPage(w, r, http.StatusInternalServerError, id, book.err.Error())
		return
	}
	below := r.Clone(r.Context())
	below.URL.Path, below.URL.RawPath = rest, ""
	book.handler.ServeHTTP(w, below)
}

// find splits the path of a request into a book and the address in it, which
// is "" when the slash after the book is missing.
func (s *Shelf) find(path string) (id, rest string, ok bool) {
	path, ok = strings.CutPrefix(path, s.home)
	if !ok {
		return "", "", false
	}
	// A page asks for many files. Look among the open books first, which needs
	// no look at the disk.
	for _, known := range []func(string) bool{s.isOpen, s.has} {
		// The folder of a book is at most two levels deep.
		for at, level := 0, 0; level < 2; level++ {
			end := strings.IndexByte(path[at:], '/')
			if end < 0 {
				if known(path) {
					return path, "", true
				}
				break
			}
			if at += end; known(path[:at]) {
				return path[:at], path[at:], true
			}
			at++
		}
	}
	return "", "", false
}

// isOpen reports whether a book is open or being built. One whose folder was
// removed or put back anew is closed: its preview watches the old folder.
func (s *Shelf) isOpen(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	book := s.books[id]
	if book == nil {
		return false
	}
	select {
	case <-book.done:
	default:
		return true
	}
	if book.err != nil {
		return false
	}
	folder := filepath.Join(s.dir, filepath.FromSlash(id))
	for _, book := range s.added {
		if book.ID == id {
			folder = book.Dir
		}
	}
	if now, err := os.Stat(folder); err == nil && os.SameFile(now, book.folder) {
		return true
	}
	delete(s.books, id)
	s.left[id] = book
	go book.close()
	return false
}

func (s *Shelf) has(id string) bool {
	if s.isOpen(id) {
		return true
	}
	_, err := s.dirOf(id)
	return err == nil
}

func (s *Shelf) bookOfReferer(r *http.Request) string {
	from, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || from.Host != r.Host || from.Path == s.home {
		return ""
	}
	id, _, ok := s.find(from.Path)
	if !ok {
		return ""
	}
	return s.base(id)
}

// href is the address of a book.
func (s *Shelf) href(id string) string {
	if id == s.start {
		return "/"
	}
	return s.base(id) + "/"
}

// base is the address of a book without the slash at its end.
func (s *Shelf) base(id string) string { return strings.TrimSuffix(s.home, "/") + bookBase(id) }

// bookBase is the escaped address of a book, without the slash at its end.
func bookBase(id string) string {
	parts := strings.Split(id, "/")
	for i, part := range parts {
		// "&" is allowed in a path, but would begin an entity in HTML.
		parts[i] = strings.ReplaceAll(url.PathEscape(part), "&", "%26")
	}
	return "/" + strings.Join(parts, "/")
}

// isReady reports whether a book's pages can be had at once.
func (s *Shelf) isReady(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	book := s.books[id]
	if book == nil {
		return false
	}
	select {
	case <-book.done:
		return book.err == nil
	default:
		return false
	}
}

// openBook starts a book that is not open. One that failed is tried again,
// but not before the page that waited for it could say why.
func (s *Shelf) openBook(id string) *shelfBook {
	s.mu.Lock()
	defer s.mu.Unlock()
	if book := s.books[id]; book != nil {
		select {
		case <-book.done:
			if book.err == nil || time.Since(book.failed) < readAgain {
				return book
			}
		default:
			return book
		}
	}
	book := &shelfBook{id: id, done: make(chan struct{}), gone: make(chan struct{})}
	before := s.left[id]
	delete(s.left, id)
	s.books[id] = book
	go func() {
		defer close(book.done)
		if before != nil {
			<-before.gone // Both use the same folder for the site.
		}
		book.err = s.build(book)
		if book.err != nil {
			book.failed = time.Now()
			fmt.Printf("  ✗ %s: %s\n", id, firstLine(book.err.Error()))
		}
	}()
	return book
}

func (s *Shelf) build(book *shelfBook) (err error) {
	defer func() {
		// One broken book must not take the shelf with it.
		if problem := recover(); problem != nil {
			s.logger.Error("Opening a book panicked", slog.String("book", book.id), slog.Any("panic", problem))
			err = errors.New("internal error while building the book")
		}
	}()
	dir, err := s.dirOf(book.id)
	if err != nil {
		return err
	}
	if s.ctx.Err() != nil {
		return s.ctx.Err()
	}
	if book.folder, err = os.Stat(dir); err != nil {
		return err
	}
	start := time.Now()
	ctx, stop := context.WithCancel(s.ctx)
	opened, err := s.Open(ctx, book.id, dir)
	if err != nil {
		stop()
		return err
	}
	book.stop = stop
	srv := opened.Server
	srv.Host, srv.Port, srv.browserHost, srv.AllowedHosts = s.front.Host, s.front.Port, s.front.browserHost, s.front.AllowedHosts
	srv.BasePath = s.base(book.id)
	srv.stands(s, book.id)
	if !s.local {
		srv.ReaderAI = nil
	}
	book.handler, book.opened = srv.handler(ctx), opened
	context.AfterFunc(ctx, srv.closeClients)
	fmt.Printf("  ✓ %s opened in %s\n", book.id, time.Since(start).Round(time.Millisecond))
	return nil
}

// wait reports whether the book is open, or has failed, within the time given.
func (b *shelfBook) wait(ctx context.Context, patience time.Duration) bool {
	timer := time.NewTimer(patience)
	defer timer.Stop()
	select {
	case <-b.done:
		return true
	case <-timer.C:
	case <-ctx.Done():
	}
	return false
}

// serveOpen lets the waiting page, or a finger on a cover, have a book built.
func (s *Shelf) serveOpen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	id := r.URL.Query().Get("book")
	answer := struct {
		State string `json:"state"`
		Error string `json:"error,omitempty"`
	}{State: "building"}
	if !s.has(id) {
		w.WriteHeader(http.StatusNotFound)
		answer.State = "missing"
	} else if id == s.start {
		answer.State = "ready"
	} else if r.URL.Query().Has("look") && !s.isReady(id) {
		answer.State = "closed" // Resting on a cover does not build a book.
	} else if book := s.openBook(id); book.wait(r.Context(), shelfPoll) {
		answer.State = "ready"
		if book.err != nil {
			answer.State, answer.Error = "failed", book.err.Error()
		}
	}
	_ = json.NewEncoder(w).Encode(answer)
}

// volumes returns what is known of the books that are in the folder now, and
// has them read again in the background.
func (s *Shelf) volumes() []library.Volume {
	entries := library.Detect(s.dir).Books
	for _, book := range s.addedBooks() {
		entries = append(entries, book.Entry)
	}
	s.readMu.Lock()
	if s.known == nil {
		s.known = s.loadVolumes()
	}
	first := len(s.known) == 0
	reading := s.reading
	if reading == nil && time.Since(s.readAt) > readAgain {
		reading = make(chan struct{})
		s.reading = reading
		go s.read(entries, reading)
	}
	s.readMu.Unlock()
	if first && reading != nil {
		select {
		case <-reading:
		case <-time.After(s.namePatience):
		}
	}
	s.readMu.Lock()
	defer s.readMu.Unlock()
	volumes := make([]library.Volume, len(entries))
	for i, entry := range entries {
		if known, ok := s.known[entry.ID]; ok {
			volumes[i] = known
		} else {
			volumes[i] = library.Named(entry)
		}
	}
	return volumes
}

func (s *Shelf) read(entries []library.Entry, done chan struct{}) {
	volumes := s.readBooks(s.ctx, entries)
	known := make(map[string]library.Volume, len(volumes))
	for _, volume := range volumes {
		known[volume.ID] = volume
	}
	s.saveVolumes(volumes)
	s.readMu.Lock()
	s.known, s.reading, s.readAt = known, nil, time.Now()
	s.readMu.Unlock()
	close(done)
	// Scale the covers before they are asked for, a few at a time.
	for _, volume := range volumes {
		if s.ctx.Err() != nil {
			return
		}
		_, _, _ = s.thumbnail(volume)
	}
}

// key names the shelf in what a browser and the cache keep of it.
func (s *Shelf) key() string { return revision([]byte(s.dir))[:16] }

func (s *Shelf) volumesFile() string {
	return filepath.Join(utils.CacheRootDir(), "shelves", s.key()+".json")
}

func (s *Shelf) loadVolumes() map[string]library.Volume {
	known := map[string]library.Volume{}
	if utils.CacheDisabled() {
		return known
	}
	data, err := os.ReadFile(s.volumesFile())
	if err != nil {
		return known
	}
	var volumes []library.Volume
	if json.Unmarshal(data, &volumes) == nil {
		for _, volume := range volumes {
			known[volume.ID] = volume
		}
	}
	return known
}

func (s *Shelf) saveVolumes(volumes []library.Volume) {
	if utils.CacheDisabled() {
		return
	}
	data, err := json.Marshal(volumes)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.volumesFile()), 0o755)
	}
	if err == nil {
		err = utils.WriteFileAtomic(s.volumesFile(), data, 0o644)
	}
	if err != nil {
		s.logger.Debug("Failed to keep the shelf", slog.Any("error", err))
	}
}

// coverVersion changes with the file of a cover, so that its small copy can
// stay in the browser for good. It is "" when there is none to show.
func (s *Shelf) coverVersion(volume library.Volume) string {
	if volume.Cover == "" {
		return ""
	}
	// What is read from the cache may not lead out of the folder either.
	root := s.dir
	if strings.HasPrefix(volume.ID, addedMark) {
		if dir, err := s.dirOf(volume.ID); err == nil {
			root = dir
		}
	}
	if rel, err := filepath.Rel(root, volume.Cover); err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	info, err := os.Stat(volume.Cover)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return revision(fmt.Appendf(nil, "%s\x00%d\x00%d", volume.Cover, info.Size(), info.ModTime().UnixNano()))[:12]
}

// thumbnail returns the file to show for a cover and its version.
func (s *Shelf) thumbnail(volume library.Volume) (file, version string, err error) {
	if version = s.coverVersion(volume); version == "" {
		return "", "", os.ErrNotExist
	}
	s.scaling <- struct{}{}
	defer func() { <-s.scaling }()
	file, err = library.Thumbnail(volume.Cover)
	if errors.Is(err, library.ErrNoThumbnail) {
		file, err = volume.Cover, nil
	}
	return file, version, err
}

func (s *Shelf) serveCover(w http.ResponseWriter, r *http.Request) {
	s.readMu.Lock()
	volume, ok := s.known[r.PathValue("id")]
	s.readMu.Unlock()
	if !ok {
		id := r.PathValue("id")
		if _, err := s.dirOf(id); err != nil {
			http.NotFound(w, r)
			return
		}
		volume = s.readBooks(r.Context(), []library.Entry{{ID: id}})[0]
	}
	file, version, err := s.thumbnail(volume)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	picture, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer picture.Close()
	head := make([]byte, 512)
	n, _ := io.ReadFull(picture, head)
	kind := http.DetectContentType(head[:n])
	if strings.EqualFold(path.Ext(filepath.ToSlash(file)), ".svg") {
		kind = "image/svg+xml"
	}
	if !strings.HasPrefix(kind, "image/") {
		http.NotFound(w, r)
		return
	}
	// A drawing opened by itself may not run what is in it.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", "no-cache")
	if r.URL.Query().Get("v") == version {
		w.Header().Set("Cache-Control", maxEditorAssetAge)
	}
	w.Header().Set("ETag", `"`+version+`"`)
	http.ServeContent(w, r, "", time.Time{}, picture)
}

// shelfView is what the templates show.
type shelfView struct {
	Name, Key, Theme, Home string
	Zh                     bool
	// Add is where a visitor at this computer can add books, or "".
	Add    string
	Count  int
	Groups []shelfGroup
	// Books is the rendered list of books and Revision names its state.
	Books    template.HTML
	Revision string
	// Book and Problem belong to the page of a single book.
	Book    *shelfItem
	Problem string

	Styles template.CSS
	Script template.JS
}

type shelfGroup struct {
	Name  string
	Books []shelfItem
}

type shelfItem struct {
	library.Volume
	Href, Picture, Initial, Words string
	// Eager pictures are in view when the shelf opens.
	Eager bool
	// Added books lie in other folders and can be taken off the shelf.
	Added bool
}

func (s *Shelf) item(volume library.Volume) shelfItem {
	item := shelfItem{Volume: volume, Href: s.href(volume.ID), Added: strings.HasPrefix(volume.ID, addedMark), Words: strings.ToLower(volume.Title + " " + volume.ID)}
	if version := s.coverVersion(volume); version != "" {
		item.Picture = shelfPath + "cover" + bookBase(volume.ID) + "?v=" + version
	}
	for _, r := range volume.Title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			item.Initial = string(unicode.ToUpper(r))
			break
		}
	}
	return item
}

func (s *Shelf) view(r *http.Request, volumes []library.Volume) *shelfView {
	view := &shelfView{
		Name: s.name, Key: s.key(), Home: s.home, Count: len(volumes), Add: s.chooserFor(r),
		Zh: strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "zh"),
	}
	if cookie, err := r.Cookie("mdpress-theme"); err == nil && (cookie.Value == "dark" || cookie.Value == "warm") && isLoopbackName(splitRequestHost(r.Host)) {
		view.Theme = cookie.Value
	}
	for i, volume := range volumes {
		at := slices.IndexFunc(view.Groups, func(group shelfGroup) bool { return group.Name == volume.Group })
		if at < 0 {
			at = len(view.Groups)
			if volume.Group == "" {
				at = 0 // Books without a heading cannot follow one.
			}
			view.Groups = slices.Insert(view.Groups, at, shelfGroup{Name: volume.Group})
		}
		item := s.item(volume)
		item.Eager = i < 12
		group := &view.Groups[at]
		group.Books = append(group.Books, item)
	}
	return view
}

// shelfTemplates are the pages in English and in Chinese.
var shelfTemplates = sync.OnceValue(func() map[bool]*template.Template {
	pages := map[bool]*template.Template{}
	for _, zh := range []bool{false, true} {
		pages[zh] = template.Must(template.New("").Funcs(template.FuncMap{"t": func(english, chinese string) string {
			if zh {
				return chinese
			}
			return english
		}}).ParseFS(shelfFiles, "assets/shelf.html"))
	}
	return pages
})

func shelfFile(name string) string {
	data, err := shelfFiles.ReadFile("assets/" + name)
	if err != nil {
		panic(err) // It is embedded.
	}
	return string(data)
}

var shelfStyles = sync.OnceValue(func() string {
	return webassets.LookCSS() + shelfFile("shelf_cover.css") + shelfFile("shelf.css")
})

// renderBooks renders the list of books, which a visit can ask for alone.
func (s *Shelf) renderBooks(view *shelfView) error {
	var list strings.Builder
	if err := shelfTemplates()[view.Zh].ExecuteTemplate(&list, "books", view); err != nil {
		return err
	}
	view.Books = template.HTML(list.String()) //nolint:gosec // Rendered by the line above.
	view.Revision = revision([]byte(list.String()))[:16]
	return nil
}

func (s *Shelf) writePage(w http.ResponseWriter, r *http.Request, status int, name string, view *shelfView) {
	script := "shelf.js"
	if name == "folders" {
		script = "shelf_folders.js"
	}
	view.Styles = template.CSS(shelfStyles())    //nolint:gosec // Embedded.
	view.Script = template.JS(shelfFile(script)) //nolint:gosec // Embedded.
	var page strings.Builder
	err := s.renderBooks(view)
	if err == nil {
		err = shelfTemplates()[view.Zh].ExecuteTemplate(&page, name, view)
	}
	if err != nil {
		s.logger.Error("Failed to render the shelf", slog.Any("error", err))
		http.Error(w, "The shelf could not be shown.", http.StatusInternalServerError)
		return
	}
	html := setPagePolicy(w, page.String())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Add("Vary", "Accept-Language, Cookie")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, html)
	}
}

// writeBookPage shows that a book is being built, or why it cannot be.
func (s *Shelf) writeBookPage(w http.ResponseWriter, r *http.Request, status int, id, problem string) {
	s.readMu.Lock()
	if s.known == nil {
		s.known = s.loadVolumes()
	}
	volume, ok := s.known[id]
	s.readMu.Unlock()
	if !ok {
		// A bookmark leads past the shelf.
		if read := s.readBooks(s.ctx, []library.Entry{{ID: id}}); len(read) > 0 {
			volume = read[0]
		} else {
			volume = library.Named(library.Entry{ID: id})
		}
	}
	view := s.view(r, nil)
	item := s.item(volume)
	view.Book, view.Problem = &item, problem
	s.writePage(w, r, status, "book", view)
}

// serveBooks answers with the list of books as it is now, or with nothing if
// the visitor has it.
func (s *Shelf) serveBooks(w http.ResponseWriter, r *http.Request) {
	s.volumes()
	s.readMu.Lock()
	reading := s.reading
	s.readMu.Unlock()
	if reading != nil {
		select {
		case <-reading:
		case <-r.Context().Done():
			return
		case <-time.After(shelfPoll):
		}
	}
	view := s.view(r, s.volumes())
	if err := s.renderBooks(view); err != nil {
		http.Error(w, "The shelf could not be shown.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("revision") == view.Revision {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Mdpress-Revision", view.Revision)
	_, _ = io.WriteString(w, string(view.Books))
}

// serveList answers with what a page of a book shows of the other ones.
func (s *Shelf) serveList(w http.ResponseWriter, r *http.Request) {
	type row struct {
		ID      string        `json:"id"`
		Title   string        `json:"title"`
		Href    string        `json:"href"`
		Words   string        `json:"words"`
		Picture string        `json:"picture,omitempty"`
		Initial string        `json:"initial,omitempty"`
		Cloth   library.Cloth `json:"cloth"`
	}
	rows := []row{}
	for _, volume := range s.volumes() {
		item := s.item(volume)
		rows = append(rows, row{item.ID, item.Title, item.Href, item.Words, item.Picture, item.Initial, item.Cloth})
	}
	writeShelfJSON(w, http.StatusOK, rows)
}

// StandOn puts a book that is served at the root of its server on the shelf it
// came from. The shelf and its other books are then below besidePath. Visitors
// from elsewhere were given one book, so they do not see the others.
func (s *Server) StandOn(shelf *Shelf, id string) {
	shelf.front, shelf.home, shelf.start = s, besidePath, id
	s.stands(shelf, id)
	s.beside = shelf
}

func (s *Server) stands(shelf *Shelf, id string) {
	s.shelfName, s.shelfKey, s.shelfID, s.shelfHome = shelf.name, shelf.key(), id, shelf.home
}

func (s *Server) leaveShelf() { s.shelfName, s.beside = "", nil }

// markShelf puts the way back to the shelf above the title in the sidebar. It
// is part of the page as it arrives, so nothing moves.
func (s *Server) markShelf(page string) string {
	const header = `<div class="sidebar-header">`
	word, other := "Library", "Another book (B)"
	if zh := chineseBook(page); zh {
		word, other = "书架", "换一本书（B）"
	}
	link := `<style>` + shelfFile("shelf_link.css") + `</style><div class="mdpress-shelf-row"><a class="mdpress-shelf-link" href="` + s.shelfHome + `" title="` + template.HTMLEscapeString(s.shelfName) + `">` +
		`<svg aria-hidden="true" viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M10 3 5 8l5 5"/></svg>` + word + `</a>` +
		`<button type="button" class="mdpress-shelf-other" aria-haspopup="dialog" aria-expanded="false" aria-label="` + other + `" title="` + other + `">` +
		`<svg aria-hidden="true" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M5 4.5h3.5v15H5zM8.5 4.5H12v15H8.5zM13.2 5.4l3.3-.9 3.6 14.1-3.3.9z"/></svg></button></div>`
	return strings.Replace(page, header, header+link, 1)
}

// chineseBook reports whether a page is in Chinese, as its own words are.
func chineseBook(page string) bool {
	_, rest, _ := strings.Cut(page[:min(len(page), 1024)], ` lang="`)
	return strings.HasPrefix(strings.ToLower(rest), "zh")
}

// shelfPlaceScript notes in the browser which chapter of the book is read.
func (s *Server) shelfPlaceScript() string {
	return "<script>\n" + strings.NewReplacer(
		"__MDPRESS_SHELF__", scriptJSON("mdpress-shelf:"+s.shelfKey),
		"__MDPRESS_BOOK__", scriptJSON(s.shelfID),
		"__MDPRESS_BASE__", scriptJSON(s.BasePath+"/"),
	).Replace(shelfFile("shelf_place.js")+shelfFile("shelf_switch.js")) + "</script>\n"
}

// closeClients ends the connections of open pages, which a shutdown waits for.
func (s *Server) closeClients() {
	for _, client := range s.snapshotClients() {
		client.Close()
	}
}
