package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/markdown"
)

func TestSourceEditorResolvesLinksFromTheSourceDirectory(t *testing.T) {
	editor := new(SourceEditor)
	editor.SetPages(t.TempDir(), map[string]string{
		"preview/current.html": "notes/first.md",
		"reference/index.html": "reference/a guide.md",
	})
	query := url.Values{"page": {"preview/current.html"}, "target": {"../reference/a%20guide.md?mode=full#start"}}
	mux := http.NewServeMux()
	editor.register(mux)
	call := func(header bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:9000"+editorPath+".link?"+query.Encode(), nil)
		req.RemoteAddr = "127.0.0.1:9123"
		if header {
			req.Header.Set("X-Mdpress-Editor", "1")
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	if res := call(false); res.Code != http.StatusForbidden {
		t.Fatalf("request without editor header: %d", res.Code)
	}
	res := call(true)
	var result struct{ Href string }
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &result) != nil ||
		result.Href != "../reference/index.html?mode=full#start" {
		t.Fatalf("generated destination: %d %s", res.Code, res.Body)
	}
	query.Set("target", "../unpublished.md")
	if res := call(true); res.Code != http.StatusNotFound {
		t.Fatalf("unpublished target: %d", res.Code)
	}
}

func TestSourceEditorRoundTrip(t *testing.T) {
	for _, name := range []string{"chapter.md", "chapter.Markdown"} {
		t.Run(name, func(t *testing.T) { sourceRoundTrip(t, name) })
	}
}

func sourceRoundTrip(t *testing.T, name string) {
	dir := t.TempDir()
	file := filepath.Join(dir, name)
	original := "# 交付\r\n\r\n## 预览 {#preview}\r\n\r\n校正一个错子。\r\n\r\n## 发布\r\n\r\n表格   |  原样\r\n"
	if err := os.WriteFile(file, []byte(original), 0o640); err != nil {
		t.Fatal(err)
	}
	editor := new(SourceEditor)
	editor.SetPages(dir, map[string]string{"chapter.html": name})
	call := func(method, page, section, origin string, body []byte) (int, sourceResponse) {
		t.Helper()
		req := httptest.NewRequestWithContext(context.Background(), method, "http://127.0.0.1:9000"+editorPath, bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:9123"
		v := req.URL.Query()
		v.Set("page", page)
		v.Set("section", section)
		req.URL.RawQuery = v.Encode()
		req.Header.Set("X-Mdpress-Editor", "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		editor.serveSource(w, req)
		var result sourceResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return w.Code, result
	}
	status, base := call(http.MethodGet, "chapter.html", "preview", "", nil)
	if status != 200 || base.Text == nil || !strings.Contains(*base.Text, "错子") || strings.Contains(*base.Text, "## 发布") {
		t.Fatalf("read status=%d body=%+v", status, base)
	}
	payload, err := json.Marshal(map[string]string{"text": strings.ReplaceAll(strings.ReplaceAll(*base.Text, "\r\n", "\n"), "错子", "错字"), "revision": base.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if status, _ := call(http.MethodPut, "chapter.html", "preview", "https://example.com", payload); status != 403 {
		t.Fatalf("cross-site status %d", status)
	}
	if status, _ := call(http.MethodGet, "../chapter.md", "", "", nil); status != 404 {
		t.Fatalf("unlisted page status %d", status)
	}
	status, saved := call(http.MethodPut, "chapter.html", "preview", "http://127.0.0.1:9000", payload)
	if status != 200 || !saved.Changed {
		t.Fatalf("save status=%d body=%+v", status, saved)
	}
	want := strings.ReplaceAll(original, "错子", "错字")
	actual, err := os.ReadFile(file)
	if err != nil || string(actual) != want {
		t.Fatalf("saved %q, want %q: %v", actual, want, err)
	}
	status, conflict := call(http.MethodPut, "chapter.html", "preview", "http://127.0.0.1:9000", payload)
	if status != 409 || conflict.Text == nil || !strings.Contains(*conflict.Text, "错字") || conflict.Revision != saved.Revision {
		t.Fatalf("stale save status=%d body=%+v", status, conflict)
	}
}

func TestSourceEditorBlockRoundTrip(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "chapter.md")
	original := "\ufeff# 交付 🚀\r\n\r\n校正 **错子**。📚\r\n\r\n## 发布\r\n\r\n表格   |  原样\r\n"
	if err := os.WriteFile(file, []byte(original), 0o640); err != nil {
		t.Fatal(err)
	}
	parser := markdown.NewParser(markdown.WithReaderEditRanges())
	rendered, _, err := parser.Parse([]byte(strings.ReplaceAll(original, "\r\n", "\n")))
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`<p data-mdpress-inline="([^"]+)">校正`).FindStringSubmatch(rendered)
	if match == nil {
		t.Fatalf("parser did not mark the paragraph: %s", rendered)
	}

	editor := new(SourceEditor)
	editor.SetPages(dir, map[string]string{"chapter.html": "chapter.md"})
	call := func(method string, params url.Values, body []byte) (int, sourceResponse) {
		t.Helper()
		req := httptest.NewRequestWithContext(context.Background(), method, "http://127.0.0.1:9000"+editorPath+"?"+params.Encode(), bytes.NewReader(body))
		req.RemoteAddr = "127.0.0.1:9123"
		req.Header.Set("X-Mdpress-Editor", "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://127.0.0.1:9000")
		w := httptest.NewRecorder()
		editor.serveSource(w, req)
		var result sourceResponse
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return w.Code, result
	}
	params := url.Values{"page": {"chapter.html"}, "block": {match[1]}}
	status, source := call(http.MethodGet, params, nil)
	if status != http.StatusOK || source.Text == nil || *source.Text != "校正 **错子**。📚" || !source.Unique {
		t.Fatalf("read status=%d body=%+v", status, source)
	}
	params.Set("section", "发布")
	if status, _ := call(http.MethodGet, params, nil); status != http.StatusBadRequest {
		t.Fatalf("mixed targeting status=%d", status)
	}
	params.Del("section")
	params.Set("block", "")
	if status, _ := call(http.MethodGet, params, nil); status != http.StatusBadRequest {
		t.Fatalf("empty block status=%d", status)
	}
	params.Set("block", match[1])

	payload := func(value, revision string) []byte {
		t.Helper()
		body, err := json.Marshal(map[string]string{"text": value, "revision": revision})
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	const edit = "校正 **错字**。📚\n新增第二行。"
	status, saved := call(http.MethodPut, params, payload(edit, source.Revision))
	if status != http.StatusOK || !saved.Changed || saved.Revision == source.Revision || saved.Block == "" || !saved.Unique {
		t.Fatalf("save status=%d body=%+v", status, saved)
	}
	want := strings.Replace(original, *source.Text, strings.ReplaceAll(edit, "\n", "\r\n"), 1)
	if actual, err := os.ReadFile(file); err != nil || string(actual) != want {
		t.Fatalf("saved %q, want %q: %v", actual, want, err)
	}
	if status, stale := call(http.MethodGet, params, nil); status != http.StatusConflict || stale.Text != nil {
		t.Fatalf("stale read status=%d body=%+v", status, stale)
	}
	if status, stale := call(http.MethodPut, params, payload(edit, saved.Revision)); status != http.StatusConflict || stale.Text != nil {
		t.Fatalf("stale block save status=%d body=%+v", status, stale)
	}
	params.Set("block", saved.Block)
	if status, unchanged := call(http.MethodPut, params, payload(edit, saved.Revision)); status != http.StatusOK ||
		unchanged.Changed || unchanged.Revision != saved.Revision || unchanged.Block != saved.Block ||
		unchanged.PreviewRevision != saved.PreviewRevision || !unchanged.Unique {
		t.Fatalf("no-op status=%d body=%+v", status, unchanged)
	}
	for _, next := range []string{strings.Repeat("字", 8193), "", "## 发布", "重新写入。🚀\n再写一行。"} {
		block, rev := saved.Block, saved.Revision
		status, saved = call(http.MethodPut, params, payload(next, rev))
		if status != http.StatusOK || !saved.Changed || saved.Block == "" || saved.Block == block || saved.Revision == rev {
			t.Fatalf("continuation save status=%d body=%+v", status, saved)
		}
		if saved.Unique != (next != "" && next != "## 发布") {
			t.Fatalf("unexpected uniqueness after saving %d bytes: %v", len(next), saved.Unique)
		}
		want := strings.Replace(original, *source.Text, strings.ReplaceAll(next, "\n", "\r\n"), 1)
		if actual, err := os.ReadFile(file); err != nil || string(actual) != want {
			t.Fatalf("continuation save did not replace just the original block, read error = %v", err)
		}
		if normalized := strings.ReplaceAll(strings.TrimPrefix(want, "\ufeff"), "\r\n", "\n"); saved.PreviewRevision != revision([]byte(normalized)) {
			t.Fatalf("preview revision %q does not match the normalized source", saved.PreviewRevision)
		}
		if status, _ := call(http.MethodPut, params, payload(next, saved.Revision)); status != http.StatusConflict {
			t.Fatalf("stale continuation status=%d", status)
		}
		params.Set("block", saved.Block)
		if status, reread := call(http.MethodGet, params, nil); status != http.StatusOK || reread.Text == nil || reread.Unique != saved.Unique ||
			*reread.Text != strings.ReplaceAll(next, "\n", "\r\n") {
			t.Fatalf("continuation read status=%d text present=%t", status, reread.Text != nil)
		}
	}
}

func TestSourceEditorRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "chapter.md")); err != nil {
		t.Skipf("symlink not available: %v", err)
	}
	editor := new(SourceEditor)
	editor.SetPages(dir, map[string]string{"chapter.html": "chapter.md"})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://localhost:9000"+editorPath+"?page=chapter.html", nil)
	req.RemoteAddr = "127.0.0.1:9123"
	req.Header.Set("X-Mdpress-Editor", "1")
	w := httptest.NewRecorder()
	editor.serveSource(w, req)
	if w.Code != 422 || strings.Contains(w.Body.String(), "private") {
		t.Fatalf("status=%d, body=%q", w.Code, w.Body.String())
	}
}

// Editing mode is injected into local responses. Generated reading sites
// and ordinary preview requests never carry the editor or its capability.
func TestSourceEditorOnlyMarksEditablePreviewChapters(t *testing.T) {
	const chapter = `<html><body><span hidden data-reader-chapter="intro.html"></span></body></html>`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "intro.html"), []byte(chapter), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "glossary.html"), []byte(strings.ReplaceAll(chapter, "intro.html", "glossary.html")), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := NewServer("127.0.0.1", 9000, dir, dir, nil)
	request := func(path string) string {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:9000"+path, nil)
		req.RemoteAddr = "127.0.0.1:9123"
		srv.injectLiveReload(http.FileServer(http.Dir(dir))).ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("unexpected preview status %d for %s", w.Code, path)
		}
		return w.Body.String()
	}
	if body := request("/intro.html"); strings.Contains(body, editorAssets()) || strings.Contains(body, "data-mdpress-editable") {
		t.Fatal("ordinary preview received authoring controls")
	}
	srv.Editor = new(SourceEditor)
	srv.Editor.SetPages(dir, map[string]string{"intro.html": "source.markdown", "glossary.html": "data.json"})
	if body := request("/intro.html"); !strings.Contains(body, editorAssets()) || !strings.Contains(body, "data-mdpress-editable") {
		t.Fatal("editing preview did not receive authoring controls")
	}
	if body := request("/glossary.html"); strings.Contains(body, "data-mdpress-editable") {
		t.Fatal("generated glossary received editing capability")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "intro.html")); err != nil || string(data) != chapter {
		t.Fatalf("site output was modified: %q, %v", data, err)
	}
}

