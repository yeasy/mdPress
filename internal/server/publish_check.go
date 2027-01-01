package server

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
)

//go:embed assets/publish_check.js
var publishCheckScript string

//go:embed assets/publish_check.css
var publishCheckStyles string

//go:embed assets/outline_editor.js
var outlineEditorScript string

const publishCheckPath = "/__mdpress_publish_check"
const publishFixPath = publishCheckPath + ".fix"
const publishDownloadPath = publishCheckPath + ".download"
const publishCheckAssets = `<link rel="stylesheet" href="/__mdpress_publish_check.css"><script defer src="/__mdpress_publish_check.js"></script>`

// PublishReview describes saved files, including a download only in edit mode.
type PublishReview struct {
	Issues []PublishIssue `json:"issues"`
	HTML   *HTMLDownload  `json:"html,omitempty"`
}

// HTMLDownload describes the reader's copy. Render uses the reviewed book,
// never a path or build flags supplied by the browser.
type HTMLDownload struct {
	Name         string                 `json:"name"`
	Title        string                 `json:"title"`
	Author       string                 `json:"author"`
	Multilingual bool                   `json:"multilingual,omitempty"`
	Command      string                 `json:"command"`
	Output       string                 `json:"output"`
	Chapters     []string               `json:"chapters"`
	Attachments  []string               `json:"attachments,omitempty"`
	Sources      []string               `json:"sources,omitempty"`
	Revision     string                 `json:"revision,omitempty"`
	Render       func() ([]byte, error) `json:"-"`
}

func (html *HTMLDownload) canDownload(revision string) bool {
	return html != nil && html.Render != nil && html.Revision == revision
}

// PublishIssue is a diagnostic from checking the saved source. Page is the
// URL-escaped filename of its chapter in the generated preview, when available.
type PublishIssue struct {
	Kind          string `json:"kind,omitempty"`
	OutlineSource string `json:"outlineSource,omitempty"`
	Severity      string `json:"severity"`
	Message       string `json:"message"`
	File          string `json:"file,omitempty"`
	Target        string `json:"target,omitempty"`
	Page          string `json:"page,omitempty"`
	Line          int    `json:"line,omitempty"`
	// Fixes are the edits that would resolve the issue. Several mean the
	// check found more than one plausible target and the author chooses.
	Fixes []PublishFix `json:"fixes,omitempty"`
}

