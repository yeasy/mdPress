package utils

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func fastImageRetries(t *testing.T) {
	t.Helper()
	old := imageRetryBaseDelay
	imageRetryBaseDelay = time.Millisecond
	t.Cleanup(func() { imageRetryBaseDelay = old })
}

// statusSequenceServer answers with the given statuses in order, then 200.
func statusSequenceServer(t *testing.T, header http.Header, statuses ...int) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(hits.Add(1))
		if n <= len(statuses) {
			for k, v := range header {
				w.Header()[k] = v
			}
			w.WriteHeader(statuses[n-1])
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nok"))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestDownloadImageRetryPolicy(t *testing.T) {
	disableSSRF(t)
	fastImageRetries(t)
	tests := []struct {
		name     string
		statuses []int
		header   http.Header
		wantErr  bool
		wantHits int32
	}{
		{"404 is permanent", []int{404}, nil, true, 1},
		{"403 is permanent", []int{403}, nil, true, 1},
		{"500 then success", []int{500}, nil, false, 2},
		{"502 503 then success", []int{502, 503}, nil, false, 3},
		{"persistent 500 gives up after max attempts", []int{500, 500, 500, 500}, nil, true, imageDownloadMaxAttempts},
		{"429 with short Retry-After is honored", []int{429}, http.Header{"Retry-After": {"0"}}, false, 2},
		{"429 with Retry-After beyond cap fails fast", []int{429}, http.Header{"Retry-After": {"3600"}}, true, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, hits := statusSequenceServer(t, tt.header, tt.statuses...)
			_, err := DownloadImageContext(context.Background(), srv.URL+"/a.png", t.TempDir())
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got := hits.Load(); got != tt.wantHits {
				t.Errorf("server hit %d times, want %d", got, tt.wantHits)
			}
		})
	}
}

// An SSRF refusal used to be retried after a one-second sleep.
func TestDownloadImageSSRFBlockIsNotRetried(t *testing.T) {
	EnableSSRFCheck()
	start := time.Now()
	_, err := DownloadImage("http://127.0.0.1:1/x.png", t.TempDir())
	if !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected ErrSSRFBlocked, got %v", err)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("SSRF refusal took %v; it should fail immediately", d)
	}
}

// Ctrl+C must stop a hanging download instead of waiting out the 30s client
// timeout (twice, with the old unconditional retry).
func TestDownloadImageContextCancel(t *testing.T) {
	disableSSRF(t)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	start := time.Now()
	_, err := DownloadImageContext(ctx, srv.URL+"/slow.png", t.TempDir())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("cancel took %v to take effect", d)
	}
}

func TestProcessImagesWithOptionsHonorsContext(t *testing.T) {
	disableSSRF(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	html := fmt.Sprintf(`<img src="%s/a.png"><img src="%s/b.png">`, srv.URL, srv.URL)
	out, err := ProcessImagesWithOptions(html, t.TempDir(), ImageProcessingOptions{
		EmbedRemoteAsBase64: true,
		CacheDir:            t.TempDir(),
		Context:             ctx,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out != html {
		t.Errorf("canceled processing should leave remote images untouched")
	}
	if hits.Load() != 0 {
		t.Errorf("no download should start after cancellation, got %d", hits.Load())
	}
}

func TestIsTransientDownloadError(t *testing.T) {
	timeoutErr := &net.OpError{Op: "dial", Err: &timeoutError{}}
	tests := []struct {
		err  error
		want bool
	}{
		{fmt.Errorf("x: %w", ErrSSRFBlocked), false},
		{context.Canceled, false},
		{context.DeadlineExceeded, true},
		{timeoutErr, true},
		{&net.OpError{Op: "read", Err: syscall.ECONNRESET}, true},
		{&net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, false},
		{io.ErrUnexpectedEOF, true},
		{&net.DNSError{Err: "no such host", IsNotFound: true}, false},
		{&net.DNSError{Err: "server misbehaving", IsTemporary: true}, true},
		{errors.New("x509: certificate signed by unknown authority"), false},
	}
	for _, tt := range tests {
		if got := isTransientDownloadError(tt.err); got != tt.want {
			t.Errorf("isTransientDownloadError(%v) = %v, want %v", tt.err, got, tt.want)
		}
	}
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		in     string
		want   time.Duration
		wantOK bool
	}{
		{"", 0, false},
		{"5", 5 * time.Second, true},
		{"-1", 0, false},
		{"soon", 0, false},
		{now.Add(3 * time.Second).Format(http.TimeFormat), 3 * time.Second, true},
		{now.Add(-time.Hour).Format(http.TimeFormat), 0, true},
	}
	for _, tt := range tests {
		got, ok := parseRetryAfter(tt.in, now)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("parseRetryAfter(%q) = %v,%v want %v,%v", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestRetryableStatus503WithoutRetryAfter(t *testing.T) {
	retry, delay := retryableStatus(&http.Response{StatusCode: 503, Header: http.Header{}}, time.Now())
	if !retry || delay != 0 {
		t.Errorf("503 without Retry-After should retry with backoff, got %v %v", retry, delay)
	}
}

func TestSleepContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Errorf("expected cancel, got %v", err)
	}
	if err := sleepContext(context.Background(), 0); err != nil {
		t.Errorf("zero sleep: %v", err)
	}
}

func TestDownloadImageExtensionFromContentTypeIsCached(t *testing.T) {
	disableSSRF(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	first, err := DownloadImage(srv.URL+"/badge", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(first, ".svg") {
		t.Errorf("expected .svg from Content-Type, got %s", first)
	}
	second, err := DownloadImage(srv.URL+"/badge", dir)
	if err != nil || second != first {
		t.Fatalf("second download = %q, %v; want cached %q", second, err, first)
	}
	if hits.Load() != 1 {
		t.Errorf("expected 1 request, got %d", hits.Load())
	}
}

func TestSaveImageBodyErrors(t *testing.T) {
	t.Run("missing directory", func(t *testing.T) {
		_, err := saveImageBody(strings.NewReader("x"), filepath.Join(t.TempDir(), "missing", "a.png"), "u")
		if err == nil || !strings.Contains(err.Error(), "failed to create file") {
			t.Fatalf("expected create error, got %v", err)
		}
	})
	t.Run("read error", func(t *testing.T) {
		dir := t.TempDir()
		_, err := saveImageBody(io.MultiReader(strings.NewReader("x"), errReader{}), filepath.Join(dir, "a.png"), "u")
		if err == nil || !strings.Contains(err.Error(), "failed to save image") {
			t.Fatalf("expected save error, got %v", err)
		}
		entries, _ := os.ReadDir(dir)
		if len(entries) != 0 {
			t.Errorf("temp file left behind: %v", entries)
		}
	})
	t.Run("rename onto directory falls back to error", func(t *testing.T) {
		dir := t.TempDir()
		dest := filepath.Join(dir, "a.png")
		if err := os.MkdirAll(filepath.Join(dest, "child"), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := saveImageBody(strings.NewReader("x"), dest, "u")
		if err == nil || !strings.Contains(err.Error(), "failed to move") {
			t.Fatalf("expected rename error, got %v", err)
		}
	})
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("boom") }
