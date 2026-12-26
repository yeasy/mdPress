package typst

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/pkg/utils"
)

// onePixelPNG returns a valid 1x1 PNG.
func onePixelPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 1, 1))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func onePixelPNGBase64(t *testing.T) string {
	t.Helper()
	return base64.StdEncoding.EncodeToString(onePixelPNG(t))
}

func TestRewriteImages(t *testing.T) {
	prefix := func(dest string) (string, bool) {
		if strings.Contains(dest, "missing") {
			return "", false
		}
		return "/root/" + dest, true
	}
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "![a](img.png)", "![a](</root/img.png>)"},
		{"title is not part of the path", `![a](img.png "Title")`, "![a](</root/img.png>)"},
		{"single-quoted title", `![a](img.png 'T')`, "![a](</root/img.png>)"},
		{"angle destination with spaces", "![a](<my pic.png>)", "![a](</root/my pic.png>)"},
		{"parentheses in path", "![a](x(1).png)", "![a](</root/x(1).png>)"},
		{"escaped characters", `![a](a\_b.png)`, "![a](</root/a_b.png>)"},
		{"nested brackets in alt", "![a [b] c](x.png) tail", "![a [b] c](</root/x.png>) tail"},
		{"reference image", "![a][logo]\n\n[logo]: img.png", "![a](</root/img.png>)\n\n[logo]: img.png"},
		{"collapsed reference", "![logo][]\n\n[logo]: img.png", "![logo](</root/img.png>)\n\n[logo]: img.png"},
		{"shortcut reference", "![logo]\n\n[logo]: img.png", "![logo](</root/img.png>)\n\n[logo]: img.png"},
		{"several images", "![a](1.png) and ![b](2.png)", "![a](</root/1.png>) and ![b](</root/2.png>)"},
		{"image in a table", "| x |\n|---|\n| ![a](t.png) |", "| x |\n|---|\n| ![a](</root/t.png>) |"},
		{"fenced code is not rewritten", "```md\n![a](img.png)\n```", "```md\n![a](img.png)\n```"},
		{"tilde code is not rewritten", "~~~\n![a](img.png)\n~~~", "~~~\n![a](img.png)\n~~~"},
		{"indented code is not rewritten", "    ![a](img.png)", "    ![a](img.png)"},
		{"code span is not rewritten", "`![a](img.png)`", "`![a](img.png)`"},
		{"missing image becomes literal alt", "![*1.* a_b](missing.png)", `1\. a\_b`},
		{"missing image without alt", "x ![](missing.png) y", "x  y"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RewriteImages(tt.in, prefix); got != tt.want {
				t.Errorf("RewriteImages(%q)\n got: %q\nwant: %q", tt.in, got, tt.want)
			}
		})
	}

	// A destination that is not changed leaves the source byte-for-byte.
	in := "![a](img.png \"T\")\n\nText *x* 1. y"
	if got := RewriteImages(in, func(d string) (string, bool) { return d, true }); got != in {
		t.Errorf("identity rewrite changed the source: %q", got)
	}
	// What the rewrite emits is what the converter reads back.
	out := RewriteImages("![a](x.png)", func(string) (string, bool) { return `/x/a<b>&c\d.png`, true })
	if got := convert(out); got != `#image("/x/a<b>&c/d.png", alt: "a")` {
		t.Errorf("round trip through the converter = %q", got)
	}
}

