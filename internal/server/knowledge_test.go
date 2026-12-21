package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/kb"
)

func TestKnowledgeBrowserSearch(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "papers.md"), []byte("# 文献\n原文 <script>alert(1)</script>"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := kb.Index(t.Context(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	const host = "127.0.0.1:9876"
	const origin = "http://" + host
	handler := knowledgeHandler(report, host)
	for _, tc := range []struct {
		method, path, host, origin, site, text string
		status                                 int
	}{
		{"GET", "/", host, "", "", "", 200},
		{"POST", "/", host, origin, "same-origin", "原文", 200},
		{"POST", "/", host, origin, "same-origin", strings.Repeat("x", 9000), 400},
		{"GET", "/papers.md", host, "", "", "", 404},
		{"PUT", "/", host, "", "", "", 405},
		{"GET", "/", "external.example", "", "", "", 403},
		{"POST", "/", host, "http://external.example", "", "原文", 403},
		{"POST", "/", host, "null", "", "原文", 403},
		{"POST", "/", host, "", "cross-site", "原文", 403},
	} {
		request := httptest.NewRequestWithContext(t.Context(), tc.method, origin+tc.path, strings.NewReader("q="+url.QueryEscape(tc.text)))
		request.Host = tc.host
		request.Header.Set("Origin", tc.origin)
		request.Header.Set("Sec-Fetch-Site", tc.site)
		request.Header.Set("Accept-Language", "zh-CN")
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, request)
		if rec.Code != tc.status {
			t.Fatalf("%s %s origin %q: got %d want %d", tc.method, tc.path, tc.origin, rec.Code, tc.status)
		}
		if rec.Header().Get("Referrer-Policy") != "same-origin" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(rec.Header())
		}
		body := rec.Body.String()
		if tc.status == http.StatusOK && tc.method == http.MethodPost {
			if !strings.Contains(body, "papers.md › 文献") || !strings.Contains(body, "&lt;script&gt;") || strings.Contains(body, "<script>") {
				t.Fatal(body)
			}
		} else if strings.Contains(body, "alert(1)") {
			t.Fatal("unexpected source disclosure")
		}
	}
}
