package utils

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// disableSSRF disables the SSRF check for tests using local HTTP servers
// and re-enables it on cleanup.
func disableSSRF(t *testing.T) {
	t.Helper()
	DisableSSRFCheck()
	t.Cleanup(EnableSSRFCheck)
}

// TestIsRemoteURL tests remote URL detection
func TestIsRemoteURL(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"https://example.com/img.png", true},
		{"http://example.com/img.png", true},
		{"./local/img.png", false},
		{"/absolute/img.png", false},
		{"img.png", false},
		{"ftp://example.com/img.png", false},
		{"", false},
	}

	for _, tt := range tests {
		got := IsRemoteURL(tt.input)
		if got != tt.want {
			t.Errorf("IsRemoteURL(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

// TestGetImageMIME tests MIME type inference
func TestGetImageMIME(t *testing.T) {
	tests := []struct {
		path string
		want string
	}{
		{"image.png", "image/png"},
		{"photo.jpg", "image/jpeg"},
		{"photo.jpeg", "image/jpeg"},
		{"anim.gif", "image/gif"},
		{"modern.webp", "image/webp"},
		{"vector.svg", "image/svg+xml"},
		{"bitmap.bmp", "image/bmp"},
		{"icon.ico", "image/x-icon"},
		{"UPPER.PNG", "image/png"},
		{"Photo.JPG", "image/jpeg"},
		{"unknown.xyz", "image/png"}, // default
		{"noext", "image/png"},       // no extension
	}

	for _, tt := range tests {
		got := getImageMIME(tt.path)
		if got != tt.want {
			t.Errorf("getImageMIME(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}

// TestImageToBase64 tests image to base64 conversion
func TestImageToBase64(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a fake PNG file (PNG header)
	pngHeader := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	imgPath := filepath.Join(tmpDir, "test.png")
	if err := os.WriteFile(imgPath, pngHeader, 0o644); err != nil {
		t.Fatal(err)
	}

	dataURI, err := ImageToBase64(imgPath)
	if err != nil {
		t.Fatalf("base64 conversion failed: %v", err)
	}

	if !strings.HasPrefix(dataURI, "data:image/png;base64,") {
		t.Errorf("data URI format error: %q", dataURI[:50])
	}
}

// TestImageToBase64JPEG tests JPEG to base64 conversion
func TestImageToBase64JPEG(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "test.jpg")
	if err := os.WriteFile(imgPath, []byte{0xFF, 0xD8, 0xFF}, 0o644); err != nil {
		t.Fatal(err)
	}

	dataURI, err := ImageToBase64(imgPath)
	if err != nil {
		t.Fatalf("base64 conversion failed: %v", err)
	}

	if !strings.HasPrefix(dataURI, "data:image/jpeg;base64,") {
		t.Errorf("JPEG data URI format error: %q", dataURI)
	}
}

func TestImageToBase64SVGWithoutExtension(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "badge")
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"></svg>`)
	if err := os.WriteFile(imgPath, svg, 0o644); err != nil {
		t.Fatal(err)
	}

	dataURI, err := ImageToBase64(imgPath)
	if err != nil {
		t.Fatalf("base64 conversion failed: %v", err)
	}

	if !strings.HasPrefix(dataURI, "data:image/svg+xml;base64,") {
		t.Errorf("SVG MIME detection failed for file without extension: %q", dataURI)
	}
}

// TestImageToBase64NonExistent tests non-existent image
func TestImageToBase64NonExistent(t *testing.T) {
	_, err := ImageToBase64("/nonexistent/image.png")
	if err == nil {
		t.Error("non-existent file should return an error")
	}
}

// TestProcessImagesLocalEmbed tests local image embedding
func TestProcessImagesLocalEmbed(t *testing.T) {
	tmpDir := t.TempDir()

	// Create image file
	imgPath := filepath.Join(tmpDir, "image.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	html := `<img src="image.png">`
	result, err := ProcessImages(html, tmpDir, true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	if !strings.Contains(result, "data:image/png;base64,") {
		t.Error("local image should be embedded as base64")
	}
	if strings.Contains(result, `src="image.png"`) {
		t.Error("original src should be replaced")
	}
}

// TestProcessImagesNoEmbed tests no-embed mode
func TestProcessImagesNoEmbed(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "image.png")
	if err := os.WriteFile(imgPath, []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	html := `<img src="image.png">`
	result, err := ProcessImages(html, tmpDir, false)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	// In no-embed mode, relative paths should be preserved
	if strings.Contains(result, "data:image") {
		t.Error("no-embed mode should not produce data URIs")
	}
}

// TestProcessImagesDataURI tests images with existing data URI
func TestProcessImagesDataURI(t *testing.T) {
	html := `<img src="data:image/png;base64,abc123">`
	result, err := ProcessImages(html, ".", true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	// Existing data URI should remain unchanged
	if result != html {
		t.Error("existing data URI should not be modified")
	}
}

// TestProcessImagesRemoteURL tests remote URL images (no embed)
func TestProcessImagesRemoteURL(t *testing.T) {
	html := `<img src="https://example.com/img.png">`
	result, err := ProcessImages(html, ".", false)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	if result != html {
		t.Error("remote URL should remain unchanged in no-embed mode")
	}
}

// TestProcessImagesNonExistentLocal tests referencing non-existent local images
func TestProcessImagesNonExistentLocal(t *testing.T) {
	html := `<img src="nonexistent.png">`
	result, err := ProcessImages(html, "/tmp", true)
	if err != nil {
		t.Fatalf("ProcessImages should not error on non-existent image: %v", err)
	}

	// Non-existent file should remain unchanged
	if result != html {
		t.Error("non-existent image path should remain unchanged")
	}
}

// TestProcessImagesMultiple tests multiple images
func TestProcessImagesMultiple(t *testing.T) {
	tmpDir := t.TempDir()

	// Create two images
	for _, name := range []string{"a.png", "b.jpg"} {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte{1, 2, 3}, 0o644); err != nil {
			t.Fatalf("write image %s failed: %v", name, err)
		}
	}

	html := `<img src="a.png"><p>text</p><img src="b.jpg">`
	result, err := ProcessImages(html, tmpDir, true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	count := strings.Count(result, "data:image")
	if count != 2 {
		t.Errorf("expected 2 base64 images, got %d", count)
	}
}

// TestProcessImagesWithAttributes tests img tags with attributes
func TestProcessImagesWithAttributes(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "img.png"), []byte{1, 2}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	html := `<img class="photo" src="img.png" alt="test" width="100">`
	result, err := ProcessImages(html, tmpDir, true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	if !strings.Contains(result, "data:image") {
		t.Error("img tags with attributes should also be processed")
	}
}

// TestProcessImagesNoImages tests HTML without images
func TestProcessImagesNoImages(t *testing.T) {
	html := `<p>No images here</p><div>Just text</div>`
	result, err := ProcessImages(html, ".", true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}
	if result != html {
		t.Error("HTML without images should not be modified")
	}
}

// TestProcessImagesAbsolutePath tests that absolute paths are rejected for security.
func TestProcessImagesAbsolutePath(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "abs.png")
	if err := os.WriteFile(imgPath, []byte{1, 2, 3}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	html := `<img src="` + imgPath + `">`
	result, err := ProcessImages(html, "/other/dir", true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	// Absolute paths should NOT be embedded (security: prevent reading arbitrary files).
	if strings.Contains(result, "data:image") {
		t.Error("absolute image paths should be rejected, not embedded")
	}
}

// TestDownloadImageInvalidURL tests that an invalid URL returns an error.
func TestDownloadImageInvalidURL(t *testing.T) {
	_, err := DownloadImage("://bad-scheme", t.TempDir())
	if err == nil {
		t.Error("invalid URL should return an error")
	}
}

func TestDownloadImageUsesCacheOnRepeatedRequests(t *testing.T) {
	disableSSRF(t)
	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 0x50, 0x4E, 0x47})
	}))
	defer server.Close()

	destDir := t.TempDir()
	first, err := DownloadImage(server.URL+"/badge", destDir)
	if err != nil {
		t.Fatalf("first download failed: %v", err)
	}
	second, err := DownloadImage(server.URL+"/badge", destDir)
	if err != nil {
		t.Fatalf("second download failed: %v", err)
	}

	if first != second {
		t.Fatalf("cached file paths differ: %q vs %q", first, second)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("expected remote server to be hit once, got %d times", got)
	}
}

func TestProcessImagesWithOptionsUsesFileURLsAndDedupesRemoteDownloads(t *testing.T) {
	disableSSRF(t)
	localDir := t.TempDir()
	cacheDir := t.TempDir()

	localPath := filepath.Join(localDir, "local.png")
	if err := os.WriteFile(localPath, []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatal(err)
	}

	var hits int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 0x50, 0x4E, 0x47})
	}))
	defer server.Close()

	html := `<img src="local.png"><img src="` + server.URL + `/remote-badge"><img src="` + server.URL + `/remote-badge">`
	result, err := ProcessImagesWithOptions(html, localDir, ImageProcessingOptions{
		RewriteLocalToFileURL:  true,
		RewriteRemoteToFileURL: true,
		DownloadRemote:         true,
		CacheDir:               cacheDir,
		MaxConcurrentDownloads: 4,
	})
	if err != nil {
		t.Fatalf("ProcessImagesWithOptions failed: %v", err)
	}

	if strings.Count(result, `src="file://`) != 3 {
		t.Fatalf("expected all images rewritten to file:// URLs, got: %s", result)
	}
	if strings.Contains(result, "data:image") {
		t.Fatal("file URL mode should not embed base64")
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("duplicate remote URLs should be downloaded only once, got %d times", got)
	}
}

