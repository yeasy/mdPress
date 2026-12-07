package pdf

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yeasy/mdpress/pkg/utils"
)

func TestIsolationPatterns(t *testing.T) {
	got := isolationPatterns("http://127.0.0.1:4321/")
	if len(got) == 0 || got[0].Block || got[0].URLPattern != "http://127.0.0.1:4321/*" {
		t.Fatalf("first pattern must allow the document origin, got %+v", got[0])
	}
	blocked := map[string]bool{}
	for _, p := range got[1:] {
		switch {
		case p.Block:
			blocked[p.URLPattern] = true
		case p.URLPattern != utils.MermaidCDNURL:
			t.Errorf("only the document origin and pinned Mermaid may be allowed, got %+v", p)
		}
	}
	for _, want := range []string{"http://*:*/*", "https://*:*/*", "ws://*:*/*", "wss://*:*/*", "ftp://*:*/*", "file://*/*"} {
		if !blocked[want] {
			t.Errorf("missing block for %s", want)
		}
	}

	for _, p := range isolationPatterns("file:///tmp/book.html") {
		if p.URLPattern == "file://*/*" {
			t.Errorf("a file:// document must keep file access, got %+v", p)
		}
		if !p.Block {
			t.Errorf("a file:// document allows no origin, got %+v", p)
		}
	}
}

// TestWithNetworkIsolation_BlocksOtherOrigins prints a page that points at a
// second local server — standing in for an intranet or metadata endpoint — and
// checks that only the isolated generator keeps Chrome from requesting it.
func TestWithNetworkIsolation_BlocksOtherOrigins(t *testing.T) {
	requireChrome(t)

	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	doc := fmt.Sprintf(`<!DOCTYPE html><html><head></head><body><p>x</p>`+
		`<img src="%[1]s/img.png"><iframe src="%[1]s/frame"></iframe>`+
		`<iframe src="%[2]s/cross-site-frame"></iframe>`+
		`<script>fetch(%[3]q).catch(function(){})</script></body></html>`,
		target.URL, strings.Replace(target.URL, "127.0.0.1", "localhost", 1), target.URL+"/fetch")

	for _, tc := range []struct {
		name     string
		isolate  bool
		wantHits bool
	}{
		{"isolated", true, false},
		{"default", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits.Store(0)
			opts := []GeneratorOption{WithTimeout(30 * time.Second), WithTOCPageCache(false)}
			if tc.isolate {
				opts = append(opts, WithNetworkIsolation())
			}
			out := filepath.Join(t.TempDir(), "out.pdf")
			if err := NewGenerator(opts...).Generate(context.Background(), doc, out); err != nil {
				t.Fatalf("Generate: %v", err)
			}
			if got := hits.Load() > 0; got != tc.wantHits {
				t.Errorf("other-origin requests seen = %v (%d), want %v", got, hits.Load(), tc.wantHits)
			}
		})
	}
}
