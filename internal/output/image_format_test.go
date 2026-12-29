package output

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEpubUsesImageBytesForAssetNamesAndTypes(t *testing.T) {
	dir := t.TempDir()
	jpeg := turnedJPEG(t, binary.BigEndian, 8, 6, 1)
	png := encodedPNG(t, 7, 5)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="6"/>`)
	for name, data := range map[string][]byte{"photo.png": jpeg, "cover.jpg": png, "plot.png": svg} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gen := NewEpubGenerator(EpubMeta{Title: "Images", Language: "en", IncludeCover: true, CoverImagePath: filepath.Join(dir, "cover.jpg")})
	gen.AddChapter(EpubChapter{
		ID: "one", Title: "One", Filename: "one.xhtml", SourceDir: dir,
		HTML: `<img src="photo.png" alt="Photo"><img src="plot.png" alt="Plot">` +
			`<img src="data:image/jpeg;base64,` + base64.StdEncoding.EncodeToString(png) + `" alt="Inline">`,
	})
	book := filepath.Join(dir, "book.epub")
	if err := gen.Generate(book); err != nil {
		t.Fatal(err)
	}
	manifest := readEpubFile(t, book, "OEBPS/content.opf")
	for _, test := range []struct {
		page, file, mediaType string
		data                  []byte
	}{
		{"one.xhtml", "photo-000.jpg", "image/jpeg", jpeg},
		{"one.xhtml", "plot-001.svg", "image/svg+xml", svg},
		{"one.xhtml", "img-002.png", "image/png", png},
		{"cover.xhtml", "cover.png", "image/png", png},
	} {
		href := "assets/" + test.file
		if !strings.Contains(manifest, `href="`+href+`" media-type="`+test.mediaType+`"`) {
			t.Errorf("manifest missing %s as %s", href, test.mediaType)
			continue
		}
		if !strings.Contains(readEpubFile(t, book, "OEBPS/"+test.page), `src="`+href+`"`) {
			t.Errorf("%s does not reference %s", test.page, href)
		}
		if got := readEpubFile(t, book, "OEBPS/"+href); got != string(test.data) {
			t.Errorf("packaged image changed: %s", href)
		}
	}
}

func TestSiteUsesImageBytesForAssetNames(t *testing.T) {
	book, out := t.TempDir(), t.TempDir()
	photo := turnedJPEG(t, binary.BigEndian, 6, 4, 1)
	if err := os.WriteFile(filepath.Join(book, "photo.png"), photo, 0o600); err != nil {
		t.Fatal(err)
	}
	a := newAssetExtractor(out)
	name := a.chapterImage("photo.png", book, "")
	inlined := `<img src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(photo) + `">`
	if got, err := a.Extract(inlined, "index.html"); err != nil || got != `<img src="assets/`+name+`">` {
		t.Errorf("inline and local assets disagree: %s (%v)", got, err)
	}
	for _, ref := range []string{"assets/" + name, a.BrandingAsset(book, "photo.png", "logo")} {
		got, err := os.ReadFile(filepath.Join(out, ref))
		if !strings.HasSuffix(ref, ".jpg") || err != nil || !bytes.Equal(got, photo) {
			t.Errorf("incorrect published photo %q: %v", ref, err)
		}
	}
	if name, err := a.publishImage([]byte("unknown image"), ".avif", ""); err != nil || !strings.HasSuffix(name, ".avif") {
		t.Errorf("lost fallback extension: %s %v", name, err)
	}
}