// PublishFix is one edit the preview can make for a publish issue. ID names
// the edit and the file content it was planned against, so a fix applies
// only while the check still proposes it. Input names the value the author
// supplies, such as "author", for a fix that adds a missing setting.
type PublishFix struct {
	ID    string `json:"id"`
	File  string `json:"file"`
	Line  int    `json:"line,omitempty"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Input string `json:"input,omitempty"`
}

// ErrPublishFixStale means the fix is no longer proposed, usually because
// its file changed since the check ran.
var ErrPublishFixStale = errors.New("the source changed since the check ran")

// ErrPublishFixValue means the value supplied for an Input fix is unusable.
var ErrPublishFixValue = errors.New("enter a value on one line")

func (s *Server) canFixPublishIssues() bool {
	return s.Editor != nil && s.ApplyPublishFix != nil
}

func (s *Server) registerPublishCheck(mux *http.ServeMux) {
	mux.Handle(publishCheckPath, securityHeaders(http.HandlerFunc(s.servePublishCheck)))
	if s.Editor != nil {
		mux.Handle("POST "+publishDownloadPath, securityHeaders(http.HandlerFunc(s.servePublishCheck)))
	}
	if s.canEditOutline() {
		mux.Handle(outlinePath, securityHeaders(http.HandlerFunc(s.serveOutline)))
	}
	if s.canFixPublishIssues() {
		mux.Handle("POST "+publishFixPath, securityHeaders(http.HandlerFunc(s.servePublishFix)))
	}
	for _, asset := range []struct{ suffix, kind, body string }{
		{".js", "text/javascript; charset=utf-8", publishCheckScript},
		{".css", "text/css; charset=utf-8", publishCheckStyles},
		{".outline.js", "text/javascript; charset=utf-8", outlineEditorScript},
	} {
		mux.Handle("GET "+publishCheckPath+asset.suffix, securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if !editorLocalRequest(r) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", asset.kind)
			_, _ = io.WriteString(w, underBase(asset.body, s.BasePath))
		})))
	}
}

func (s *Server) servePublishCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
	}
	origin := r.Header.Get("Origin")
	fetchSite := r.Header.Get("Sec-Fetch-Site")
	if !editorLocalRequest(r) || r.Header.Get("X-Mdpress-Publish-Check") != "1" ||
		(origin != "" && origin != "http://"+r.Host) || (fetchSite != "" && fetchSite != "same-origin") {
		fail(http.StatusForbidden, "Run the publish check from the local preview page.")
		return
	}
	download := s.Editor != nil && r.URL.Path == publishDownloadPath && r.Method == http.MethodPost
	var selection struct {
		Revision string `json:"revision"`
	}
	if download {
		if code, message := validateEditorWriteHeaders(r); code != 0 {
			fail(code, message)
			return
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		var trailing json.RawMessage
		if dec.Decode(&selection) != nil || dec.Decode(&trailing) != io.EOF || selection.Revision == "" {
			fail(http.StatusBadRequest, "Check the book before downloading.")
			return
		}
	} else if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		fail(http.StatusMethodNotAllowed, "Use GET.")
		return
	}
	if !s.publishCheckMu.TryLock() {
		fail(http.StatusTooManyRequests, "A publish check is already running.")
		return
	}
	defer s.publishCheckMu.Unlock()

	review, err := s.PublishCheck(r.Context())
	if err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	if review.Issues == nil {
		review.Issues = []PublishIssue{}
	}
	if s.Editor == nil {
		review.HTML = nil
	}
	if download {
		html := review.HTML
		const stale = "The book has changed. Check again before downloading."
		if !html.canDownload(selection.Revision) {
			fail(http.StatusConflict, stale)
			return
		}
		content, err := html.Render()
		if err != nil {
			fail(http.StatusUnprocessableEntity, err.Error())
			return
		}
		// An editor or another process can replace a chapter or attachment
		// while the reader copy is being assembled. Reopen the saved project
		// and check it again before sending any bytes to the browser.
		after, err := s.PublishCheck(r.Context())
		if err != nil || !after.HTML.canDownload(selection.Revision) {
			fail(http.StatusConflict, stale)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": html.Name}))
		_, _ = w.Write(content)
		return
	}
	if !s.canFixPublishIssues() {
		// Only an editable preview writes source.
		for i := range review.Issues {
			review.Issues[i].Fixes = nil
		}
	}
	var page string
	if file := r.URL.Query().Get("chapter"); file != "" && s.PublishedPage != nil {
		page = s.PublishedPage(file)
	}
	_ = json.NewEncoder(w).Encode(struct {
		Page string `json:"page,omitempty"`
		PublishReview
		EditMode        bool `json:"editMode,omitempty"`
		OutlineEditable bool `json:"outlineEditable,omitempty"`
	}{Page: page, PublishReview: review, EditMode: s.Editor != nil, OutlineEditable: s.canEditOutline()})
}

// servePublishFix applies one fix the publish check proposed.
func (s *Server) servePublishFix(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
	}
	if !editorLocalRequest(r) || r.Header.Get("X-Mdpress-Publish-Check") != "1" {
		fail(http.StatusForbidden, "Fix issues from the local preview page.")
		return
	}
	if status, message := validateEditorWriteHeaders(r); status != 0 {
		fail(status, message)
		return
	}
	var request struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}
	var trailing json.RawMessage
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&request) != nil || dec.Decode(&trailing) != io.EOF || request.ID == "" || len(request.ID) > 128 {
		fail(http.StatusBadRequest, "Expected the id of a proposed fix.")
		return
	}
	if !s.publishCheckMu.TryLock() {
		fail(http.StatusTooManyRequests, "A publish check is already running.")
		return
	}
	defer s.publishCheckMu.Unlock()
	switch err := s.ApplyPublishFix(r.Context(), request.ID, request.Value); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, ErrPublishFixStale):
		fail(http.StatusConflict, err.Error())
	case errors.Is(err, ErrPublishFixValue):
		fail(http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, os.ErrPermission):
		fail(http.StatusForbidden, "The file could not be written. Check its permissions.")
	default:
		fail(http.StatusInternalServerError, err.Error())
	}
}
