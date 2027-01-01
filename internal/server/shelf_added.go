package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yeasy/mdpress/internal/library"
	"github.com/yeasy/mdpress/pkg/utils"
)

// A reader at this computer can put books from other folders on the shelf.
// The shelf only notes where they are: nothing is moved or copied, and taking
// a book off the shelf leaves its folder alone. Visitors from elsewhere can
// neither look at folders nor add any.

// addedMark begins the ID of a book that is not below the shelf's folder.
const addedMark = "~"

// addedBook is a book from another folder.
type addedBook struct {
	library.Entry
	Dir string `json:"dir"`
}

// KeepNotesIn has the added books kept in a file of the given folder.
func (s *Shelf) KeepNotesIn(dir string) { s.notes = filepath.Join(dir, s.key()+".json") }

// loadAdded reads the books that were added before. s.mu must be held.
func (s *Shelf) loadAdded() {
	if s.haveAdded {
		return
	}
	s.haveAdded = true
	if s.notes == "" {
		return
	}
	if data, err := os.ReadFile(s.notes); err == nil {
		if err := json.Unmarshal(data, &s.added); err != nil {
			s.logger.Warn("The list of added books cannot be read", slog.String("file", s.notes), slog.Any("error", err))
		}
	}
}

// keepAdded writes the list down. s.mu must be held.
func (s *Shelf) keepAdded() error {
	if s.notes == "" {
		return nil
	}
	data, err := json.MarshalIndent(s.added, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.notes), 0o755)
	}
	if err == nil {
		err = utils.WriteFileAtomic(s.notes, append(data, '\n'), 0o644)
	}
	return err
}

// addedBooks are the books from other folders that are still there.
func (s *Shelf) addedBooks() []addedBook {
	s.mu.Lock()
	s.loadAdded()
	added := slices.Clone(s.added)
	s.mu.Unlock()
	return slices.DeleteFunc(added, func(book addedBook) bool {
		info, err := os.Stat(book.Dir)
		return err != nil || !info.IsDir()
	})
}

// dirOf returns the folder of a book on the shelf.
func (s *Shelf) dirOf(id string) (string, error) {
	if strings.HasPrefix(id, addedMark) {
		s.mu.Lock()
		s.loadAdded()
		at := slices.IndexFunc(s.added, func(book addedBook) bool { return book.ID == id })
		dir := ""
		if at >= 0 {
			dir = s.added[at].Dir
		}
		s.mu.Unlock()
		if dir != "" {
			return dir, nil
		}
	}
	return library.Dir(s.dir, id)
}

// readBooks reads what the shelf shows of the books.
func (s *Shelf) readBooks(ctx context.Context, entries []library.Entry) []library.Volume {
	below := slices.DeleteFunc(slices.Clone(entries), func(entry library.Entry) bool { return strings.HasPrefix(entry.ID, addedMark) })
	volumes := library.Read(ctx, s.dir, below)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.ID, addedMark) {
			continue
		}
		dir, err := s.dirOf(entry.ID)
		if err != nil {
			continue
		}
		volume := library.Read(ctx, filepath.Dir(dir), []library.Entry{{ID: filepath.Base(dir)}})[0]
		volume.Entry = entry
		volumes = append(volumes, volume)
	}
	return volumes
}