// TestDetectImageMIME tests MIME type detection from content
func TestDetectImageMIME(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		path     string
		wantMIME string
	}{
		{
			name:     "PNG signature",
			data:     []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
			path:     "test.png",
			wantMIME: "image/png",
		},
		{
			name:     "JPEG signature",
			data:     []byte{0xFF, 0xD8, 0xFF},
			path:     "test.jpg",
			wantMIME: "image/jpeg",
		},
		{
			name:     "GIF signature",
			data:     []byte{0x47, 0x49, 0x46, 0x38, 0x39, 0x61}, // GIF89a
			path:     "test.gif",
			wantMIME: "image/gif",
		},
		{
			name:     "SVG detection",
			data:     []byte("<svg version=\"1.0\">"),
			path:     "test.svg",
			wantMIME: "image/svg+xml",
		},
		{
			name:     "SVG with XML declaration",
			data:     []byte("<?xml version=\"1.0\"?><svg>"),
			path:     "test.svg",
			wantMIME: "image/svg+xml",
		},
		{
			name:     "WebP signature",
			data:     []byte{0x52, 0x49, 0x46, 0x46, 0x00, 0x00, 0x00, 0x00, 0x57, 0x45, 0x42, 0x50},
			path:     "test.webp",
			wantMIME: "image/webp",
		},
		{
			name:     "Unknown format falls back to extension",
			data:     []byte("not an image"),
			path:     "test.png",
			wantMIME: "image/png",
		},
		{
			name:     "Empty data",
			data:     []byte{},
			path:     "test.jpg",
			wantMIME: "image/jpeg",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetectImageMIME(tt.path, tt.data)
			if got != tt.wantMIME {
				t.Errorf("DetectImageMIME() = %q, want %q", got, tt.wantMIME)
			}
		})
	}
}

