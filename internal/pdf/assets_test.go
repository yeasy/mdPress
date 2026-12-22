package pdf

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fetch(t *testing.T, rawURL, host string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close() //nolint:errcheck
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(body)
}

func TestFontServerServesAssetsUnderRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "img", "sub dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"img/a.png":           "PNGDATA",
		"img/sub dir/b c.svg": "<svg/>",
		"book.yaml":           "secret: config",
		"img/.hidden.png":     "hidden",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, []byte("OUTSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(".hidden.png", filepath.Join(root, "img", "alias.png")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "img", "link.png")); err != nil {
			t.Fatal(err)
		}
	}

	srv, err := newFontServer("<html></html>", "", root, false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	code, hdr, body := fetch(t, srv.baseURL+AssetURLPrefix+"img/a.png", "")
	if code != http.StatusOK || body != "PNGDATA" || hdr.Get("Content-Type") != "image/png" {
		t.Fatalf("asset: %d %q %q", code, hdr.Get("Content-Type"), body)
	}
	code, hdr, _ = fetch(t, srv.baseURL+AssetURLPrefix+"img/sub%20dir/b%20c.svg", "")
	if code != http.StatusOK || !strings.Contains(hdr.Get("Content-Security-Policy"), "script-src 'none'") {
		t.Fatalf("escaped svg asset: %d csp=%q", code, hdr.Get("Content-Security-Policy"))
	}
	for _, p := range []string{
		"book.yaml",               // not an asset type
		"img/.hidden.png",         // dotfile
		"../outside.png",          // traversal (cleaned to root)
		"img/alias.png",           // hidden target
		"img/link.png",            // symlink leaving the root
		"img/missing.png",         // absent
		"img",                     // directory
		"%2e%2e/%2e%2e/etc/hosts", // encoded traversal
	} {
		if code, _, body := fetch(t, srv.baseURL+AssetURLPrefix+p, ""); code == http.StatusOK {
			t.Errorf("%s should not be served, got 200 %q", p, body)
		}
	}
	// DNS rebinding: a foreign Host header is refused outright.
	if code, _, _ := fetch(t, srv.baseURL+"/", "evil.example"); code != http.StatusForbidden {
		t.Errorf("foreign Host: got %d, want 403", code)
	}
}

func TestFontServerWithoutAssetRootServesNoAssets(t *testing.T) {
	srv, err := newFontServer("<html></html>", "", "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if code, _, _ := fetch(t, srv.baseURL+AssetURLPrefix+"a.png", ""); code != http.StatusNotFound {
		t.Errorf("got %d, want 404", code)
	}
}

func TestRewriteAssetURLsToFiles(t *testing.T) {
	root := t.TempDir()
	in := `<img src="` + AssetURLPrefix + `img/a.png"><img src='` + AssetURLPrefix + `b.png'>`
	out := rewriteAssetURLsToFiles(in, root)
	if strings.Contains(out, AssetURLPrefix) || !strings.Contains(out, `src="file://`) || !strings.Contains(out, "img/a.png") {
		t.Errorf("unexpected rewrite: %s", out)
	}
	if got := rewriteAssetURLsToFiles(in, ""); got != in {
		t.Errorf("no root should leave the document alone")
	}
}

// End to end: Chrome fetches the image from the generator's server instead of
// needing it inlined.
func TestGenerateLoadsAssetsFromRoot(t *testing.T) {
	requireChrome(t)
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	root := t.TempDir()
	// A PNG with a distinctive size, so its image XObject can be recognized.
	img := image.NewRGBA(image.Rect(0, 0, 37, 23))
	for i := range img.Pix {
		img.Pix[i] = byte(i)
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "dot.png"), pngData.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	html := `<html><head></head><body><img src="` + AssetURLPrefix + `dot.png" alt="" width="50" height="50"></body></html>`
	render := func(opts ...GeneratorOption) []byte {
		t.Helper()
		out := filepath.Join(t.TempDir(), "out.pdf")
		if err := NewGenerator(append(opts, WithTimeout(60*time.Second))...).Generate(context.Background(), html, out); err != nil {
			t.Fatalf("Generate: %v", err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	// Without a root the URL is a 404 and the picture is missing; with one,
	// the PNG reaches the page and Chrome embeds it as a 37x23 image.
	marker := []byte("/Width 37")
	if bytes.Contains(render(), marker) {
		t.Fatal("control render unexpectedly contains the image")
	}
	if !bytes.Contains(render(WithAssetRoot(root)), marker) {
		t.Fatal("the asset served from the root did not end up in the PDF")
	}
}
