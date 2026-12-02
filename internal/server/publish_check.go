package server

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
)

//go:embed assets/publish_check.js
var publishCheckScript string

//go:embed assets/publish_check.css
var publishCheckStyles string

//go:embed assets/outline_editor.js
var outlineEditorScript string

const publishCheckPath = "/__mdpress_publish_check"
const publishCheckAssets = `<link rel="stylesheet" href="/__mdpress_publish_check.css"><script defer src="/__mdpress_publish_check.js"></script>`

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
}

func (s *Server) registerPublishCheck(mux *http.ServeMux) {
	mux.Handle(publishCheckPath, securityHeaders(http.HandlerFunc(s.servePublishCheck)))
	if s.canEditOutline() {
		mux.Handle(outlinePath, securityHeaders(http.HandlerFunc(s.serveOutline)))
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
			_, _ = io.WriteString(w, asset.body)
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
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		fail(http.StatusMethodNotAllowed, "Use GET.")
		return
	}
	if !s.publishCheckMu.TryLock() {
		fail(http.StatusTooManyRequests, "A publish check is already running.")
		return
	}
	defer s.publishCheckMu.Unlock()

	issues, err := s.PublishCheck(r.Context())
	if err != nil {
		fail(http.StatusInternalServerError, err.Error())
		return
	}
	if issues == nil {
		issues = []PublishIssue{}
	}
	var page string
	if file := r.URL.Query().Get("chapter"); file != "" && s.PublishedPage != nil {
		page = s.PublishedPage(file)
	}
	_ = json.NewEncoder(w).Encode(struct {
		Page            string         `json:"page,omitempty"`
		Issues          []PublishIssue `json:"issues"`
		EditMode        bool           `json:"editMode,omitempty"`
		OutlineEditable bool           `json:"outlineEditable,omitempty"`
	}{Page: page, Issues: issues, EditMode: s.Editor != nil, OutlineEditable: s.canEditOutline()})
}