// TestStableHash tests hash generation
func TestStableHash(t *testing.T) {
	tests := []struct {
		name  string
		parts []string
	}{
		{
			name:  "single string",
			parts: []string{"test"},
		},
		{
			name:  "multiple strings",
			parts: []string{"part1", "part2", "part3"},
		},
		{
			name:  "empty strings",
			parts: []string{"", "test", ""},
		},
		{
			name:  "unicode strings",
			parts: []string{"中文", "日本語", "한글"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Hash should be consistent
			hash1 := StableHash(tt.parts...)
			hash2 := StableHash(tt.parts...)

			if hash1 != hash2 {
				t.Errorf("StableHash() should return consistent results")
			}

			// Hash should be non-empty and hex
			if len(hash1) != 64 { // SHA-256 is 64 hex characters
				t.Errorf("Hash should be SHA-256 (64 chars), got %d", len(hash1))
			}

			// Hash should only contain hex characters
			for _, ch := range hash1 {
				if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
					t.Errorf("Hash contains non-hex character: %c", ch)
				}
			}
		})
	}
}

// TestStableHashDifferenceForDifferentInputs tests that different inputs produce different hashes
func TestStableHashDifferenceForDifferentInputs(t *testing.T) {
	hash1 := StableHash("input1")
	hash2 := StableHash("input2")

	if hash1 == hash2 {
		t.Error("Different inputs should produce different hashes")
	}
}

// TestImageExtensionForContentType tests extension inference from Content-Type
func TestImageExtensionForContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		wantExt     string
	}{
		{"image/png", "image/png", ".png"},
		{"image/jpeg", "image/jpeg", ".jpg"},
		{"image/png with charset", "image/png; charset=utf-8", ".png"},
		{"image/webp", "image/webp", ".webp"},
		{"image/svg+xml", "image/svg+xml", ".svg"},
		{"image/gif", "image/gif", ".gif"},
		{"image/bmp", "image/bmp", ".bmp"},
		{"image/tiff", "image/tiff", ".tiff"},
		{"image/x-icon", "image/x-icon", ".ico"},
		{"image/vnd.microsoft.icon", "image/vnd.microsoft.icon", ".ico"},
		{"uppercase", "IMAGE/PNG", ".png"},
		{"with spaces", "  image/png  ", ".png"},
		{"unknown", "image/unknown", ""},
		{"not image", "text/html", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := imageExtensionForContentType(tt.contentType)
			if got != tt.wantExt {
				t.Errorf("imageExtensionForContentType(%q) = %q, want %q", tt.contentType, got, tt.wantExt)
			}
		})
	}
}

// TestGetImageMIMETableDriven tests MIME type resolution with more cases
func TestGetImageMIMETableDriven(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{"PNG lowercase", "image.png", "image/png"},
		{"PNG uppercase", "IMAGE.PNG", "image/png"},
		{"PNG mixed", "Image.Png", "image/png"},
		{"JPEG extensions", "photo.jpeg", "image/jpeg"},
		{"JPG extension", "photo.jpg", "image/jpeg"},
		{"GIF", "anim.gif", "image/gif"},
		{"WebP", "modern.webp", "image/webp"},
		{"SVG", "vector.svg", "image/svg+xml"},
		{"BMP", "bitmap.bmp", "image/bmp"},
		{"TIFF", "scan.tiff", "image/tiff"},
		{"ICO", "favicon.ico", "image/x-icon"},
		{"No extension", "imagefile", "image/png"},
		{"Unknown extension", "image.xyz", "image/png"},
		{"Multiple dots", "image.backup.png", "image/png"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := getImageMIME(tt.path)
			if got != tt.want {
				t.Errorf("getImageMIME(%q) = %q, want %q", tt.path, got, tt.want)
			}
		})
	}
}

