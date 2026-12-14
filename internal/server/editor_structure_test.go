package server

import (
	"bytes"
	"context"
	"encoding/json"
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

func editorParagraphMarkers(t *testing.T, src string) []string {
	t.Helper()
	parser := markdown.NewParser(markdown.WithReaderEditRanges())
	rendered, _, err := parser.Parse(editorPreviewSource([]byte(src)))
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile(`<p data-mdpress-inline="([^"]+)">`).FindAllStringSubmatch(rendered, -1)
	markers := make([]string, 0, len(blocks))
	for _, block := range blocks {
		markers = append(markers, block[1])
	}
	return markers
}

func sourceEditorFixture(t *testing.T, original string) (string, func(string, string, string, *editorStructure) (int, sourceResponse)) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "chapter.md")
	if err := os.WriteFile(file, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	editor := new(SourceEditor)
	editor.SetPages(dir, map[string]string{"chapter.html": "chapter.md"})
	return file, func(block, rev, text string, structure *editorStructure) (int, sourceResponse) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"revision": rev, "text": text, "structure": structure})
		if err != nil {
			t.Fatal(err)
		}
		params := url.Values{"page": {"chapter.html"}, "block": {block}}
		req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, "http://127.0.0.1:9000"+editorPath+"?"+params.Encode(), bytes.NewReader(body))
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
}

func TestSourceEditorJoinsParagraphsAfterAutosave(t *testing.T) {
	const prefix = "\ufeff# 章节 🦉\r\n\r\n"
	const suffix = "\r\n\r\n下面照旧。\r\n"
	const original = prefix + "前段🚀\r\n \t\r\n后段🌿" + suffix
	markers := editorParagraphMarkers(t, original)
	if len(markers) != 3 {
		t.Fatalf("paragraph markers: %v", markers)
	}
	for _, tc := range []struct {
		kind             string
		active, neighbor int
		text, joined     string
		caret            int
	}{
		{"previous", 1, 0, "后段已改🧪", "前段🚀后段已改🧪", 4},
		{"next", 0, 1, "前段已改🧪", "前段已改🧪后段🌿", 6},
		{"next", 0, 1, "", "后段🌿", 0},
	} {
		t.Run(tc.kind+"/"+tc.text, func(t *testing.T) {
			file, put := sourceEditorFixture(t, original)
			anchor := markers[tc.active]
			status, autosaved := put(anchor, revision([]byte(original)), "已经改过几次了 🐈", nil)
			if status != http.StatusOK || !autosaved.Changed || !strings.HasPrefix(autosaved.Block, "raw:") {
				t.Fatalf("autosave status=%d body=%+v", status, autosaved)
			}
			structure := &editorStructure{Kind: tc.kind, Anchor: anchor, Neighbor: markers[tc.neighbor]}
			status, joined := put(autosaved.Block, autosaved.Revision, tc.text, structure)
			if status != http.StatusOK || !joined.Changed || joined.Caret == nil || *joined.Caret != tc.caret ||
				joined.Text == nil || *joined.Text != tc.joined || !strings.HasPrefix(joined.Block, "raw:") {
				t.Fatalf("join status=%d body=%+v", status, joined)
			}
			want := prefix + tc.joined + suffix
			if actual, err := os.ReadFile(file); err != nil || string(actual) != want {
				t.Fatalf("joined source %q, want %q: %v", actual, want, err)
			}
			rendered := editorParagraphMarkers(t, want)
			if len(rendered) != 2 || joined.Anchor != rendered[0] || !strings.HasPrefix(joined.Anchor, joined.PreviewRevision+":") {
				t.Fatalf("join marker %q does not match rendered paragraphs %v", joined.Anchor, rendered)
			}
		})
	}
}

func TestSourceEditorRemovesEmptyParagraph(t *testing.T) {
	for _, tc := range []struct {
		name, original, want string
		active               int
	}{
		{"between paragraphs", "\ufeff前言\r\n\r\n空段\r\n \t\r\n  后记\r\n", "\ufeff前言\r\n\r\n  后记\r\n", 1},
		{"at start", "\ufeff空段\r\n\r\n后记\r\n", "\ufeff后记\r\n", 0},
		{"at end", "\ufeff前言 \t\r\n\r\n空段\r\n", "\ufeff前言 \t\r\n", 1},
		{"at end without terminal newline", "前言\n\n空段", "前言", 1},
		// A block right under its neighbor keeps the blank line after it.
		{"on the line after a heading", "# 标题\r\n空段\r\n\r\n后记\r\n", "# 标题\r\n\r\n后记\r\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file, put := sourceEditorFixture(t, tc.original)
			anchor := editorParagraphMarkers(t, tc.original)[tc.active]
			req := &editorStructure{Kind: "remove", Anchor: anchor}
			status, empty := put(anchor, revision([]byte(tc.original)), "", nil)
			if status != http.StatusOK || !empty.Changed {
				t.Fatalf("autosave status=%d body=%+v", status, empty)
			}
			status, removed := put(empty.Block, empty.Revision, " \t", req)
			if status != http.StatusOK || !removed.Changed || removed.Caret != nil || removed.Anchor != "" {
				t.Fatalf("remove status=%d body=%+v", status, removed)
			}
			if actual, err := os.ReadFile(file); err != nil || string(actual) != tc.want {
				t.Fatalf("removed source %q, want %q: %v", actual, tc.want, err)
			}
		})
	}
}

func TestSourceEditorStructuralWriteChecksRevisionAndAdjacency(t *testing.T) {
	const original = "First.\n\nMiddle.\n\nLast.\n"
	file, put := sourceEditorFixture(t, original)
	markers := editorParagraphMarkers(t, original)
	structure := &editorStructure{Kind: "next", Anchor: markers[0], Neighbor: markers[2]}
	if status, _ := put(markers[0], revision([]byte(original)), "First.", structure); status != http.StatusBadRequest {
		t.Fatalf("join across another paragraph status=%d", status)
	}
	if actual, err := os.ReadFile(file); err != nil || string(actual) != original {
		t.Fatalf("invalid join mutated source to %q: %v", actual, err)
	}
	structure.Neighbor = markers[1]
	const external = original + "\nExternal edit.\n"
	if err := os.WriteFile(file, []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, _ := put(markers[0], revision([]byte(original)), "First.", structure); status != http.StatusConflict {
		t.Fatalf("stale join status=%d", status)
	}
	if actual, err := os.ReadFile(file); err != nil || string(actual) != external {
		t.Fatalf("stale join mutated source to %q: %v", actual, err)
	}
}
