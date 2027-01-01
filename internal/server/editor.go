package server

import (
	"bytes"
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
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	livepreview "github.com/yeasy/mdpress/desktop/macos/live-preview"
	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/mermaid"
	"github.com/yeasy/mdpress/pkg/utils"
)

//go:embed assets/editor.js
var editorScript string

//go:embed assets/editor.css
var editorStyles string

const editorPath = "/__mdpress_edit"
const maxEditorAssetAge = "max-age=31536000, immutable"

// editorFile is one of the editor's files. Its address carries a digest of
// its content, so a page can keep a copy for good: a new mdpress serves new
// content at a new address.
type editorFile struct{ suffix, kind, body, digest string }

// editorFiles builds the editor's files once, when edit mode first needs
// them: the passage editor alone is about a megabyte.
var editorFiles = sync.OnceValue(func() []editorFile {
	files := []editorFile{
		{".js", "text/javascript; charset=utf-8", editorScript, ""},
		{".passage.js", "text/javascript; charset=utf-8", livepreview.Script(), ""},
		{".css", "text/css; charset=utf-8", editorStyles, ""},
		{".mermaid.js", "text/javascript; charset=utf-8", string(mermaid.Script()), ""},
	}
	for i := range files {
		sum := sha256.Sum256([]byte(files[i].body))
		files[i].digest = hex.EncodeToString(sum[:8])
	}
	return files
})

func editorFileURL(suffix string) string {
	for _, file := range editorFiles() {
		if file.suffix == suffix {
			return editorPath + suffix + "?v=" + file.digest
		}
	}
	return editorPath + suffix
}

// editorAssets is the markup that loads the editor into a page. The scripts
// are deferred so the megabyte of passage editor no longer holds up the
// first paint of every chapter.
var editorAssets = sync.OnceValue(func() string {
	return `<link rel="stylesheet" href="` + editorFileURL(".css") + `"><script defer src="` + editorFileURL(".passage.js") +
		`"></script><script defer src="` + editorFileURL(".js") + `"></script>`
})

const maxEditorSource = 4 << 20

// SourceEditor restricts access to files that produced chapters in the last
// preview build. The browser selects a page and an optional section or block.
type SourceEditor struct {
	mu      sync.Mutex
	dir     string
	pages   map[string]string
	targets map[string]linkrewrite.Target
	onSave  func(string)
	base    string            // see Server.BasePath
	saves   map[string]string // source path to last revision already scheduled for preview
	// Retitle changes the title a chapter shows, given its source relative
	// to the book folder, the title the page showed and the new title.
	// Configure it before the server starts to let pages edit their title.
	Retitle func(file, from, title string) error
	// TitleEditable reports whether the active chapter list lets Retitle
	// change titles; a page offers title editing only then.
	TitleEditable func() bool
}

// Retitle reports these errors so the page can explain them.
var (
	// ErrTitleUnsupported marks a chapter title the preview cannot change.
	ErrTitleUnsupported = errors.New("this chapter title cannot be edited in the preview")
	// ErrTitleChanged means the title on disk is no longer the one shown.
	ErrTitleChanged = errors.New("the title changed on disk")
)