// TestProcessImagesWithMultipleConcurrentDownloads tests concurrent download semaphore
func TestProcessImagesWithMultipleConcurrentDownloads(t *testing.T) {
	disableSSRF(t)
	localDir := t.TempDir()
	cacheDir := t.TempDir()

	var downloadCount int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&downloadCount, 1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 0x50, 0x4E, 0x47})
	}))
	defer server.Close()

	// Create HTML with 5 different remote images
	var htmlParts []string
	for i := 0; i < 5; i++ {
		htmlParts = append(htmlParts, `<img src="`+server.URL+`/image`+fmt.Sprintf("%d", i)+`">`)
	}
	html := strings.Join(htmlParts, "")

	result, err := ProcessImagesWithOptions(html, localDir, ImageProcessingOptions{
		DownloadRemote:         true,
		CacheDir:               cacheDir,
		MaxConcurrentDownloads: 2,
	})
	if err != nil {
		t.Fatalf("ProcessImagesWithOptions failed: %v", err)
	}

	// All 5 images should be downloaded (not cached yet since different URLs)
	if got := atomic.LoadInt32(&downloadCount); got != 5 {
		t.Fatalf("expected 5 downloads, got %d", got)
	}

	// Result should contain something (either original or file URLs depending on options)
	if result == "" {
		t.Fatal("result should not be empty")
	}
}

// TestDownloadImageErrorHandling tests error handling for failed downloads
func TestDownloadImageErrorHandling(t *testing.T) {
	disableSSRF(t)
	tests := []struct {
		name        string
		setupServer func() (string, func())
		wantErr     bool
		errContains string
	}{
		{
			name: "HTTP 404 error",
			setupServer: func() (string, func()) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusNotFound)
				}))
				return server.URL + "/notfound", server.Close
			},
			wantErr:     true,
			errContains: "404",
		},
		{
			name: "HTTP 500 error",
			setupServer: func() (string, func()) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(http.StatusInternalServerError)
				}))
				return server.URL + "/error", server.Close
			},
			wantErr:     true,
			errContains: "500",
		},
		{
			name: "Connection refused",
			setupServer: func() (string, func()) {
				// Start a server and immediately close it to get a refused port.
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
				url := s.URL + "/image"
				s.Close()
				return url, func() {}
			},
			wantErr:     true,
			errContains: "failed to download",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url, cleanup := tt.setupServer()
			defer cleanup()

			destDir := t.TempDir()
			_, err := DownloadImage(url, destDir)

			if (err != nil) != tt.wantErr {
				t.Errorf("expected error=%v, got error=%v", tt.wantErr, err)
			}
			if tt.wantErr && !strings.Contains(err.Error(), tt.errContains) {
				t.Errorf("error should contain %q, got %q", tt.errContains, err.Error())
			}
		})
	}
}

// TestProcessImagesEmptyImageList tests processing with no images
func TestProcessImagesEmptyImageList(t *testing.T) {
	html := `<p>Just text</p><div>No images here</div><span>Nothing</span>`
	result, err := ProcessImages(html, "/tmp", true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}

	// Should return unchanged HTML
	if result != html {
		t.Errorf("empty image list should return unchanged HTML")
	}
}

// TestProcessImagesWithOptionsEmptyList tests options with no images
func TestProcessImagesWithOptionsEmptyList(t *testing.T) {
	html := `<div class="content"><p>Text only</p></div>`
	result, err := ProcessImagesWithOptions(html, ".", ImageProcessingOptions{
		EmbedRemoteAsBase64:    true,
		RewriteRemoteToFileURL: true,
		MaxConcurrentDownloads: 4,
	})
	if err != nil {
		t.Fatalf("ProcessImagesWithOptions failed: %v", err)
	}

	if result != html {
		t.Error("empty image list should not modify HTML")
	}
}

// TestDownloadImageSizeExceeded tests that oversized images are rejected
func TestDownloadImageSizeExceeded(t *testing.T) {
	disableSSRF(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		// Write data larger than MaxImageSize
		chunk := make([]byte, 1024*1024) // 1MB chunk
		for i := 0; i < 60; i++ {        // Total > 50MB
			_, _ = w.Write(chunk)
		}
	}))
	defer server.Close()

	_, err := DownloadImage(server.URL+"/huge", t.TempDir())
	if err == nil {
		t.Fatal("oversized image should cause error")
	}
	// The error may be "exceeds maximum" (size limit reached) or context/timeout
	// related (the 30s download timeout fires before the full body is read).
	errMsg := err.Error()
	if !strings.Contains(errMsg, "exceeds maximum") &&
		!strings.Contains(errMsg, "context") &&
		!strings.Contains(errMsg, "timeout") {
		t.Errorf("error should mention size limit or timeout, got: %v", err)
	}
}

