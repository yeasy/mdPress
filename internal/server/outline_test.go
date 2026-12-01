package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

func TestOutlineIsAvailableOnlyInEditablePreview(t *testing.T) {
	s := NewServer("127.0.0.1", 9000, "", "", discardLogger())
	var got config.AddOutlineChapterRequest
	var writeError error
	s.ReadOutline = func(context.Context) (*config.EditableOutline, error) {
		return &config.EditableOutline{Source: "book.yaml", Revision: "r1"}, nil
	}
	s.AddOutlineChapter = func(_ context.Context, req config.AddOutlineChapterRequest) error {
		got = req
		return writeError
	}
	const body = `{"file":"notes.md","revision":"r1","before":"end.md","title":"Notes"}`
	request := func(mux *http.ServeMux, method, body string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := localPublishRequest(t.Context(), method, outlinePath)
		req.Header.Set("X-Mdpress-Editor", "1")
		req.Header.Set("Origin", "http://"+req.Host)
		req.Header.Set("Content-Type", "application/json")
		req.Body = io.NopCloser(strings.NewReader(body))
		if change != nil {
			change(req)
		}
		result := httptest.NewRecorder()
		mux.ServeHTTP(result, req)
		return result
	}
	readonly := http.NewServeMux()
	s.registerPublishCheck(readonly)
	if got := request(readonly, http.MethodPost, body, nil).Code; got != http.StatusNotFound {
		t.Fatalf("read-only write returned %d", got)
	}
	s.Editor = &SourceEditor{}
	mux := http.NewServeMux()
	s.registerPublishCheck(mux)
	if result := request(mux, http.MethodGet, "", nil); result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "book.yaml") {
		t.Fatalf("outline read: %d %s", result.Code, result.Body)
	}
	for _, tc := range []struct {
		name   string
		body   string
		change func(*http.Request)
		want   int
	}{
		{"editor header required", body, func(r *http.Request) { r.Header.Del("X-Mdpress-Editor") }, http.StatusForbidden},
		{"local preview required", body, func(r *http.Request) { r.RemoteAddr = "192.0.2.1:8000" }, http.StatusForbidden},
		{"preview origin required", body, func(r *http.Request) { r.Header.Del("Origin") }, http.StatusForbidden},
		{"JSON required", body, func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, http.StatusUnsupportedMediaType},
		{"revision required", `{"file":"notes.md"}`, nil, http.StatusBadRequest},
		{"single request required", body + body, nil, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if result := request(mux, http.MethodPost, tc.body, tc.change); result.Code != tc.want || got.File != "" {
				t.Fatalf("status %d, write callback %+v", result.Code, got)
			}
		})
	}
	if result := request(mux, http.MethodPost, body, nil); result.Code != http.StatusNoContent || got.File != "notes.md" || got.Before != "end.md" {
		t.Fatalf("normal save: %d, %+v", result.Code, got)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{config.ErrOutlineConflict, 409}, {config.ErrOutlineUnsupported, 422}, {errors.New("missing anchor"), 400}} {
		writeError = tc.err
		if result := request(mux, http.MethodPost, body, nil); result.Code != tc.status {
			t.Errorf("write error %v returned %d", tc.err, result.Code)
		}
	}
}
