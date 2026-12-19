package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipResponsesCompressesTextOnly(t *testing.T) {
	text := strings.Repeat("<p>mdpress preview</p>\n", 200)
	handler := gzipResponses(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("ETag", `"abc"`)
		case "/data.json":
			w.Header().Set("Content-Type", "application/json")
		case "/image.png":
			w.Header().Set("Content-Type", "image/png")
		}
		_, _ = io.WriteString(w, text)
	}))
	get := func(path string, header http.Header) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header = header
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	accept := http.Header{"Accept-Encoding": {"gzip, deflate, br"}}

	for _, path := range []string{"/page.html", "/data.json"} {
		res := get(path, accept)
		if res.Header().Get("Content-Encoding") != "gzip" || !strings.Contains(res.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("%s: headers %v", path, res.Header())
		}
		zr, err := gzip.NewReader(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(zr)
		if err != nil || string(body) != text {
			t.Fatalf("%s: decompressed body differs (%v)", path, err)
		}
	}
	if etag := get("/page.html", accept).Header().Get("ETag"); etag != `W/"abc"` {
		t.Errorf("a compressed body keeps a strong ETag: %q", etag)
	}
	if res := get("/image.png", accept); res.Header().Get("Content-Encoding") != "" || res.Body.String() != text {
		t.Error("an image was compressed")
	}
	if res := get("/page.html", http.Header{}); res.Header().Get("Content-Encoding") != "" || res.Body.String() != text {
		t.Error("compressed for a client that did not ask for gzip")
	}
	if res := get("/page.html", http.Header{"Accept-Encoding": {"gzip;q=0"}}); res.Header().Get("Content-Encoding") != "" {
		t.Error("compressed for a client that refused gzip")
	}
	upgrade := http.Header{"Accept-Encoding": {"gzip"}, "Upgrade": {"websocket"}, "Connection": {"Upgrade"}}
	if res := get("/page.html", upgrade); res.Header().Get("Content-Encoding") != "" {
		t.Error("a WebSocket upgrade went through the compressor")
	}
	if res := get("/page.html", http.Header{"Accept-Encoding": {"gzip"}, "Range": {"bytes=0-10"}}); res.Header().Get("Content-Encoding") != "" {
		t.Error("a range request was compressed")
	}
}
