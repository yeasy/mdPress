package output

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestAssetExtractorExtract pins assetExtractor.Extract's contract. Extract
// walks matches by index in a single pass rather than re-running the pattern
// inside a replace callback -- a match here is a whole base64 image, so the
// second scan dominated site builds -- and every fallback below has to keep
// behaving as it did, because each one leaves an image inline rather than
// losing it.
func TestAssetExtractorExtract(t *testing.T) {
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake-image-bytes"))
	other := base64.StdEncoding.EncodeToString([]byte("a different image"))

	t.Run("rewrites and dedups by content", func(t *testing.T) {
		dir := t.TempDir()
		a := newAssetExtractor(dir)
		in := `<p><img src="data:image/png;base64,` + png + `" alt="a">` +
			`<img src="data:image/png;base64,` + png + `" alt="same">` +
			`<img src="data:image/png;base64,` + other + `" alt="b"></p>`
		out, err := a.Extract(in, "index.html")
		if err != nil {
			t.Fatalf("Extract: %v", err)
		}
		if strings.Contains(out, "base64,") {
			t.Errorf("data URI survived extraction: %s", out)
		}
		// Identical bytes share one file; different bytes get their own.
		if len(a.images.work) != 2 {
			t.Errorf("expected 2 distinct assets, got %d: %v", len(a.images.work), a.images.work)
		}
		if n := strings.Count(out, `src="`); n != 3 {
			t.Errorf("expected 3 rewritten src attributes, got %d: %s", n, out)
		}
		// Surrounding markup and attribute order are preserved.
		if !strings.Contains(out, `alt="a"`) || !strings.HasPrefix(out, "<p>") || !strings.HasSuffix(out, "</p>") {
			t.Errorf("surrounding markup was disturbed: %s", out)
		}
		entries, _ := os.ReadDir(filepath.Join(dir, siteAssetDir))
		if len(entries) != 2 {
			t.Errorf("expected 2 files written, got %d", len(entries))
		}
	})

	t.Run("href is relative to the page depth", func(t *testing.T) {
		dir := t.TempDir()
		a := newAssetExtractor(dir)
		in := `<img src="data:image/png;base64,` + png + `">`
		root, err := a.Extract(in, "index.html")
		if err != nil {
			t.Fatal(err)
		}
		nested, err := a.Extract(in, "part/ch1.html")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(root, "../") {
			t.Errorf("root page should not reference a parent directory: %s", root)
		}
		if !strings.Contains(nested, "../") {
			t.Errorf("nested page should reach the asset dir via ../: %s", nested)
		}
	})

	t.Run("unconvertible images stay inline", func(t *testing.T) {
		dir := t.TempDir()
		a := newAssetExtractor(dir)
		cases := map[string]string{
			"unknown media type": `<img src="data:image/tiff;base64,` + png + `">`,
			"undecodable base64": `<img src="data:image/png;base64,!!!not-base64!!!">`,
		}
		for name, in := range cases {
			out, err := a.Extract(in, "index.html")
			if err != nil {
				t.Errorf("%s: unexpected error: %v", name, err)
			}
			if out != in {
				t.Errorf("%s: expected the image to be left untouched\n got: %s\nwant: %s", name, out, in)
			}
		}
	})

	t.Run("html without images is returned unchanged", func(t *testing.T) {
		a := newAssetExtractor(t.TempDir())
		in := `<p>No images here, just <code>src="data:"</code> in prose.</p>`
		out, err := a.Extract(in, "index.html")
		if err != nil {
			t.Fatal(err)
		}
		if out != in {
			t.Errorf("content without a data URI was modified:\n got: %s\nwant: %s", out, in)
		}
	})
}

// TestFindDataURIsMatchesRegexp is a differential test against the regexp the
// scanner replaced. Scanning for a fixed literal is far faster than letting the
// regexp engine walk each base64 payload byte by byte, but only if it accepts
// exactly the same inputs -- so the two are compared directly on the awkward
// cases: a missing subtype, a wrong encoding, an empty or unterminated payload,
// one candidate nested inside another, and multibyte text either side.
func TestFindDataURIsMatchesRegexp(t *testing.T) {
	old := regexp.MustCompile(`src="data:(image/[a-zA-Z0-9.+-]+);base64,([^"]+)"`)
	cases := []string{
		``,
		`no images at all`,
		`src="data:image/png;base64,AAAA"`,
		`<img src="data:image/png;base64,AAAA"><img src="data:image/jpeg;base64,BBBB">`,
		`src="data:image/svg+xml;base64,QQ=="`,
		`src="data:image/x-icon;base64,ZZ"`,
		`src="data:image/vnd.microsoft.icon;base64,YY"`,
		`src="data:image/;base64,AAAA"`,                    // no subtype
		`src="data:image/png,AAAA"`,                        // missing ;base64,
		`src="data:image/png;base32,AAAA"`,                 // wrong encoding
		`src="data:image/png;base64,"`,                     // empty payload
		`src="data:image/png;base64,AAAA`,                  // unterminated
		`src="data:image/src="data:image/png;base64,AAAA"`, // candidate inside a candidate
		`prefix src="data:image/png;base64,AA"suffix src="data:image/gif;base64,BB"`,
		`src="data:image/PNG2;base64,CC"`,   // uppercase and digits in the subtype
		`src="data:image/png;base64,AA"BB"`, // a quote ends the payload
		`中文 src="data:image/png;base64,AAAA" 中文`,
	}
	for _, in := range cases {
		want := old.FindAllStringSubmatchIndex(in, -1)
		got := findDataURIs(in)
		if len(want) != len(got) {
			t.Errorf("input %q: regexp found %d matches, scanner found %d", in, len(want), len(got))
			continue
		}
		for i := range want {
			w, g := want[i], got[i]
			if w[0] != g.start || w[1] != g.end || w[2] != g.typeStart ||
				w[3] != g.typeEnd || w[4] != g.payloadStart || w[5] != g.payloadEnd {
				t.Errorf("input %q match %d:\n regexp  = %v\n scanner = [%d %d %d %d %d %d]",
					in, i, w[:6], g.start, g.end, g.typeStart, g.typeEnd, g.payloadStart, g.payloadEnd)
			}
		}
	}
}