// add puts the book in dir, or the books below it, on the shelf and returns
// their IDs.
func (s *Shelf) add(ctx context.Context, dir string) ([]string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, errNoFolder
	}
	found, group := library.Detect(dir), ""
	dirs := []string{dir}
	if found.Kind != library.Book {
		if len(found.Books) > 0 {
			dirs, group = nil, filepath.Base(dir)
			for _, book := range found.Books {
				dirs = append(dirs, filepath.Join(dir, filepath.FromSlash(book.ID)))
			}
		} else if !hasMarkdown(dir) {
			return nil, errNoBook
		}
	}
	here := library.Detect(s.dir).Books
	s.mu.Lock()
	s.loadAdded()
	before := len(s.added)
	var ids []string
	for _, dir := range dirs {
		if at := slices.IndexFunc(here, func(book library.Entry) bool {
			return sameFolder(filepath.Join(s.dir, filepath.FromSlash(book.ID)), dir)
		}); at >= 0 {
			ids = append(ids, here[at].ID)
			continue
		}
		if at := slices.IndexFunc(s.added, func(book addedBook) bool { return sameFolder(book.Dir, dir) }); at >= 0 {
			ids = append(ids, s.added[at].ID)
			continue
		}
		// The same folder always has the same ID, and no other one has it:
		// browsers keep by it how far a book was read.
		id := addedMark + filepath.Base(dir) + "-" + revision([]byte(dir))[:8]
		s.added = append(s.added, addedBook{library.Entry{ID: id, Group: group}, dir})
		ids = append(ids, id)
	}
	if len(s.added) > before {
		if err := s.keepAdded(); err != nil {
			s.added = s.added[:before]
			s.mu.Unlock()
			return nil, err
		}
	}
	entries := make([]library.Entry, 0, len(s.added)-before)
	for _, book := range s.added[before:] {
		entries = append(entries, book.Entry)
	}
	s.mu.Unlock()
	// The shelf that is shown next has their titles and covers already.
	volumes := s.readBooks(ctx, entries)
	s.readMu.Lock()
	defer s.readMu.Unlock()
	if s.known == nil {
		s.known = s.loadVolumes()
	}
	for _, volume := range volumes {
		s.known[volume.ID] = volume
	}
	s.readAt = time.Time{} // Then the cache gets them too.
	return ids, nil
}

// remove takes a book that was added off the shelf.
func (s *Shelf) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadAdded()
	at := slices.IndexFunc(s.added, func(book addedBook) bool { return book.ID == id })
	if at < 0 {
		return os.ErrNotExist
	}
	before := s.added
	s.added = slices.Delete(slices.Clone(s.added), at, at+1)
	if err := s.keepAdded(); err != nil {
		s.added = before
		return err
	}
	if book := s.books[id]; book != nil {
		delete(s.books, id)
		s.left[id] = book
		go book.close()
	}
	return nil
}

var (
	errNoFolder = errors.New("no such folder")
	errNoBook   = errors.New("no book in this folder")
)

func sameFolder(a, b string) bool {
	if a == b {
		return true
	}
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	other, err := os.Stat(b)
	return err == nil && os.SameFile(one, other)
}

func hasMarkdown(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err == nil && slices.ContainsFunc(entries, func(entry os.DirEntry) bool {
		return !entry.IsDir() && strings.EqualFold(filepath.Ext(entry.Name()), ".md")
	})
}

// chooserFor returns the page on which the reader can choose a folder to add,
// or "" for a visitor from elsewhere.
//
// The page has a port of its own. Scripts in the books run at the address of
// the shelf, and there they could look at every folder and add it to read it.
func (s *Shelf) chooserFor(r *http.Request) string {
	if !s.local || !editorLocalRequest(r) {
		return ""
	}
	s.chooserOnce.Do(func() {
		ln, err := (&net.ListenConfig{}).Listen(s.ctx, "tcp", "127.0.0.1:0")
		if err != nil {
			s.logger.Warn("Books from other folders cannot be added", slog.Any("error", err))
			return
		}
		address := ln.Addr().String()
		chooser := &http.Server{Handler: s.chooserHandler(address), ReadHeaderTimeout: httpReadHeaderTimeout, ReadTimeout: httpReadTimeout, WriteTimeout: httpWriteTimeout, IdleTimeout: httpIdleTimeout}
		context.AfterFunc(s.ctx, func() { _ = chooser.Close() })
		go func() { _ = chooser.Serve(ln) }()
		s.chooser = "http://" + address + "/"
	})
	if s.chooser == "" {
		return ""
	}
	return s.chooser + "?at=" + url.QueryEscape(r.Host)
}