func (e *SourceEditor) SetPages(dir string, pages map[string]string) {
	targets := make(map[string]linkrewrite.Target, len(pages))
	for page, file := range pages {
		targets[linkrewrite.NormalizePath(file)] = linkrewrite.Target{PageFilename: page}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.dir, e.pages, e.targets = dir, pages, targets
	for path := range e.saves {
		rel, err := filepath.Rel(dir, path)
		if _, present := targets[linkrewrite.NormalizePath(rel)]; err != nil || !present {
			delete(e.saves, path)
		}
	}
}

// An atomic replacement can generate multiple notifications, including a
// removal. Ignore them only while the file still contains our exact save.
// The source lock spans replacement and registration of its revision.
func (e *SourceEditor) savedRevision(path string) bool {
	if e == nil || !config.IsChapterMarkdown(path) {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	digest, ok := e.saves[path]
	if !ok {
		return false
	}
	if folder, err := os.OpenRoot(filepath.Dir(path)); err == nil {
		defer folder.Close() //nolint:errcheck
		if data, _, err := readEditorSource(folder, filepath.Base(path)); err == nil && revision(data) == digest {
			return true
		}
	}
	delete(e.saves, path)
	return false
}

func editableSource(rel string) bool {
	return filepath.IsLocal(rel) && config.IsChapterMarkdown(rel)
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
	editable := editableSource(e.pages[html.UnescapeString(page[match[2]:match[3]])])
	project := revision([]byte(e.dir))
	e.mu.Unlock()
	attributes := ` data-mdpress-project="` + project + `"`
	if editable {
		attributes += " data-mdpress-editable"
		if e.Retitle != nil && (e.TitleEditable == nil || e.TitleEditable()) {
			attributes += " data-mdpress-title-editable"
		}
	}
	pos := match[1]
	return page[:pos] + attributes + page[pos:], true
}

type sourceResponse struct {
	Text            *string `json:"text,omitempty"`
	Revision        string  `json:"revision,omitempty"`
	Block           string  `json:"block,omitempty"`
	PreviewRevision string  `json:"previewRevision,omitempty"`
	PreviewDelta    int     `json:"previewDelta,omitempty"`
	Unique          bool    `json:"unique,omitempty"`
	Anchor          string  `json:"anchor,omitempty"`
	Caret           *int    `json:"caret,omitempty"`
	Project         string  `json:"project,omitempty"`
	File            string  `json:"file,omitempty"`
	Changed         bool    `json:"changed"`
	Error           string  `json:"error,omitempty"`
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

func editorPageRequest(r *http.Request) bool {
	return editorLocalRequest(r) && r.Header.Get("X-Mdpress-Editor") == "1"
}

func validateEditorWriteHeaders(r *http.Request) (int, string) {
	expected := (&url.URL{Scheme: "http", Host: r.Host}).String()
	if r.Header.Get("Origin") != expected {
		return http.StatusForbidden, "Save from the preview page that opened the editor."
	}
	kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kind != "application/json" {
		return http.StatusUnsupportedMediaType, "Expected JSON."
	}
	return 0, ""
}

func (e *SourceEditor) register(mux *http.ServeMux) {
	mux.HandleFunc(editorPath, e.serveSource)
	mux.HandleFunc("GET "+editorPath+".link", e.serveLink)
	if e.Retitle != nil {
		mux.HandleFunc(editorPath+".title", e.serveTitle)
	}
	for _, asset := range editorFiles() {
		if asset.suffix == ".js" {
			asset.body = underBase(asset.body, e.base)
		}
		mux.HandleFunc("GET "+editorPath+asset.suffix, func(w http.ResponseWriter, r *http.Request) {
			if !editorLocalRequest(r) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", asset.kind)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			// The address a page links to names this content, so it never
			// changes; any other address, such as the Mermaid copy the
			// editor loads by name, is checked again on each use.
			if r.URL.Query().Get("v") == asset.digest {
				w.Header().Set("Cache-Control", maxEditorAssetAge)
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			w.Header().Set("ETag", `"`+asset.digest+`"`)
			http.ServeContent(w, r, "", time.Time{}, strings.NewReader(asset.body))
		})
	}
}

func (e *SourceEditor) serveLink(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !editorPageRequest(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	page, target := r.URL.Query().Get("page"), r.URL.Query().Get("target")
	e.mu.Lock()
	from := e.pages[page]
	dest, ok := linkrewrite.SiteDestination(target, from, page, e.targets)
	e.mu.Unlock()
	if from == "" || !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(struct {
		Href string `json:"href"`
	}{dest})
}

func (e *SourceEditor) serveTitle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	fail := func(status int, msg string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(sourceResponse{Error: msg})
	}
	if !editorPageRequest(r) {
		fail(http.StatusForbidden, "The editor is available from the local preview page.")
		return
	}
	if r.Method != http.MethodPut {
		w.Header().Set("Allow", "PUT")
		fail(http.StatusMethodNotAllowed, "Use PUT.")
		return
	}
	if status, message := validateEditorWriteHeaders(r); status != 0 {
		fail(status, message)
		return
	}
	var edit struct{ Page, From, Title string }
	var trailing json.RawMessage
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&edit) != nil || dec.Decode(&trailing) != io.EOF || edit.Page == "" || edit.From == "" {
		fail(http.StatusBadRequest, "Expected the page, its current title and the new title.")
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	rel := e.pages[edit.Page]
	if !editableSource(rel) {
		fail(http.StatusNotFound, "This page has no editable Markdown source.")
		return
	}
	err := e.Retitle(rel, edit.From, edit.Title)
	switch {
	case err == nil:
		_ = json.NewEncoder(w).Encode(sourceResponse{Changed: strings.TrimSpace(edit.Title) != strings.TrimSpace(edit.From)})
	case errors.Is(err, ErrTitleUnsupported):
		_, reason, _ := strings.Cut(err.Error(), ": ")
		fail(http.StatusUnprocessableEntity, reason)
	case errors.Is(err, ErrTitleChanged):
		fail(http.StatusConflict, "The title changed on disk. The page will show the current title.")
	default:
		fail(http.StatusInternalServerError, "Could not change the title: "+err.Error())
	}
}

func (e *SourceEditor) serveSource(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	reply := func(status int, v sourceResponse) { w.WriteHeader(status); _ = json.NewEncoder(w).Encode(v) }
	fail := func(status int, msg string) { reply(status, sourceResponse{Error: msg}) }
	if !editorPageRequest(r) {
		fail(http.StatusForbidden, "The editor is available from the local preview page.")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, PUT")
		fail(http.StatusMethodNotAllowed, "Use GET or PUT.")
		return
	}
	var edit struct {
		Text      *string
		Revision  string
		Structure *editorStructure
	}
	if r.Method == http.MethodPut {
		if status, message := validateEditorWriteHeaders(r); status != 0 {
			fail(status, message)
			return
		}
		var trailing json.RawMessage
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEditorSource*6+1024))
		if dec.Decode(&edit) != nil || dec.Decode(&trailing) != io.EOF || edit.Text == nil || edit.Revision == "" || len(*edit.Text) > maxEditorSource || strings.ContainsRune(*edit.Text, 0) {
			fail(http.StatusBadRequest, "Invalid source or revision.")
			return
		}
	}
	query := r.URL.Query()
	id, block := query.Get("section"), query.Get("block")
	if query.Has("block") && (id != "" || block == "") {
		fail(http.StatusBadRequest, "Choose a section or a block.")
		return
	}
	if edit.Structure != nil && block == "" {
		fail(http.StatusBadRequest, "Choose a paragraph to edit.")
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	rel := e.pages[query.Get("page")]
	if !editableSource(rel) {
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
	digest := revision(src)
	v := sourceResponse{Revision: digest, Project: revision([]byte(e.dir)), File: filepath.ToSlash(rel)}
	const changed = "The source changed on disk. Your draft is safe."
	stale := r.Method == http.MethodPut && digest != edit.Revision
	var start, end int
	var ok bool
	if block == "" {
		start, end, ok = editorSection(src, id)
	} else {
		start, end, err = editorBlock(src, block, digest)
		if stale || errors.Is(err, errEditorChanged) {
			fail(http.StatusConflict, changed)
			return
		}
		if err != nil {
			fail(http.StatusBadRequest, "Invalid source block.")
			return
		}
		ok = true
	}
	if ok {
		selected := string(src[start:end])
		v.Text = &selected
	}
	if stale {
		v.Error = changed
		reply(http.StatusConflict, v)
		return
	}
	if !ok {
		fail(http.StatusNotFound, "This heading could not be matched to the Markdown source.")
		return
	}
	if r.Method == http.MethodGet {
		if block != "" {
			v.Unique = uniqueEditorBlock(editorPreviewSource(src), src[start:end])
		}
		reply(http.StatusOK, v)
		return
	}
	selected := *v.Text
	replacement := editorLineEndings(selected, *edit.Text)
	if block != "" && !strings.ContainsAny(selected, "\r\n") && strings.Contains(replacement, "\n") {
		replacement = strings.ReplaceAll(replacement, "\r\n", "\n")
		replacement = strings.ReplaceAll(replacement, "\n", editorNearbyLineEnding(src, start, end))
	}
	patch := editorPatch{start: start, end: end, text: replacement}
	if edit.Structure != nil {
		patch, err = edit.Structure.apply(src, block, patch)
		if err != nil {
			fail(http.StatusBadRequest, "The paragraphs could not be matched in the Markdown source.")
			return
		}
	}
	if patch.text == string(src[patch.start:patch.end]) {
		saved := sourceResponse{Revision: digest, Block: block}
		if block != "" {
			preview := editorPreviewSource(src)
			saved.PreviewRevision = revision(preview)
			saved.Unique = uniqueEditorBlock(preview, src[start:end])
		}
		reply(http.StatusOK, saved)
		return
	}
	// Keep the following heading on its own line even if the final newline
	// was removed while editing this section.
	if block == "" && end < len(src) && replacement != "" && !strings.HasSuffix(replacement, "\n") && !strings.HasSuffix(replacement, "\r") {
		newline := "\n"
		if strings.HasSuffix(selected, "\r\n") {
			newline = "\r\n"
		} else if strings.HasSuffix(selected, "\r") {
			newline = "\r"
		}
		patch.text += newline
	}
	var updated bytes.Buffer
	updated.Grow(patch.start + len(patch.text) + len(src) - patch.end)
	updated.Write(src[:patch.start])
	updated.WriteString(patch.text)
	updated.Write(src[patch.end:])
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
	saved := sourceResponse{Revision: revision(updated.Bytes()), Changed: true}
	if e.onSave != nil {
		path := filepath.Join(e.dir, rel)
		if e.saves == nil {
			e.saves = make(map[string]string)
		}
		e.saves[path] = saved.Revision
		e.onSave(path)
	}
	if block != "" {
		saved.Block = fmt.Sprintf("raw:%s:%d:%d", saved.Revision, patch.start, len(patch.text))
		preview := editorPreviewSource(updated.Bytes())
		saved.PreviewRevision = revision(preview)
		saved.Unique = uniqueEditorBlock(preview, []byte(patch.text))
		saved.PreviewDelta = editorUTF16Length(editorNormalizeLineEndings([]byte(patch.text))) -
			editorUTF16Length(editorNormalizeLineEndings(src[patch.start:patch.end]))
	}
	if patch.caret != nil {
		joined := string(editorNormalizeLineEndings([]byte(patch.text)))
		offset := editorUTF16Length(editorPreviewSource(src[:patch.start]))
		length := editorUTF16Length([]byte(joined))
		saved.Anchor = fmt.Sprintf("%s:%d:%d", saved.PreviewRevision, offset, length)
		saved.Caret, saved.Text = patch.caret, &joined
	}
	reply(http.StatusOK, saved)
}

var errEditorBlock = errors.New("invalid source block range")

const editorBOM = "\xef\xbb\xbf"

func editorPreviewSource(src []byte) []byte {
	return editorNormalizeLineEndings(bytes.TrimPrefix(src, []byte(editorBOM)))
}

// A repeated passage cannot be identified by its text after an external
// change. Check the saved Markdown, including passages the page does not show.
func uniqueEditorBlock(preview, text []byte) bool {
	return len(text) != 0 && bytes.Count(preview, editorNormalizeLineEndings(text)) == 1
}

func editorNormalizeLineEndings(src []byte) []byte {
	if bytes.IndexByte(src, '\r') < 0 {
		return src
	}
	src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(src, []byte("\r"), []byte("\n"))
}

// Rendered markers count UTF-16 units in normalized Markdown. An ongoing
// edit receives exact byte offsets in the saved file, even for an empty block
// or a file with mixed line endings.
type editorBlockMarker struct {
	digest         string
	offset, length int
	continuation   bool
}

func parseEditorBlock(marker string) (editorBlockMarker, error) {
	marker, continuation := strings.CutPrefix(marker, "raw:")
	digest, coords, _ := strings.Cut(marker, ":")
	offsetText, lengthText, _ := strings.Cut(coords, ":")
	offset, offsetErr := strconv.Atoi(offsetText)
	length, lengthErr := strconv.Atoi(lengthText)
	if len(digest) != sha256.Size*2 || offsetErr != nil || lengthErr != nil || offset < 0 ||
		offset > maxEditorSource || length < 0 || length > maxEditorSource-offset {
		return editorBlockMarker{}, errEditorBlock
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return editorBlockMarker{}, errEditorBlock
	}
	if !continuation && (length == 0 || length > 32<<10) { // The largest table with a marker.
		return editorBlockMarker{}, errEditorBlock
	}
	return editorBlockMarker{digest, offset, length, continuation}, nil
}

func editorBlock(src []byte, marker, rawRevision string) (start, end int, err error) {
	parsed, err := parseEditorBlock(marker)
	if err != nil {
		return 0, 0, err
	}
	limit := parsed.offset + parsed.length
	if parsed.continuation {
		if parsed.digest != rawRevision {
			return 0, 0, errEditorChanged
		}
		if limit > len(src) || (parsed.offset < len(src) && !utf8.RuneStart(src[parsed.offset])) || (limit < len(src) && !utf8.RuneStart(src[limit])) {
			return 0, 0, errEditorBlock
		}
		return parsed.offset, limit, nil
	}
	if parsed.digest != revision(editorPreviewSource(src)) {
		return 0, 0, errEditorChanged
	}
	return editorUTF16Range(src, parsed.offset, limit)
}

func editorUTF16Range(src []byte, from, to int) (start, end int, err error) {
	raw := bytes.TrimPrefix(src, []byte(editorBOM))
	targets := [2]int{from, to}
	var indexes [2]int
	bom := len(src) - len(raw)
	for i, pos, units := 0, 0, 0; i < len(targets); {
		if units == targets[i] {
			indexes[i] = bom + pos
			i++
			continue
		}
		if units > targets[i] || pos == len(raw) {
			return 0, 0, errEditorBlock
		}
		r, width := utf8.DecodeRune(raw[pos:])
		if r == '\r' && pos+1 < len(raw) && raw[pos+1] == '\n' {
			width = 2
		}
		if r > 0xffff {
			units++ // A supplementary character occupies two UTF-16 units.
		}
		units++
		pos += width
	}
	return indexes[0], indexes[1], nil
}

func editorNearbyLineEnding(src []byte, start, end int) string {
	next := bytes.IndexAny(src[end:], "\r\n")
	if next >= 0 {
		line := src[end+next:]
		if bytes.HasPrefix(line, []byte("\r\n")) {
			return "\r\n"
		}
		return string(line[:1])
	}
	prev := bytes.LastIndexAny(src[:start], "\r\n")
	if prev >= 1 && src[prev] == '\n' && src[prev-1] == '\r' {
		return "\r\n"
	}
	if prev >= 0 {
		return string(src[prev : prev+1])
	}
	return "\n"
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
	return utils.ReplaceRootFile(dir, name, mode, updated, func() error {
		current, _, err := readEditorSource(dir, name)
		if err != nil || !bytes.Equal(current, original) {
			return errEditorChanged
		}
		return nil
	})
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