// TestFnv32a tests the FNV-1a hash function
func TestFnv32a(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected uint32 // We test determinism and known values
	}{
		{"empty string", "", 2166136261}, // FNV offset basis
		{"single char", "a", 0},          // We'll compute this
		{"hello", "hello", 0},            // We'll compute this
		{"simple", "test", 0},            // We'll compute this
	}

	// Test determinism - same input should produce same output
	for _, tt := range tests {
		t.Run(tt.name+" determinism", func(t *testing.T) {
			hash1 := fnv32a(tt.input)
			hash2 := fnv32a(tt.input)
			if hash1 != hash2 {
				t.Errorf("fnv32a(%q) not deterministic: %d vs %d", tt.input, hash1, hash2)
			}
		})
	}

	// Test known values
	t.Run("empty string constant", func(t *testing.T) {
		hash := fnv32a("")
		if hash != 2166136261 {
			t.Errorf("fnv32a(\"\") = %d, want 2166136261 (FNV offset)", hash)
		}
	})

	// Test different inputs produce different hashes
	t.Run("different inputs differ", func(t *testing.T) {
		hash1 := fnv32a("input1")
		hash2 := fnv32a("input2")
		if hash1 == hash2 {
			t.Error("Different inputs should produce different hashes")
		}
	})

	// Test that small variations produce different outputs
	t.Run("small variations differ", func(t *testing.T) {
		hash1 := fnv32a("test")
		hash2 := fnv32a("tests")
		if hash1 == hash2 {
			t.Error("Similar inputs should produce different hashes")
		}
	})
}

// TestLooksLikeSVG tests SVG content detection
func TestLooksLikeSVG(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		expected bool
	}{
		{
			name:     "SVG element",
			data:     []byte("<svg version=\"1.0\">"),
			expected: true,
		},
		{
			name:     "SVG with attributes",
			data:     []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100">`),
			expected: true,
		},
		{
			name:     "SVG with XML declaration",
			data:     []byte(`<?xml version="1.0"?><svg>`),
			expected: true,
		},
		{
			name:     "SVG with whitespace and XML",
			data:     []byte("  \n<?xml version=\"1.0\"?>\n<svg>\n  "),
			expected: true,
		},
		{
			name:     "SVG with XML but no svg element",
			data:     []byte(`<?xml version="1.0"?><root>`),
			expected: false,
		},
		{
			name:     "Empty data",
			data:     []byte{},
			expected: false,
		},
		{
			name:     "Whitespace only",
			data:     []byte("  \n  \t  "),
			expected: false,
		},
		{
			name:     "PNG header",
			data:     []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
			expected: false,
		},
		{
			name:     "HTML not SVG",
			data:     []byte("<html><body>test</body></html>"),
			expected: false,
		},
		{
			name:     "Text content",
			data:     []byte("This is not an SVG"),
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := looksLikeSVG(tt.data)
			if got != tt.expected {
				t.Errorf("looksLikeSVG() = %v, want %v", got, tt.expected)
			}
		})
	}
}

// TestResolveLocalImagePath tests relative and absolute path resolution
func TestResolveLocalImagePath(t *testing.T) {
	tmpDir := t.TempDir()

	tests := []struct {
		name       string
		baseDir    string
		src        string
		checkValid bool // Whether to check if path stays within baseDir
	}{
		{
			name:       "relative path in subdir",
			baseDir:    tmpDir,
			src:        "images/pic.png",
			checkValid: true,
		},
		{
			name:       "relative path current dir",
			baseDir:    tmpDir,
			src:        "pic.png",
			checkValid: true,
		},
		{
			name:    "parent directory traversal",
			baseDir: filepath.Join(tmpDir, "subdir"),
			src:     "../pic.png",
			// May return empty if function blocks traversal — don't assert non-empty.
		},
		{
			name:       "empty path",
			baseDir:    tmpDir,
			src:        "",
			checkValid: true,
		},
		{
			name:       "absolute path",
			baseDir:    tmpDir,
			src:        "/absolute/path/pic.png",
			checkValid: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := resolveLocalImagePath(tt.baseDir, "", tt.src)
			// For normal relative paths, result should be non-empty.
			// Skip assertion for parent traversal ("..") since the function may
			// legitimately return empty to block directory escapes.
			if tt.checkValid && tt.src != "" && !filepath.IsAbs(tt.src) {
				if result == "" {
					t.Errorf("resolveLocalImagePath() = empty for relative path %q", tt.src)
				}
			}
		})
	}
}

// TestFilePathToURL tests file path to file:// URL conversion
func TestFilePathToURL(t *testing.T) {
	tests := []struct {
		name        string
		path        string
		shouldStart string // file:// URL should start with this
	}{
		{
			name:        "unix absolute path",
			path:        "/home/user/image.png",
			shouldStart: "file://",
		},
		{
			name:        "path with spaces",
			path:        "/home/user/my image.png",
			shouldStart: "file://",
		},
		{
			name:        "path with special chars",
			path:        "/home/user/image-2024_v1.png",
			shouldStart: "file://",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			url := filePathToURL(tt.path)
			if !strings.HasPrefix(url, tt.shouldStart) {
				t.Errorf("filePathToURL() = %q, should start with %q", url, tt.shouldStart)
			}
			// Should be a valid URL scheme
			if !strings.HasPrefix(url, "file://") {
				t.Errorf("filePathToURL() = %q, should use file:// scheme", url)
			}
		})
	}
}

