package output

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func encodedPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exifData is a TIFF header whose directory carries the orientation.
func exifData(order binary.AppendByteOrder, orientation uint16) []byte {
	mark := "MM"
	if order == binary.AppendByteOrder(binary.LittleEndian) {
		mark = "II"
	}
	exif := order.AppendUint16([]byte(mark), 42)
	exif = order.AppendUint32(exif, 8)
	exif = order.AppendUint16(exif, 2)
	for _, entry := range [][2]uint16{{0x0100, 1}, {0x0112, orientation}} {
		exif = order.AppendUint16(exif, entry[0])
		exif = order.AppendUint16(exif, 3)
		exif = order.AppendUint32(exif, 1)
		exif = order.AppendUint16(exif, entry[1])
		exif = append(exif, 0, 0)
	}
	return exif
}

// turnedPNG carries its EXIF data after the pixels.
func turnedPNG(t *testing.T, width, height int, orientation uint16) []byte {
	t.Helper()
	exif := exifData(binary.BigEndian, orientation)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(exif)))
	chunk = append(append(chunk, "eXIf"...), exif...)
	chunk = append(chunk, 0, 0, 0, 0)
	return append(encodedPNG(t, width, height), chunk...)
}

// turnedJPEG is a photo whose EXIF data carries the orientation.
func turnedJPEG(t *testing.T, order binary.AppendByteOrder, width, height int, orientation uint16) []byte {
	t.Helper()
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, image.NewGray(image.Rect(0, 0, width, height)), nil); err != nil {
		t.Fatal(err)
	}
	exif := append([]byte("Exif\x00\x00"), exifData(order, orientation)...)
	out := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
	out = append(out, exif...)
	return append(out, photo.Bytes()[2:]...)
}

func webp(kind, payload string) []byte {
	return []byte("RIFF\x00\x00\x00\x00WEBP" + kind + "\x00\x00\x00\x00" + payload + strings.Repeat("\x00", 16))
}

func TestImageSizeOf(t *testing.T) {
	var animation bytes.Buffer
	if err := gif.Encode(&animation, image.NewGray(image.Rect(0, 0, 7, 5)), nil); err != nil {
		t.Fatal(err)
	}
	drawing := func(attrs string) []byte {
		return []byte(`<?xml version="1.0"?><!-- a --><svg xmlns="http://www.w3.org/2000/svg" ` + attrs + `><rect width="1" height="1"/></svg>`)
	}
	for name, tc := range map[string]struct {
		ext  string
		data []byte
		want imageSize
	}{
		"png":                      {".png", encodedPNG(t, 300, 200), imageSize{300, 200}},
		"gif":                      {".gif", animation.Bytes(), imageSize{7, 5}},
		"photo as taken":           {".jpg", turnedJPEG(t, binary.BigEndian, 40, 30, 3), imageSize{40, 30}},
		"photo on its side":        {".jpg", turnedJPEG(t, binary.BigEndian, 40, 30, 6), imageSize{30, 40}},
		"little-endian, sideways":  {".jpeg", turnedJPEG(t, binary.LittleEndian, 40, 30, 8), imageSize{30, 40}},
		"png under a jpg name":     {".jpg", encodedPNG(t, 3, 2), imageSize{3, 2}},
		"png that may be turned":   {".png", turnedPNG(t, 3, 2, 6), imageSize{}},
		"upright png with exif":    {".png", turnedPNG(t, 3, 2, 1), imageSize{3, 2}},
		"truncated png":            {".png", encodedPNG(t, 3, 2)[:12], imageSize{}},
		"lossy webp":               {".webp", webp("VP8 ", "\x00\x00\x00\x9d\x01\x2a\x40\x01\xf0\x00"), imageSize{320, 240}},
		"webp named png":           {".png", webp("VP8 ", "\x00\x00\x00\x9d\x01\x2a\x40\x01\xf0\x00"), imageSize{320, 240}},
		"lossless webp":            {".webp", webp("VP8L", "\x2f\x3f\xc1\x3b\x00"), imageSize{320, 240}},
		"extended webp":            {".webp", webp("VP8X", "\x10\x00\x00\x00\x3f\x01\x00\xef\x00\x00"), imageSize{320, 240}},
		"webp that may be turned":  {".webp", webp("VP8X", "\x08\x00\x00\x00\x3f\x01\x00\xef\x00\x00"), imageSize{}},
		"short webp":               {".webp", []byte("RIFF"), imageSize{}},
		"drawing":                  {".svg", drawing(`width="120" height="80px"`), imageSize{120, 80}},
		"drawing of the page size": {".svg", drawing(`width="100%" height="80"`), imageSize{}},
		"drawing with a view box":  {".svg", drawing(`viewBox="0 0 10 20"`), imageSize{}},
		"fractional drawing":       {".svg", drawing(`width="12.5" height="80"`), imageSize{}},
		"styled drawing":           {".svg", drawing(`width="120" height="80" style="width:50px"`), imageSize{}},
		"unknown format":           {".avif", []byte("ftypavif"), imageSize{}},
	} {
		got, ok := imageSizeOf(tc.data, tc.ext)
		if ok != (tc.want != imageSize{}) || ok && got != tc.want {
			t.Errorf("%s: got %v %v, want %v", name, got, ok, tc.want)
		}
	}
}

