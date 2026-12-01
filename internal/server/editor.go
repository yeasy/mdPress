package server

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

//go:embed assets/editor.js
var editorScript string

//go:embed assets/editor.css
var editorStyles string

const editorPath = "/__mdpress_edit"
const editorAssets = `<link rel="stylesheet" href="/__mdpress_edit.css"><script src="/__mdpress_edit.js"></script>`
const maxEditorSource = 4 << 20

// SourceEditor restricts access to files that produced chapters in the last
// preview build. The browser selects a page and section, never a disk path.
type SourceEditor struct {
	mu    sync.Mutex
	dir   string
	pages map[string]string
}

func (e *SourceEditor) SetPages(dir string, pages map[string]string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.dir, e.pages = dir, pages
}

var editorChapterMarker = regexp.MustCompile(`<span hidden data-reader-chapter="([^"]+)"`)

// Keep the capability marker in the chapter body so the SPA router carries it
// along when it swaps chapters. The marker is never written into site output.
func (e *SourceEditor) markPage(page string) (string, bool) {
	match := editorChapterMarker.FindStringSubmatchIndex(page)
	if match == nil {
		return page, false
	}
	e.mu.Lock()
	editable := e.pages[html.UnescapeString(page[match[2]:match[3]])] != ""
	e.mu.Unlock()
	if editable {
		pos := match[1]
		page = page[:pos] + " data-mdpress-editable" + page[pos:]
	}
	return page, true
}

type sourceResponse struct {
	Text     *string `json:"text,omitempty"`
	Revision string  `json:"revision,omitempty"`
	Project  string  `json:"project,omitempty"`
	File     string  `json:"file,omitempty"`
	Changed  bool    `json:"changed"`
	Error    string  `json:"error,omitempty"`
}

func revision(src []byte) string {
	sum := sha256.Sum256(src)
	return hex.EncodeToString(sum[:])
}

func editorLocalRequest(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(peer).IsLoopback() && isLoopbackName(splitRequestHost(r.Host)) &&
		r.Header.Get("Forwarded") == "" && r.Header.Get("X-Forwarded-Host") == "" && r.Header.Get("X-Forwarded-For") == ""
}

func (e *SourceEditor) register(mux *http.ServeMux) {
	mux.HandleFunc(editorPath, e.serveSource)
	for _, asset := range []struct{ suffix, kind, body string }{
		{".js", "text/javascript; charset=utf-8", editorScript},
		{".css", "text/css; charset=utf-8", editorStyles},
	} {
		mux.HandleFunc("GET "+editorPath+asset.suffix, func(w http.ResponseWriter, r *http.Request) {
			if !editorLocalRequest(r) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", asset.kind)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = io.WriteString(w, asset.body)
		})
	}
}