func TestInjectSVGStyleForCJK(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantSub  string // substring that must appear in output
		wantSkip bool   // if true, output should equal input (no injection)
	}{
		{
			name:    "simple SVG",
			input:   `<svg width="100"><text>Hello</text></svg>`,
			wantSub: `<svg width="100"><style>text,tspan{font-family:`,
		},
		{
			name:    "SVG with XML declaration",
			input:   `<?xml version="1.0" encoding="UTF-8"?><svg xmlns="http://www.w3.org/2000/svg"><text>Test</text></svg>`,
			wantSub: `xmlns="http://www.w3.org/2000/svg"><style>text,tspan{font-family:`,
		},
		{
			name:    "SVG with DOCTYPE",
			input:   `<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd"><svg><text>Hi</text></svg>`,
			wantSub: `<svg><style>text,tspan{font-family:`,
		},
		{
			name:     "no SVG tag",
			input:    `<html><body>not svg</body></html>`,
			wantSkip: true,
		},
		{
			name:     "empty string",
			input:    "",
			wantSkip: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := injectSVGStyleForCJK(tt.input)
			if tt.wantSkip {
				if result != tt.input {
					t.Errorf("expected no change, got %q", result)
				}
				return
			}
			if !strings.Contains(result, tt.wantSub) {
				t.Errorf("result does not contain %q\ngot: %s", tt.wantSub, result)
			}
		})
	}
}

func TestStripHTMLTags(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain text", "hello world", "hello world"},
		{"simple tag", "<b>bold</b>", "bold"},
		{"nested tags", "<div><p>text</p></div>", "text"},
		{"self-closing", "line<br/>break", "linebreak"},
		{"with attributes", `<a href="url">link</a>`, "link"},
		{"gt in attribute", `<span data-formula="x &gt; 5">math</span>`, "math"},
		{"empty", "", ""},
		{"only tags", "<div></div>", ""},
		{"inline svg style", `<svg><style>#d{fill:red}</style><text>Label</text></svg>`, " Label"},
		{"script", `a<SCRIPT>x()</SCRIPT>b`, "a b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := StripHTMLTags(tt.in)
			if got != tt.want {
				t.Errorf("StripHTMLTags(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// requirePublicDNS skips the test when host does not resolve, which means the
// machine has no usable DNS rather than that the code under test is wrong.
func requirePublicDNS(t *testing.T, host string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := net.DefaultResolver.LookupHost(ctx, host); err != nil {
		t.Skipf("DNS unavailable (%v); skipping a check that resolves %s", err, host)
	}
}

func TestCheckURLNotPrivate(t *testing.T) {
	tests := []struct {
		name    string
		rawURL  string
		wantErr bool
	}{
		// Resolves a real public name, so it needs working DNS (see below).
		{"public URL", "https://example.com/image.png", false},
		{"localhost", "http://localhost/file", true},
		{"localhost with port", "http://localhost:8080/file", true},
		{"dot-local domain", "http://myhost.local/file", true},
		{"loopback IP", "http://127.0.0.1/file", true},
		{"private 10.x", "http://10.0.0.1/file", true},
		{"private 192.168.x", "http://192.168.1.1/file", true},
		{"private 172.16.x", "http://172.16.0.1/file", true},
		{"empty hostname", "http:///path", true},
		{"IPv6 loopback", "http://[::1]/file", true},
		// IPv4-mapped IPv6 addresses must be detected as private.
		{"IPv4-mapped IPv6 loopback", "http://[::ffff:127.0.0.1]/file", true},
		{"IPv4-mapped IPv6 private 10.x", "http://[::ffff:10.0.0.1]/file", true},
		{"IPv4-mapped IPv6 private 192.168.x", "http://[::ffff:192.168.1.1]/file", true},
		{"IPv4-mapped IPv6 private 172.16.x", "http://[::ffff:172.16.0.1]/file", true},
		// Unspecified address (0.0.0.0) must be blocked.
		{"unspecified address 0.0.0.0", "http://0.0.0.0/file", true},
		// "This network" (0.0.0.0/8) — non-zero addresses in 0.x.x.x reach
		// localhost on Linux; must be blocked.
		{"this-network 0.0.0.1", "http://0.0.0.1/file", true},
		{"this-network 0.1.2.3", "http://0.1.2.3/file", true},
		// IPv6-mapped "this network" must also be blocked.
		{"IPv6-mapped this-network", "http://[::ffff:0.0.0.1]/file", true},
		// Boundary: 1.x.x.x is public and must NOT be blocked.
		{"public 1.0.0.1 not blocked", "http://1.0.0.1/file", false},
		// Link-local addresses must be blocked.
		{"link-local unicast 169.254.x", "http://169.254.1.1/file", true},
		// DNS resolution failure should block, not allow.
		{"unresolvable host", "http://this-domain-does-not-exist-xyz123.invalid/file", true},
		// IPv6 unspecified address.
		{"IPv6 unspecified", "http://[::]/file", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.rawURL)
			if err != nil {
				t.Fatalf("invalid test URL: %v", err)
			}
			if !tt.wantErr && net.ParseIP(u.Hostname()) == nil {
				// CheckURLNotPrivate fails closed when DNS does not answer, so
				// in a sandbox or offline build an allowed hostname would read
				// as blocked. Public IP literals above still cover the allow path.
				requirePublicDNS(t, u.Hostname())
			}
			err = CheckURLNotPrivate(u)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckURLNotPrivate(%q) error = %v, wantErr %v", tt.rawURL, err, tt.wantErr)
			}
		})
	}
}

// TestCheckURLNotPrivateErrorMessages verifies that error messages from
// CheckURLNotPrivate contain useful context for debugging blocked requests.
func TestCheckURLNotPrivateErrorMessages(t *testing.T) {
	tests := []struct {
		name        string
		rawURL      string
		errContains string
	}{
		{"empty hostname says empty", "http:///path", "empty hostname"},
		{"localhost says not allowed", "http://localhost/x", "not allowed"},
		{"dot-local says not allowed", "http://foo.local/x", "not allowed"},
		{"loopback says private", "http://127.0.0.1/x", "private"},
		{"DNS failure says dns", "http://nxdomain-abc123.invalid/x", "dns resolution failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.rawURL)
			if err != nil {
				t.Fatalf("invalid test URL: %v", err)
			}
			err = CheckURLNotPrivate(u)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(strings.ToLower(err.Error()), tt.errContains) {
				t.Errorf("error %q should contain %q", err.Error(), tt.errContains)
			}
		})
	}
}

