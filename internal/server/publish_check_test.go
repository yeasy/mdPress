package server

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localPublishRequest(ctx context.Context, method, path string) *http.Request {
	r := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:9000"+path, nil)
	r.RemoteAddr = "127.0.0.1:9123"
	r.Header.Set("X-Mdpress-Publish-Check", "1")
	return r
}

func TestPublishCheckRoutes(t *testing.T) {
	s := NewServer("127.0.0.1", 9000, "", "", discardLogger())
	calls := 0
	s.PublishCheck = func(context.Context) (PublishReview, error) {
		calls++
		return PublishReview{}, nil
	}
	mux := http.NewServeMux()
	s.registerPublishCheck(mux)
	for _, tt := range []struct {
		name   string
		method string
		change func(*http.Request)
		want   int
	}{
		{name: "local", method: http.MethodGet, want: http.StatusOK},
		{name: "no check header", method: http.MethodGet, change: func(r *http.Request) {
			r.Header.Del("X-Mdpress-Publish-Check")
		}, want: http.StatusForbidden},
		{name: "non-loopback peer", method: http.MethodGet, change: func(r *http.Request) {
			r.RemoteAddr = "192.0.2.10:9123"
		}, want: http.StatusForbidden},
		{name: "non-loopback host", method: http.MethodGet, change: func(r *http.Request) {
			r.Host = "preview.example.com"
		}, want: http.StatusForbidden},
		{name: "forwarded", method: http.MethodGet, change: func(r *http.Request) {
			r.Header.Set("X-Forwarded-For", "192.0.2.10")
		}, want: http.StatusForbidden},
		{name: "cross-origin", method: http.MethodGet, change: func(r *http.Request) {
			r.Header.Set("Origin", "http://127.0.0.1:9123")
		}, want: http.StatusForbidden},
		{name: "cross-site", method: http.MethodGet, change: func(r *http.Request) {
			r.Header.Set("Sec-Fetch-Site", "cross-site")
		}, want: http.StatusForbidden},
		{name: "write", method: http.MethodPut, want: http.StatusMethodNotAllowed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := localPublishRequest(t.Context(), tt.method, publishCheckPath)
			if tt.change != nil {
				tt.change(req)
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, req)
			if w.Code != tt.want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status %d, headers %v, response %q", w.Code, w.Header(), w.Body.String())
			}
			if tt.want == http.StatusOK && strings.TrimSpace(w.Body.String()) != `{"issues":[]}` {
				t.Fatalf("empty findings should be a JSON list, got %q", w.Body.String())
			}
		})
	}
	if calls != 1 {
		t.Fatalf("called publish check %d times, want 1", calls)
	}

	s.PublishCheck = func(context.Context) (PublishReview, error) {
		return PublishReview{}, errors.New("could not load book.yaml")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localPublishRequest(t.Context(), http.MethodGet, publishCheckPath))
	if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != `{"error":"could not load book.yaml"}` {
		t.Fatalf("failed check status %d, response %q", w.Code, w.Body.String())
	}

	for _, suffix := range []string{".js", ".css"} {
		req := localPublishRequest(t.Context(), http.MethodGet, publishCheckPath+suffix)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Body.Len() == 0 || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
			t.Fatalf("local %s request status %d, headers %v", suffix, w.Code, w.Header())
		}
		req.Header.Set("Forwarded", "for=192.0.2.10")
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("forwarded %s request status %d", suffix, w.Code)
		}
	}
}

func TestPublishCheckRejectsConcurrentRequests(t *testing.T) {
	s := NewServer("127.0.0.1", 9000, "", "", discardLogger())
	started := make(chan struct{}, 2)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.PublishCheck = func(ctx context.Context) (PublishReview, error) {
		started <- struct{}{}
		<-ctx.Done()
		return PublishReview{}, ctx.Err()
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.servePublishCheck(httptest.NewRecorder(), localPublishRequest(ctx, http.MethodGet, publishCheckPath))
	}()
	<-started

	w := httptest.NewRecorder()
	second, cancelSecond := context.WithCancel(t.Context())
	cancelSecond()
	s.servePublishCheck(w, localPublishRequest(second, http.MethodGet, publishCheckPath))
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("concurrent check status %d, response %q", w.Code, w.Body.String())
	}
	cancel()
	<-done
}