func (e *SourceEditor) serveSource(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	reply := func(status int, v sourceResponse) { w.WriteHeader(status); _ = json.NewEncoder(w).Encode(v) }
	fail := func(status int, msg string) { reply(status, sourceResponse{Error: msg}) }
	if !editorLocalRequest(r) || r.Header.Get("X-Mdpress-Editor") != "1" {
		fail(http.StatusForbidden, "The editor is available from the local preview page.")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, PUT")
		fail(http.StatusMethodNotAllowed, "Use GET or PUT.")
		return
	}
	var edit struct {
		Text     *string
		Revision string
	}
	if r.Method == http.MethodPut {
		expected := (&url.URL{Scheme: "http", Host: r.Host}).String()
		if r.Header.Get("Origin") != expected {
			fail(http.StatusForbidden, "Save from the preview page that opened the editor.")
			return
		}
		kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if kind != "application/json" {
			fail(http.StatusUnsupportedMediaType, "Expected JSON.")
			return
		}
		var trailing json.RawMessage
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEditorSource*6+1024))
		if dec.Decode(&edit) != nil || dec.Decode(&trailing) != io.EOF || edit.Text == nil || edit.Revision == "" || len(*edit.Text) > maxEditorSource || strings.ContainsRune(*edit.Text, 0) {
			fail(http.StatusBadRequest, "Invalid source or revision.")
			return
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	rel := e.pages[r.URL.Query().Get("page")]
	if rel == "" || !filepath.IsLocal(rel) || !strings.EqualFold(filepath.Ext(rel), ".md") {
		fail(http.StatusNotFound, "This page has no editable Markdown source.")
		return
	}
	book, err := os.OpenRoot(e.dir)
	if err != nil {
		fail(http.StatusInternalServerError, "Could not open the book folder.")
		return
	}
	defer book.Close() //nolint:errcheck
	folder, err := book.OpenRoot(filepath.Dir(rel))
	if err != nil {
		fail(http.StatusNotFound, "Could not find the chapter folder.")
		return
	}
	defer folder.Close() //nolint:errcheck
	name := filepath.Base(rel)
	src, info, err := readEditorSource(folder, name)
	if err != nil {
		fail(http.StatusUnprocessableEntity, "The chapter must be a regular UTF-8 Markdown file under 4 MiB.")
		return
	}
	id := r.URL.Query().Get("section")
	start, end, ok := editorSection(src, id)
	digest := revision(src)
	v := sourceResponse{Revision: digest, Project: revision([]byte(e.dir)), File: filepath.ToSlash(rel)}
	if ok {
		selected := string(src[start:end])
		v.Text = &selected
	}
	if r.Method == http.MethodPut && digest != edit.Revision {
		v.Error = "The source changed on disk. Your draft is safe."
		reply(http.StatusConflict, v)
		return
	}
	if !ok {
		fail(http.StatusNotFound, "This heading could not be matched to the Markdown source.")
		return
	}
	if r.Method == http.MethodGet {
		reply(http.StatusOK, v)
		return
	}
	replacement := editorLineEndings(*v.Text, *edit.Text)
	if replacement == *v.Text {
		reply(http.StatusOK, sourceResponse{Revision: digest})
		return
	}
	// Keep the following heading on its own line even if the final newline
	// was removed while editing this section.
	if end < len(src) && replacement != "" && !strings.HasSuffix(replacement, "\n") && !strings.HasSuffix(replacement, "\r") {
		newline := "\n"
		if strings.HasSuffix(*v.Text, "\r\n") {
			newline = "\r\n"
		} else if strings.HasSuffix(*v.Text, "\r") {
			newline = "\r"
		}
		replacement += newline
	}
	var updated bytes.Buffer
	updated.Grow(start + len(replacement) + len(src) - end)
	updated.Write(src[:start])
	updated.WriteString(replacement)
	updated.Write(src[end:])
	if updated.Len() > maxEditorSource {
		fail(http.StatusBadRequest, "The chapter exceeds 4 MiB.")
		return
	}
	if err := writeEditorSource(folder, name, info.Mode().Perm(), src, updated.Bytes()); err != nil {
		if errors.Is(err, errEditorChanged) {
			fail(http.StatusConflict, "The source changed on disk. Reopen the editor to review it.")
			return
		}
		fail(http.StatusInternalServerError, "Could not write the chapter. Your draft is safe.")
		return
	}
	reply(http.StatusOK, sourceResponse{Revision: revision(updated.Bytes()), Changed: true})
}

func readEditorSource(dir *os.Root, name string) ([]byte, os.FileInfo, error) {
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxEditorSource {
		return nil, nil, fmt.Errorf("uneditable source")
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close() //nolint:errcheck
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, nil, errEditorChanged
	}
	data, err := io.ReadAll(io.LimitReader(f, maxEditorSource+1))
	if err != nil || len(data) > maxEditorSource || !utf8.Valid(data) || bytes.IndexByte(data, 0) != -1 {
		return nil, nil, fmt.Errorf("invalid text source")
	}
	return data, info, nil
}

var errEditorChanged = errors.New("source changed")

func writeEditorSource(dir *os.Root, name string, mode os.FileMode, original, updated []byte) error {
	temp := ".mdpress-tmp-" + rand.Text()
	f, err := dir.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer dir.Remove(temp) //nolint:errcheck
	_, err = f.Write(updated)
	if err == nil {
		err = f.Chmod(mode)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	current, _, err := readEditorSource(dir, name)
	if err != nil || !bytes.Equal(current, original) {
		return errEditorChanged
	}
	return dir.Rename(temp, name)
}

// A textarea normalizes CRLF to LF. Keep the original endings on unchanged
// lines and use the section's predominant ending for newly inserted lines.
func editorLineEndings(old, edited string) string {
	if !strings.Contains(old, "\r\n") {
		if strings.Contains(old, "\r") && !strings.Contains(old, "\n") {
			return strings.ReplaceAll(strings.ReplaceAll(edited, "\r\n", "\n"), "\n", "\r")
		}
		return edited
	}
	before := strings.Split(old, "\n")
	after := strings.Split(strings.ReplaceAll(edited, "\r\n", "\n"), "\n")
	left, right := 0, 0
	for left < min(len(before), len(after)) && strings.TrimSuffix(before[left], "\r") == after[left] {
		left++
	}
	for right < min(len(before), len(after))-left && strings.TrimSuffix(before[len(before)-1-right], "\r") == after[len(after)-1-right] {
		right++
	}
	copy(after[:left], before[:left])
	copy(after[len(after)-right:], before[len(before)-right:])
	defaultCRLF := strings.Count(old, "\r\n")*2 >= len(before)-1
	for i := left; i < len(after)-right && i < len(after)-1; i++ {
		crlf := defaultCRLF
		if len(before) == len(after) {
			crlf = strings.HasSuffix(before[i], "\r")
		}
		if crlf {
			after[i] += "\r"
		}
	}
	return strings.Join(after, "\n")
}