// TestExtractLocalFilesPublishesChapterImages covers the path used when the
// pipeline leaves images as authored paths rather than inlining them: the file
// has to be resolved against the chapter that wrote it, published under the
// asset directory, deduplicated by content, and referenced at the right depth.
// It must also refuse to reach outside the project.
func TestExtractLocalFilesPublishesChapterImages(t *testing.T) {
	book := t.TempDir()
	if err := os.MkdirAll(filepath.Join(book, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	img := []byte("\x89PNG\r\n\x1a\nchapter-image-bytes")
	if err := os.WriteFile(filepath.Join(book, "images", "banner.png"), img, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("publishes and dedups, href tracks page depth", func(t *testing.T) {
		out := t.TempDir()
		a := newAssetExtractor(out)
		in := `<p><img src="../images/banner.png" alt="a"><img src="../images/banner.png" alt="b"></p>`
		got := a.ExtractLocalFiles(in, "chapters/ch1.html", book, "chapters", &pageReport{})
		if strings.Contains(got, "../images/banner.png") {
			t.Errorf("image was not published: %s", got)
		}
		if n := strings.Count(got, "../assets/img-"); n != 2 {
			t.Errorf("expected 2 depth-relative asset refs, got %d: %s", n, got)
		}
		if len(a.images.work) != 1 {
			t.Errorf("identical images should share one asset, got %d", len(a.images.work))
		}
		if !strings.Contains(got, `alt="a"`) {
			t.Errorf("surrounding attributes were lost: %s", got)
		}
		// A root-level page reaches the same asset without "../".
		rootGot := a.ExtractLocalFiles(`<img src="images/banner.png">`, "index.html", book, "", &pageReport{})
		if strings.Contains(rootGot, "../") {
			t.Errorf("root page should not use a parent path: %s", rootGot)
		}
	})

	t.Run("single-quoted src is published too", func(t *testing.T) {
		a := newAssetExtractor(t.TempDir())
		got := a.ExtractLocalFiles(`<img alt='q' src='../images/banner.png'>`, "chapters/ch1.html", book, "chapters", &pageReport{})
		if strings.Contains(got, "banner.png") || !strings.Contains(got, `src="../assets/img-`) {
			t.Errorf("single-quoted image was not published: %s", got)
		}
		if !strings.Contains(got, `alt='q'`) {
			t.Errorf("surrounding attributes were lost: %s", got)
		}
	})

	t.Run("HTML attribute and entity handling", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(book, "images", "R&D.png"), img, 0o644); err != nil {
			t.Fatal(err)
		}
		const input = `<IMG title="src='ignore.png'" SRC = '../images/R&amp;D.png' alt='R'>`
		a := newAssetExtractor(t.TempDir())
		got := a.ExtractLocalFiles(input, "chapters/ch1.html", book, "chapters", &pageReport{})
		if !strings.Contains(got, `src="../assets/img-`) || !strings.Contains(got, `alt='R'`) {
			t.Errorf("missing site asset: %s", got)
		}
		collector := &epubAssetCollector{ctx: t.Context(), cache: make(map[string]*epubAsset)}
		got, assets, err := collectImageAssetsFromHTML(input, filepath.Join(book, "chapters"), book, book, "", collector)
		if err != nil || len(assets) != 1 || !strings.Contains(got, `src="`+assets[0].Filename+`"`) || !strings.Contains(got, `alt='R'`) {
			t.Errorf("missing EPUB asset: %s, %v", got, err)
		}
	})

	t.Run("leaves references it must not publish", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "secret.png")
		if err := os.WriteFile(outside, img, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(book, "images", "link.png")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		a := newAssetExtractor(t.TempDir())
		for name, in := range map[string]string{
			"escapes the project": `<img src="../../../../etc/passwd">`,
			"remote":              `<img src="https://example.com/a.png">`,
			"data uri":            `<img src="data:image/png;base64,AAAA">`,
			"missing file":        `<img src="../images/absent.png">`,
			"symlink out of root": `<img src="../images/link.png">`,
		} {
			if got := a.ExtractLocalFiles(in, "chapters/ch1.html", book, "chapters", &pageReport{}); got != in {
				t.Errorf("%s: expected the reference untouched\n got: %s\nwant: %s", name, got, in)
			}
		}
	})
}

// Only the preview server patches a rebuilt chapter block by block; the
// reader every published book ships just calls its patcher when it is there.
func TestSiteScriptLeavesBlockPatchingToThePreview(t *testing.T) {
	for _, preview := range []string{"function pairBlocks", "function placeHeld", "__mdpressPatchContent = "} {
		if strings.Contains(siteScriptSource, preview) {
			t.Errorf("site.js carries preview-only code %q", preview)
		}
	}
	if !strings.Contains(siteScriptSource, "window.__mdpressPatchContent(") {
		t.Error("site.js no longer hands rebuilt chapters to the preview's patcher")
	}
}