func FuzzImageSizeOf(f *testing.F) {
	for _, ext := range []string{".jpg", ".webp", ".svg"} {
		f.Add([]byte("\xff\xd8\xff\xe1\x00\x10Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08"), ext)
		f.Add(webp("VP8X", ""), ext)
	}
	f.Add([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x08eXIfMM\x00\x2a\x00\x00\x00\x08\x00\x00\x00\x00"), ".png")
	f.Fuzz(func(_ *testing.T, data []byte, ext string) { imageSizeOf(data, ext) })
}

// The author's own sizes, and CSS that could stretch a sized image, win.
func TestAddImageSizes(t *testing.T) {
	src := `src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(encodedPNG(t, 300, 200)) + `"`
	published := func(a *assetExtractor, html string) string {
		t.Helper()
		out, err := a.pageContent(SiteChapter{Content: html}, "index.html", "", &pageReport{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := published(newAssetExtractor(t.TempDir()), `<p><img loading="lazy" `+src+` alt="A"></p>`); !strings.Contains(got, `<img width="300" height="200" loading="lazy" src="assets/img-`) {
		t.Errorf("a plain image must carry its size: %s", got)
	}
	if got := published(newAssetExtractor(t.TempDir()), `<img `+src+` width="150">`); !strings.Contains(got, `<img height="100" src=`) || !strings.Contains(got, `width="150"`) {
		t.Errorf("a width needs the height that goes with it: %s", got)
	}
	if got := published(newAssetExtractor(t.TempDir()), `<svg><style>text { fill: red }</style></svg><img `+src+`>`); !strings.Contains(got, `width="300"`) {
		t.Errorf("a drawing's own style must not leave the page's images without a size: %s", got)
	}
	// A share of the column, as an attribute or a style, needs the proportions.
	for html, want := range map[string]string{
		`<img ` + src + ` width="50%">`:                        `<img style="aspect-ratio:auto 300 / 200" src=`,
		`<img style="width: 50%; margin: 0 auto" ` + src + `>`: `<img style="aspect-ratio:auto 300 / 200;width: 50%; margin: 0 auto" src=`,
		`<img style='width:120px' ` + src + `>`:                `<img style="aspect-ratio:auto 300 / 200;width:120px" src=`,
		`<img ` + src + ` style="zoom:50%;" />`:                `<img width="300" height="200" src=`,
	} {
		if got := published(newAssetExtractor(t.TempDir()), html); !strings.Contains(got, want) {
			t.Errorf("%s: got %s, want %s", html[:12], got, want)
		}
	}
	for name, html := range map[string]string{
		"id":           `<img ` + src + ` id="cover">`,
		"height":       `<img height=20 ` + src + `>`,
		"style":        `<img style="max-height:2em" ` + src + `>`,
		"class":        `<img ` + src + ` class="wide">`,
		"page style":   `<style>.a > * { max-height: 2em }</style><img ` + src + `>`,
		"picture":      `<picture><source srcset="b.webp"><img ` + src + `></picture>`,
		"other source": `<img src="https://example.com/a.png">`,
	} {
		if got := published(newAssetExtractor(t.TempDir()), html); strings.Contains(got, `width="300"`) || strings.Contains(got, "aspect-ratio") {
			t.Errorf("%s: the author's tag was changed: %s", name, got)
		}
	}
	styled := newAssetExtractor(t.TempDir())
	styled.imagesStyled = true
	if got := published(styled, `<img `+src+`>`); strings.Contains(got, "width=") {
		t.Errorf("custom image CSS must keep the tag as written: %s", got)
	}
}