func TestPublishCheckOnlyInjectedIntoLocalPreviewPages(t *testing.T) {
	const chapter = `<html><body><span hidden data-reader-chapter="intro.html"></span></body></html>`
	const standalone = `<html><body>Standalone copy</body></html>`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(chapter), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "standalone.html"), []byte(standalone), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewServer("127.0.0.1", 9000, dir, dir, discardLogger())
	renderPreview := s.injectLiveReload(http.FileServer(http.Dir(dir)))
	hasAssets := func(path, peer string) bool {
		t.Helper()
		r := localPublishRequest(t.Context(), http.MethodGet, path)
		r.RemoteAddr = peer
		w := httptest.NewRecorder()
		renderPreview.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("preview status %d for %s", w.Code, path)
		}
		return strings.Contains(w.Body.String(), publishCheckAssets)
	}
	if hasAssets("/", "127.0.0.1:9123") {
		t.Fatal("disabled preview contains publish check assets")
	}
	s.PublishCheck = func(context.Context) (PublishReview, error) { return PublishReview{}, nil }
	if !hasAssets("/", "127.0.0.1:9123") {
		t.Fatal("local preview is missing publish check assets")
	}
	if hasAssets("/", "192.0.2.10:9123") || hasAssets("/standalone.html", "127.0.0.1:9123") {
		t.Fatal("network preview or standalone export contains publish check assets")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "index.html")); err != nil || string(data) != chapter {
		t.Fatalf("site output was modified: %q, %v", data, err)
	}
}

func TestPublishFixRoute(t *testing.T) {
	s := NewServer("127.0.0.1", 9000, "", "", discardLogger())
	s.PublishCheck = func(context.Context) (PublishReview, error) {
		return PublishReview{Issues: []PublishIssue{{Severity: "warning", Message: "m", Fixes: []PublishFix{{ID: "f1", File: "a.md", Line: 1, From: "x", To: "y"}}}}}, nil
	}
	var applied []string
	s.ApplyPublishFix = func(_ context.Context, id, value string) error {
		applied = append(applied, id+"="+value)
		switch id {
		case "stale":
			return ErrPublishFixStale
		case "value":
			return ErrPublishFixValue
		}
		return nil
	}

	// A preview that is not editable neither offers nor applies fixes.
	mux := http.NewServeMux()
	s.registerPublishCheck(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, localPublishRequest(t.Context(), http.MethodGet, publishCheckPath))
	if strings.Contains(w.Body.String(), `"fixes"`) {
		t.Fatalf("read-only preview offered fixes: %s", w.Body.String())
	}
	post := func(mux *http.ServeMux, body string, change func(*http.Request)) *httptest.ResponseRecorder {
		req := localPublishRequest(t.Context(), http.MethodPost, publishFixPath)
		req.Body = io.NopCloser(strings.NewReader(body))
		req.Header.Set("Origin", "http://127.0.0.1:9000")
		req.Header.Set("Content-Type", "application/json")
		if change != nil {
			change(req)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	if w := post(mux, `{"id":"f1"}`, nil); w.Code == http.StatusNoContent {
		t.Fatal("read-only preview applied a fix")
	}

	s.Editor = &SourceEditor{}
	mux = http.NewServeMux()
	s.registerPublishCheck(mux)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, localPublishRequest(t.Context(), http.MethodGet, publishCheckPath))
	if !strings.Contains(w.Body.String(), `"fixes":[{"id":"f1"`) {
		t.Fatalf("editable preview hid fixes: %s", w.Body.String())
	}
	for _, tt := range []struct {
		name   string
		body   string
		change func(*http.Request)
		want   int
	}{
		{name: "applied", body: `{"id":"f1","value":""}`, want: http.StatusNoContent},
		{name: "stale", body: `{"id":"stale"}`, want: http.StatusConflict},
		{name: "bad value", body: `{"id":"value","value":"x"}`, want: http.StatusUnprocessableEntity},
		{name: "no id", body: `{}`, want: http.StatusBadRequest},
		{name: "extra field", body: `{"id":"f1","file":"/etc/passwd"}`, want: http.StatusBadRequest},
		{name: "cross-origin", body: `{"id":"f1"}`, change: func(r *http.Request) {
			r.Header.Set("Origin", "http://127.0.0.1:9123")
		}, want: http.StatusForbidden},
		{name: "form post", body: `{"id":"f1"}`, change: func(r *http.Request) {
			r.Header.Set("Content-Type", "text/plain")
		}, want: http.StatusUnsupportedMediaType},
		{name: "no check header", body: `{"id":"f1"}`, change: func(r *http.Request) {
			r.Header.Del("X-Mdpress-Publish-Check")
		}, want: http.StatusForbidden},
		{name: "non-loopback peer", body: `{"id":"f1"}`, change: func(r *http.Request) {
			r.RemoteAddr = "192.0.2.10:9123"
		}, want: http.StatusForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if w := post(mux, tt.body, tt.change); w.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", w.Code, tt.want, w.Body.String())
			}
		})
	}
	if got := strings.Join(applied, " "); got != "f1= stale= value=x" {
		t.Fatalf("applied %q", got)
	}
}