func TestStageImagesRemoteAndData(t *testing.T) {
	utils.DisableSSRFCheck()
	t.Cleanup(utils.EnableSSRFCheck)
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	pngData := onePixelPNG(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pic.png", "/badge": // a badge URL has no extension
			_, _ = w.Write(pngData)
		case "/login.png": // an HTML page served with status 200
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>Sign in</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dataURI := "data:image/png;base64," + onePixelPNGBase64(t)
	md := "![a](" + srv.URL + "/pic.png) ![b](" + srv.URL + "/badge) ![c](" + srv.URL + "/login.png) " +
		"![d](" + srv.URL + "/gone.png) ![e](" + dataURI + ") ![f](local.png)\n\n" +
		"```\n![code](" + srv.URL + "/never.png)\n```"

	root := t.TempDir()
	stager, cleanup, err := stageImages([]byte(md), root)
	if err != nil {
		t.Fatalf("stageImages: %v", err)
	}

	for _, dest := range []string{srv.URL + "/pic.png", srv.URL + "/badge", dataURI} {
		path, ok := stager.resolve(dest)
		if !ok {
			t.Errorf("%s was not staged", dest)
			continue
		}
		if !strings.HasPrefix(path, "/.mdpress-typst-images-") || !strings.HasSuffix(path, ".png") {
			t.Errorf("%s staged as %q, want a root-relative .png path", dest, path)
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil || !bytes.Equal(data, pngData) {
			t.Errorf("%s: staged file unreadable or wrong: %v", dest, err)
		}
	}
	for _, dest := range []string{srv.URL + "/login.png", srv.URL + "/gone.png", srv.URL + "/never.png"} {
		if path, ok := stager.resolve(dest); ok {
			t.Errorf("%s resolved to %q, want the alt-text fallback", dest, path)
		}
	}
	if path, ok := stager.resolve("local.png"); !ok || path != "local.png" {
		t.Errorf("local image resolved to %q, %v", path, ok)
	}

	cleanup()
	if matches, _ := filepath.Glob(filepath.Join(root, ".mdpress-typst-images-*")); len(matches) != 0 {
		t.Errorf("staging directory not cleaned up: %v", matches)
	}
}

func TestStageImagesWithoutRemoteImagesCreatesNothing(t *testing.T) {
	root := t.TempDir()
	_, cleanup, err := stageImages([]byte("![a](local.png) text"), root)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("unexpected files in root: %v", entries)
	}
}

func TestDecodeDataURI(t *testing.T) {
	pngData := onePixelPNG(t)
	b64 := onePixelPNGBase64(t)
	for _, uri := range []string{
		"data:image/png;base64," + b64,
		"data:image/png;base64," + strings.TrimRight(b64, "="),
		"data:;base64," + b64[:20] + "\n" + b64[20:],
	} {
		got, err := decodeDataURI(uri)
		if err != nil || !bytes.Equal(got, pngData) {
			t.Errorf("decodeDataURI(%.40q) = %v", uri, err)
		}
	}
	got, err := decodeDataURI("data:image/svg+xml,%3Csvg%20xmlns%3D%22x%22%2F%3E")
	if err != nil || string(got) != `<svg xmlns="x"/>` {
		t.Errorf("percent-encoded data URI = %q, %v", got, err)
	}
	if _, err := decodeDataURI("data:image/png;base64"); err == nil {
		t.Error("data URI without a comma accepted")
	}
}

func TestTypstImageExt(t *testing.T) {
	tests := []struct {
		data string
		want string
	}{
		{"\x89PNG\r\n\x1a\n....", ".png"},
		{"\xff\xd8\xff\xe0....", ".jpg"},
		{"GIF89a....", ".gif"},
		{`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`, ".svg"},
		{`  <svg viewBox="0 0 1 1"></svg>`, ".svg"},
	}
	for _, tt := range tests {
		if got, err := typstImageExt([]byte(tt.data)); err != nil || got != tt.want {
			t.Errorf("typstImageExt(%.12q) = %q, %v; want %q", tt.data, got, err, tt.want)
		}
	}
	for _, bad := range []string{"", "<html>nope</html>", "plain text"} {
		if got, err := typstImageExt([]byte(bad)); err == nil {
			t.Errorf("typstImageExt(%q) = %q, want an error", bad, got)
		}
	}
}

// A remote image used to be emitted as #image("https://…"), which Typst
// cannot load, so the whole book failed to compile.
func TestGenerateEmbedsRemoteImage(t *testing.T) {
	requireTypst(t)
	utils.DisableSSRFCheck()
	t.Cleanup(utils.EnableSSRFCheck)
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	pngData := onePixelPNG(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(pngData)
	}))
	defer srv.Close()

	root := t.TempDir()
	out := filepath.Join(t.TempDir(), "out.pdf")
	md := "# Remote\n\n![remote](" + srv.URL + "/pic.png)\n\n![inline](data:image/png;base64," + onePixelPNGBase64(t) + ")\n"
	if err := NewGenerator(WithRootDir(root)).Generate(context.Background(), md, out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("Generate left files in the book root: %v", entries)
	}
	if _, err := exec.LookPath("pdfimages"); err != nil {
		t.Skip("pdfimages not installed; compile success verified only")
	}
	list, err := exec.CommandContext(context.Background(), "pdfimages", "-list", out).Output()
	if err != nil {
		t.Fatalf("pdfimages: %v", err)
	}
	// Header (2 lines) + one line per embedded image.
	if lines := strings.Count(strings.TrimSpace(string(list)), "\n") - 1; lines != 2 {
		t.Errorf("PDF embeds %d images, want 2:\n%s", lines, list)
	}
}

func TestBookImagePath(t *testing.T) {
	root := t.TempDir()
	img := filepath.Join(root, "a b", "c#d.png")
	if err := os.MkdirAll(filepath.Dir(img), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(img, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	ok := []struct{ dest, want string }{
		{"a%20b/c%23d.png", "/a%20b/c%23d.png"},
		{"../" + filepath.Base(root) + "/a%20b/c%23d.png", "/a%20b/c%23d.png"},
		{fileURL(img), "/a%20b/c%23d.png"},
		{"https://e.com/x.png", "https://e.com/x.png"},
		// A '#' or space written as is, as the HTML output accepts them.
		{"a b/c#d.png", "/a%20b/c%23d.png"},
		{"a%20b/c%23d.png#frag", "/a%20b/c%23d.png"},
	}
	for _, tt := range ok {
		if got, err := BookImagePath(tt.dest, root, "", root); err != nil || got != tt.want {
			t.Errorf("BookImagePath(%q) = %q, %v; want %q", tt.dest, got, err, tt.want)
		}
	}
	bad := []struct {
		dest string
		want error
	}{
		{"missing.png", ErrImageNotFound},
		{"a%20b", ErrImageNotFound}, // a directory is not an image
		{"", ErrImageNotFound},
		{"mailto:x@y", ErrImageScheme},
	}
	for _, tt := range bad {
		if _, err := BookImagePath(tt.dest, root, "", root); !errors.Is(err, tt.want) {
			t.Errorf("BookImagePath(%q) error = %v, want %v", tt.dest, err, tt.want)
		}
	}
	// From the book's directory, when the chapter's has no such file.
	if got, err := BookImagePath("a%20b/c%23d.png", filepath.Join(root, "part"), root, root); err != nil || got != "/a%20b/c%23d.png" {
		t.Errorf("image written from the book's directory = %q, %v", got, err)
	}
	outside := filepath.Join(t.TempDir(), "o.png")
	if err := os.WriteFile(outside, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := BookImagePath(outside, root, "", root); !errors.Is(err, ErrImageOutsideRoot) {
		t.Errorf("image outside root: error = %v, want ErrImageOutsideRoot", err)
	}
}

// fileURL is the RFC 8089 file URL of an absolute native path: file:///tmp/x
// on Unix and file:///C:/x on Windows, where the drive needs its own slash.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}