// TestCheckURLNotPrivateLinkLocalMulticast verifies that link-local multicast
// addresses are blocked.  Multicast IPs cannot be used as HTTP hostnames that
// DNS resolves, so we test the IP classification logic indirectly by checking
// that the function correctly identifies all IP categories it guards against.
// This test covers the ip.IsLinkLocalMulticast() branch in CheckURLNotPrivate.
func TestCheckURLNotPrivateLinkLocalMulticast(t *testing.T) {
	// The multicast addresses 224.0.0.x (IPv4) and ff02::x (IPv6) are
	// link-local multicast.  When passed as bracket-enclosed IPv6 literals
	// the DNS resolver returns them directly, which exercises the check.
	tests := []struct {
		name   string
		rawURL string
	}{
		{"IPv6 link-local multicast ff02::1", "http://[ff02::1]/file"},
		{"IPv6 link-local multicast ff02::2", "http://[ff02::2]/file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.rawURL)
			if err != nil {
				t.Fatalf("invalid test URL: %v", err)
			}
			err = CheckURLNotPrivate(u)
			if err == nil {
				t.Errorf("CheckURLNotPrivate(%q) should block link-local multicast, but got nil", tt.rawURL)
			}
		})
	}
}

// TestSSRFSafeTransport verifies that SSRFSafeTransport returns a non-nil
// transport clone with the SSRF-safe DialContext installed.
func TestSSRFSafeTransport(t *testing.T) {
	t1 := SSRFSafeTransport()
	if t1 == nil {
		t.Fatal("SSRFSafeTransport returned nil")
	}
	t2 := SSRFSafeTransport()
	if t2 == nil {
		t.Fatal("second SSRFSafeTransport call returned nil")
	}
	// Each call must return a distinct clone so callers cannot mutate shared state.
	if t1 == t2 {
		t.Error("SSRFSafeTransport should return distinct clones")
	}
	// The transport must have a custom DialContext (not nil).
	if t1.DialContext == nil {
		t.Error("SSRFSafeTransport clone should have a non-nil DialContext")
	}
}

// TestResolveLocalImagePathContainmentRoot covers shared asset directories.
//
// Images resolve against the chapter's own directory, but a book commonly
// keeps them in one place and references them with `../assets/…`. Validating
// containment against the chapter directory silently dropped every such
// reference — no embed, no copy, no warning — while validating against the
// book root keeps traversal outside the project blocked.
func TestResolveLocalImagePathContainmentRoot(t *testing.T) {
	root := t.TempDir()
	chapterDir := filepath.Join(root, "chap")
	assetDir := filepath.Join(root, "assets")
	for _, d := range []string{chapterDir, assetDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	shared := filepath.Join(assetDir, "shared.png")
	if err := os.WriteFile(shared, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("parent-relative asset resolves within the book root", func(t *testing.T) {
		got := resolveLocalImagePath(chapterDir, root, "../assets/shared.png")
		if got == "" {
			t.Fatal("shared asset was rejected; it would be silently dropped from the output")
		}
		if filepath.Clean(got) != filepath.Clean(shared) {
			t.Errorf("resolved to %q, want %q", got, shared)
		}
	})

	t.Run("traversal outside the root is still rejected", func(t *testing.T) {
		if got := resolveLocalImagePath(chapterDir, root, "../../../../etc/passwd"); got != "" {
			t.Errorf("traversal escaped containment: %q", got)
		}
	})

	t.Run("absolute paths are still rejected", func(t *testing.T) {
		// "/etc/passwd" is absolute on Unix but merely rooted on Windows, where
		// it carries no volume and joins to <root>\etc\passwd — inside the book,
		// so accepting it is correct there. Name a genuinely absolute path per
		// platform, or this asserts nothing on Windows.
		absolute := "/etc/passwd"
		if runtime.GOOS == "windows" {
			absolute = `C:\Windows\win.ini`
		}
		if got := resolveLocalImagePath(chapterDir, root, absolute); got != "" {
			t.Errorf("absolute path accepted: %q", got)
		}
	})
}

// TestProcessImagesPercentEncodedSrc guards the case where goldmark
// percent-encodes a filename with a space: the build used to warn "file not
// found" about a file that exists and ship a broken <img>.
func TestProcessImagesPercentEncodedSrc(t *testing.T) {
	tmpDir := t.TempDir()
	assets := filepath.Join(tmpDir, "assets")
	if err := os.MkdirAll(assets, 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(assets, "pic two.png"), []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	html := `<img src="assets/pic%20two.png">`
	result, err := ProcessImages(html, tmpDir, true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}
	if !strings.Contains(result, "data:image/png;base64,") {
		t.Errorf("percent-encoded image src was not resolved; got %q", result)
	}
}

// TestProcessImagesPercentEncodedSrcNoEmbed checks the non-embedding path keeps
// the src usable as a URL rather than emitting a raw space.
func TestProcessImagesPercentEncodedSrcNoEmbed(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "pic two.png"), []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	result, err := ProcessImages(`<img src="pic%20two.png">`, tmpDir, false)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}
	if !strings.Contains(result, `src="pic%20two.png"`) {
		t.Errorf("expected the src to stay percent-encoded, got %q", result)
	}
}

// TestProcessImagesInvalidPercentEscape checks that a literal "%" that is not a
// valid escape does not make the reference unresolvable.
func TestProcessImagesInvalidPercentEscape(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "100%off.png"), []byte{0x89, 0x50, 0x4E, 0x47}, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	result, err := ProcessImages(`<img src="100%off.png">`, tmpDir, true)
	if err != nil {
		t.Fatalf("ProcessImages failed: %v", err)
	}
	if !strings.Contains(result, "data:image/png;base64,") {
		t.Errorf("src with a stray %% should fall back to the raw value; got %q", result)
	}
}