func TestSourceEditorRetitlesFromTheEditablePreviewOnly(t *testing.T) {
	type call struct{ file, from, title string }
	var calls []call
	editor := new(SourceEditor)
	editor.SetPages(t.TempDir(), map[string]string{"spec/decisions.html": "spec/decisions.md"})
	editable := true
	editor.TitleEditable = func() bool { return editable }
	page := `<span hidden data-reader-chapter="spec/decisions.html"></span>`
	if marked, _ := editor.markPage(page); strings.Contains(marked, "data-mdpress-title-editable") {
		t.Fatal("a page offers title editing without a Retitle handler")
	}
	editor.Retitle = func(file, from, title string) error {
		calls = append(calls, call{file, from, title})
		if title == "stale" {
			return ErrTitleChanged
		}
		if title == "yaml" {
			return fmt.Errorf("%w: change this title in book.yaml", ErrTitleUnsupported)
		}
		return nil
	}
	if marked, _ := editor.markPage(page); !strings.Contains(marked, "data-mdpress-title-editable") {
		t.Fatal("an editable page does not offer title editing")
	}
	editable = false
	if marked, _ := editor.markPage(page); strings.Contains(marked, "data-mdpress-title-editable") {
		t.Fatal("a chapter list that cannot be retitled still offers title editing")
	}
	mux := http.NewServeMux()
	editor.register(mux)
	put := func(body string, header bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, "http://127.0.0.1:9000"+editorPath+".title", strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:9123"
		req.Header.Set("Origin", "http://127.0.0.1:9000")
		req.Header.Set("Content-Type", "application/json")
		if header {
			req.Header.Set("X-Mdpress-Editor", "1")
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	if res := put(`{"page":"spec/decisions.html","from":"Old","title":"New"}`, false); res.Code != http.StatusForbidden {
		t.Fatalf("request without editor header: %d", res.Code)
	}
	if res := put(`{"page":"other.html","from":"Old","title":"New"}`, true); res.Code != http.StatusNotFound {
		t.Fatalf("page without a source: %d", res.Code)
	}
	if res := put(`{"page":"spec/decisions.html","from":"Old","title":"New","extra":1}`, true); res.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", res.Code)
	}
	res := put(`{"page":"spec/decisions.html","from":"Old","title":"New"}`, true)
	var saved sourceResponse
	if res.Code != http.StatusOK || json.Unmarshal(res.Body.Bytes(), &saved) != nil || !saved.Changed {
		t.Fatalf("retitle: %d %s", res.Code, res.Body)
	}
	if len(calls) != 1 || calls[0] != (call{"spec/decisions.md", "Old", "New"}) {
		t.Fatalf("calls = %+v", calls)
	}
	if res := put(`{"page":"spec/decisions.html","from":"Old","title":"stale"}`, true); res.Code != http.StatusConflict {
		t.Fatalf("stale title: %d", res.Code)
	}
	res = put(`{"page":"spec/decisions.html","from":"Old","title":"yaml"}`, true)
	if res.Code != http.StatusUnprocessableEntity || !strings.Contains(res.Body.String(), `"change this title in book.yaml"`) {
		t.Fatalf("unsupported title: %d %s", res.Code, res.Body)
	}
}

// The editor's files are linked by addresses that name their content, so a
// browser keeps them instead of fetching a megabyte of passage editor on
// every chapter; the scripts are deferred so they do not hold up the page.
func TestSourceEditorFilesAreCachedByContent(t *testing.T) {
	mux := http.NewServeMux()
	new(SourceEditor).register(mux)
	get := func(path, etag string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:9000"+path, nil)
		req.RemoteAddr = "127.0.0.1:9123"
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}
	assets := editorAssets()
	passage := editorFileURL(".passage.js")
	if !strings.Contains(assets, `<script defer src="`+passage+`">`) || !strings.Contains(assets, `<script defer src="`+editorFileURL(".js")+`">`) ||
		!strings.Contains(passage, "?v=") {
		t.Fatalf("editor markup should load content-addressed, deferred scripts: %s", assets)
	}
	res := get(passage, "")
	if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != maxEditorAssetAge || res.Body.Len() < 1000 {
		t.Fatalf("versioned passage editor: %d %q (%d bytes)", res.Code, res.Header().Get("Cache-Control"), res.Body.Len())
	}
	etag := res.Header().Get("ETag")
	if res := get(editorPath+".mermaid.js", ""); res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("unversioned editor file should be revalidated: %d %q", res.Code, res.Header().Get("Cache-Control"))
	}
	if res := get(editorPath+".passage.js", etag); res.Code != http.StatusNotModified || res.Body.Len() != 0 {
		t.Fatalf("revalidation of an unchanged file: %d (%d bytes)", res.Code, res.Body.Len())
	}
}
