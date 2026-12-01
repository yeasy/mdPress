package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/yeasy/mdpress/internal/config"
)

const outlinePath = "/__mdpress_outline"

func (s *Server) canEditOutline() bool {
	return s.Editor != nil && s.ReadOutline != nil && s.AddOutlineChapter != nil
}

func (s *Server) serveOutline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, message string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
	}
	if !editorPageRequest(r) {
		fail(http.StatusForbidden, "Open the outline from the local editable preview.")
		return
	}
	var err error
	switch r.Method {
	case http.MethodGet:
		var outline *config.EditableOutline
		outline, err = s.ReadOutline(r.Context())
		if err == nil {
			_ = json.NewEncoder(w).Encode(outline)
			return
		}
	case http.MethodPost:
		if status, message := validateEditorWriteHeaders(r); status != 0 {
			fail(status, message)
			return
		}
		var chapter config.AddOutlineChapterRequest
		var trailing json.RawMessage
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&chapter) != nil || dec.Decode(&trailing) != io.EOF || chapter.Revision == "" || chapter.File == "" {
			fail(http.StatusBadRequest, "Expected one chapter file and the current outline revision.")
			return
		}
		err = s.AddOutlineChapter(r.Context(), chapter)
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		fail(http.StatusMethodNotAllowed, "Use GET or POST.")
		return
	}
	switch {
	case errors.Is(err, config.ErrOutlineConflict):
		fail(http.StatusConflict, err.Error())
	case errors.Is(err, config.ErrOutlineUnsupported):
		fail(http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, os.ErrPermission):
		fail(http.StatusForbidden, "The outline could not be opened for this operation. Check its permissions.")
	default:
		status := http.StatusBadRequest
		if r.Method == http.MethodGet {
			status = http.StatusInternalServerError
		}
		fail(status, err.Error())
	}
}