func TestPublishDownloadRequiresCurrentLocalReview(t *testing.T) {
	s := NewServer("127.0.0.1", 9000, "", "", discardLogger())
	renders := 0
	revision := "latest"
	changeWhileRendering := false
	s.PublishCheck = func(context.Context) (PublishReview, error) {
		return PublishReview{HTML: &HTMLDownload{
			Name: "Book.html", Revision: revision, Command: "mdpress build --format html",
			Render: func() ([]byte, error) {
				renders++
				if changeWhileRendering {
					revision = "different"
				}
				return []byte("<html>chapter</html>"), nil
			},
		}}, nil
	}
	mux := http.NewServeMux()
	s.registerPublishCheck(mux)
	post := func(body string, change func(*http.Request)) *httptest.ResponseRecorder {
		r := localPublishRequest(t.Context(), http.MethodPost, publishDownloadPath)
		r.Body = io.NopCloser(strings.NewReader(body))
		r.Header.Set("Origin", "http://"+r.Host)
		r.Header.Set("Content-Type", "application/json")
		if change != nil {
			change(r)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	check := func() string {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, localPublishRequest(t.Context(), http.MethodGet, publishCheckPath))
		return w.Body.String()
	}
	const current = `{"revision":"latest"}`
	if strings.Contains(check(), "mdpress build") || post(current, nil).Code != http.StatusNotFound {
		t.Fatal("a read-only preview offered a download")
	}
	s.Editor = &SourceEditor{}
	mux = http.NewServeMux()
	s.registerPublishCheck(mux)
	if !strings.Contains(check(), "mdpress build") {
		t.Fatal("the active project's build command was missing")
	}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Header.Del("Origin") },
		func(r *http.Request) { r.Header.Del("X-Mdpress-Publish-Check") },
		func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		func(r *http.Request) { r.Header.Set("Forwarded", "for=192.0.2.1") },
		func(r *http.Request) { r.RemoteAddr = "192.0.2.1:9123" },
	} {
		if w := post(current, change); w.Code != http.StatusForbidden {
			t.Fatalf("expected local edit checks to apply, got %d: %s", w.Code, w.Body.String())
		}
	}
	if w := post(`{"revision":"latest","output":"other.html"}`, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected destination accepted: %d", w.Code)
	}
	if w := post(`{"revision":"earlier"}`, nil); w.Code != http.StatusConflict {
		t.Fatalf("stale plan returned %d", w.Code)
	}
	w := post(current, nil)
	if renders != 1 || w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Disposition"), "Book.html") ||
		w.Header().Get("Cache-Control") != "no-store" || w.Body.String() != "<html>chapter</html>" {
		t.Fatalf("renders: %d, response %d: %v %s", renders, w.Code, w.Header(), w.Body.String())
	}
	changeWhileRendering = true
	w = post(current, nil)
	if renders != 2 || w.Code != http.StatusConflict || w.Header().Get("Content-Disposition") != "" || strings.Contains(w.Body.String(), "<html>") {
		t.Fatalf("sent an unreviewed copy: %d %v %s", w.Code, w.Header(), w.Body.String())
	}
}