func (s *Shelf) chooserHandler(address string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.serveChooser)
	mux.HandleFunc("GET /folders", s.serveFolders)
	mux.HandleFunc("POST /add", s.serveAdd)
	return securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only its very own address: no other name may lead here.
		if r.Host != address || !editorLocalRequest(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

// shelfAddress is where the reader came from, which has to be on this computer.
func shelfAddress(r *http.Request) (string, bool) {
	at := r.URL.Query().Get("at")
	address, err := url.Parse("http://" + at)
	if err != nil || address.Host != at || !isLoopbackName(splitRequestHost(at)) {
		return "", false
	}
	return "http://" + at, true
}

func (s *Shelf) serveChooser(w http.ResponseWriter, r *http.Request) {
	back, ok := shelfAddress(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	view := s.view(r, nil)
	view.Home = back + s.home
	s.writePage(w, r, http.StatusOK, "folders", view)
}

func (s *Shelf) allowed(w http.ResponseWriter, r *http.Request) bool {
	if !s.local || !editorLocalRequest(r) || r.Header.Get("X-Mdpress-Shelf") != "1" {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return false
	}
	if r.Method == http.MethodPost {
		if status, problem := validateEditorWriteHeaders(r); status != 0 {
			http.Error(w, problem, status)
			return false
		}
	}
	return true
}

type folderRow struct {
	Name string       `json:"name"`
	Path string       `json:"path"`
	Kind library.Kind `json:"kind,omitempty"`
}

// serveFolders lists the folders in a folder, for choosing one to add.
func (s *Shelf) serveFolders(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(w, r) {
		return
	}
	home, _ := os.UserHomeDir()
	dir := strings.TrimSpace(r.URL.Query().Get("in"))
	switch {
	case dir == "":
		dir = filepath.Dir(s.dir)
	case dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`):
		dir = filepath.Join(home, dir[1:])
	}
	answer := struct {
		folderRow
		Up      string      `json:"up,omitempty"`
		Books   int         `json:"books"`
		Folders []folderRow `json:"folders"`
	}{Folders: []folderRow{}}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil || !filepath.IsAbs(dir) {
		http.Error(w, "No such folder", http.StatusNotFound)
		return
	}
	answer.Name, answer.Path = filepath.Base(dir), dir
	if up := filepath.Dir(dir); up != dir {
		answer.Up = up
	}
	// The system asks before a program looks into Documents or Downloads. Do
	// not have it ask for all of them because their names are shown.
	look := dir != home && answer.Up != ""
	if look {
		found := library.Detect(dir)
		answer.Kind, answer.Books = found.Kind, len(found.Books)
		if found.Kind == library.Book || len(found.Books) == 0 && hasMarkdown(dir) {
			answer.Kind, answer.Books = library.Book, 1
		}
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "node_modules" {
			continue
		}
		row := folderRow{Name: name, Path: filepath.Join(dir, name)}
		if !entry.IsDir() {
			if entry.Type()&os.ModeSymlink == 0 {
				continue
			}
			if info, err := os.Stat(row.Path); err != nil || !info.IsDir() {
				continue
			}
		}
		if look && library.IsBook(row.Path) {
			row.Kind = library.Book
		}
		answer.Folders = append(answer.Folders, row)
	}
	slices.SortFunc(answer.Folders, func(a, b folderRow) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	writeShelfJSON(w, http.StatusOK, answer)
}

// serveAdd puts a folder on the shelf and says where the reader goes next.
func (s *Shelf) serveAdd(w http.ResponseWriter, r *http.Request) {
	back, ok := shelfAddress(r)
	if !ok || !s.allowed(w, r) {
		return
	}
	var request struct{ Folder string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&request); err != nil || !filepath.IsAbs(request.Folder) {
		http.Error(w, "Name a folder.", http.StatusBadRequest)
		return
	}
	ids, err := s.add(r.Context(), request.Folder)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	next := s.home
	if len(ids) == 1 {
		next = s.href(ids[0])
	}
	writeShelfJSON(w, http.StatusOK, map[string]any{"next": back + next})
}

// serveRemove takes a book off the shelf that was added.
func (s *Shelf) serveRemove(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(w, r) {
		return
	}
	var request struct{ Book string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&request); err != nil {
		http.Error(w, "Name a book.", http.StatusBadRequest)
		return
	}
	if err := s.remove(request.Book); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeShelfJSON(w http.ResponseWriter, status int, answer any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(answer)
}
