package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestReadingChoicesAreRenewedWhenAPageIsOpened(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html><body></body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := NewServer("127.0.0.1", 9000, dir, dir, nil)
	handler := srv.injectLiveReload(http.FileServer(http.Dir(dir)))
	for _, test := range []struct {
		name, host, mode, cookie string
		renewed                  int
	}{
		{"opened", "127.0.0.1:9000", "navigate", "mdpress-theme=dark; mdpress-text-size=120; other=1", 2},
		{"no choices", "127.0.0.1:9000", "navigate", "", 0},
		{"fetched ahead", "127.0.0.1:9000", "cors", "mdpress-theme=dark", 0},
		{"another device", "192.168.1.5:9000", "navigate", "mdpress-theme=dark", 0},
		{"not a choice", "127.0.0.1:9000", "navigate", "mdpress-theme=DARK!", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/index.html", nil)
			r.Host = test.host
			r.Header.Set("Sec-Fetch-Mode", test.mode)
			if test.cookie != "" {
				r.Header.Set("Cookie", test.cookie)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			cookies := w.Result().Cookies()
			if len(cookies) != test.renewed {
				t.Fatalf("renewed %v, want %d", cookies, test.renewed)
			}
			for _, c := range cookies {
				if c.MaxAge < 300*24*60*60 || c.HttpOnly || c.Path != "/" || c.SameSite != http.SameSiteLaxMode {
					t.Errorf("unexpected cookie %v", c)
				}
			}
		})
	}
}