// TestIsRootedImagePath pins the platform-independent rule. Before it existed,
// resolveLocalImagePath relied on filepath.IsAbs, which is platform-dependent:
// "/assets/logo.png" is absolute on Unix but not on Windows, so the same book
// produced different HTML depending on which machine ran the build.
func TestIsRootedImagePath(t *testing.T) {
	rooted := []string{
		"/assets/logo.png",
		`\assets\logo.png`,
		`\\server\share\logo.png`,
		`C:\assets\logo.png`,
		"c:/assets/logo.png",
		"C:logo.png",
		"a:b/logo.png", // drive-relative on Windows, so never chapter-relative anywhere
	}
	for _, src := range rooted {
		if !isRootedImagePath(src) {
			t.Errorf("isRootedImagePath(%q) = false, want true on every platform", src)
		}
	}

	relative := []string{"", "logo.png", "assets/logo.png", "../assets/logo.png", "shot 10:14.png"}
	for _, src := range relative {
		if isRootedImagePath(src) {
			t.Errorf("isRootedImagePath(%q) = true, want false", src)
		}
	}
}

// TestResolveLocalImagePathRejectsWindowsRootedPaths is the executable half of
// the platform-independence fix: these forms are not absolute under Unix's
// filepath.IsAbs, so they used to be joined onto the chapter directory.
func TestResolveLocalImagePathRejectsWindowsRootedPaths(t *testing.T) {
	tmpDir := t.TempDir()
	for _, src := range []string{`\\server\share\logo.png`, `C:\assets\logo.png`, `\assets\logo.png`} {
		if got := resolveLocalImagePath(tmpDir, "", src); got != "" {
			t.Errorf("resolveLocalImagePath(%q) = %q, want \"\" (rooted paths are never chapter-relative)", src, got)
		}
	}
}

// TestImageToBase64EmptyFile covers the 0-byte file an interrupted download or
// a half-finished `git lfs pull` leaves behind. It used to encode successfully
// to "data:image/png;base64," — a broken image with a green build.
func TestImageToBase64EmptyFile(t *testing.T) {
	tmpDir := t.TempDir()
	imgPath := filepath.Join(tmpDir, "zero.png")
	if err := os.WriteFile(imgPath, nil, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}
	if _, err := ImageToBase64(imgPath); err == nil {
		t.Error("a 0-byte image should be an error, not an empty data URI")
	}
}

// TestImageToBase64Directory covers `![x](img/)`, which passes the exists check.
func TestImageToBase64Directory(t *testing.T) {
	if _, err := ImageToBase64(t.TempDir()); err == nil {
		t.Error("a directory should be an error, not an image")
	}
}

// TestProcessImagesWarnsWhenEmbeddingFails is the finding this lane cares about
// most for "self-contained" HTML: an image that resolves but cannot be embedded
// used to be dropped without a single line of output.
func TestProcessImagesWarnsWhenEmbeddingFails(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmpDir, "zero.png"), nil, 0o644); err != nil {
		t.Fatalf("write image failed: %v", err)
	}

	var logs strings.Builder
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))

	result, err := ProcessImagesWithOptions(`<img src="zero.png">`, tmpDir, ImageProcessingOptions{
		EmbedLocalAsBase64: true,
		Logger:             logger,
	})
	if err != nil {
		t.Fatalf("ProcessImagesWithOptions failed: %v", err)
	}
	if strings.Contains(result, "base64,\"") {
		t.Errorf("a 0-byte image should not become an empty data URI; got %q", result)
	}
	if !strings.Contains(logs.String(), "Image could not be embedded") {
		t.Errorf("expected a warning about the unembeddable image, got logs: %q", logs.String())
	}
}
