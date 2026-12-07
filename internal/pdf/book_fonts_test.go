package pdf

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
)

func TestFontServerWithBookFonts(t *testing.T) {
	enabled := NewGenerator(WithBookFonts())
	srv, err := newFontServer("<html></html>", "", "", enabled.bookFonts, "")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	const fontName = "source-serif-4.woff2"
	code, header, body := fetch(t, srv.baseURL+bookFontURLPrefix+fontName, "")
	if code != http.StatusOK || header.Get("Content-Type") != "font/woff2" ||
		!strings.HasPrefix(body, "wOF2") {
		t.Fatalf("serving font: status %d, content type %q, WOFF2 header %t",
			code, header.Get("Content-Type"), strings.HasPrefix(body, "wOF2"))
	}
	for _, name := range []string{"", "missing.woff2", "OFL.txt", "nested%2F" + fontName} {
		if code, _, _ := fetch(t, srv.baseURL+bookFontURLPrefix+name, ""); code != http.StatusNotFound {
			t.Errorf("font request %q: status %d, want 404", name, code)
		}
	}

	disabled := NewGenerator()
	unconfigured, err := newFontServer("<html></html>", "", "", disabled.bookFonts, "")
	if err != nil {
		t.Fatal(err)
	}
	defer unconfigured.Close()
	if code, _, _ := fetch(t, unconfigured.baseURL+bookFontURLPrefix+fontName, ""); code != http.StatusNotFound {
		t.Errorf("unconfigured server: status %d, want 404", code)
	}
}

func TestInlineBookFontURLs(t *testing.T) {
	const fontName = "source-serif-4.woff2"
	const original = `src:url("` + bookFontURLPrefix + fontName + `")`
	const start = `src:url("data:font/woff2;base64,`
	const end = `")`
	got := inlineBookFontURLs(original)
	if !strings.HasPrefix(got, start) || !strings.HasSuffix(got, end) {
		t.Fatal("bundled URL was not replaced with a WOFF2 data URI")
	}
	data, err := base64.StdEncoding.DecodeString(got[len(start) : len(got)-len(end)])
	if err != nil {
		t.Fatal(err)
	}
	want, err := bundledBookFonts.ReadFile("fonts/" + fontName)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, want) {
		t.Fatal("inline WOFF2 data differs from the bundled file")
	}

	const other = `url("` + AssetURLPrefix + fontName + `") url("` +
		bookFontURLPrefix + `missing.woff2")`
	if got := inlineBookFontURLs(other); got != other {
		t.Fatal("URLs for fonts outside the bundle changed")
	}
}
