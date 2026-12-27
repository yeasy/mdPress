package cmd

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type epubFixtureEntry struct {
	name string
	body string
	mode os.FileMode
}

func epubFixture(entries ...epubFixtureEntry) []epubFixtureEntry {
	return append([]epubFixtureEntry{
		{name: "mimetype", body: "application/epub+zip"},
		{name: "META-INF/container.xml", body: `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`},
		{name: "OPS/book.opf", body: `<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
	<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title> Fixture Book </dc:title><dc:creator>An Author</dc:creator></metadata>
	<manifest>
		<item id="nav" href="toc.xhtml" media-type="application/xhtml+xml" properties="nav"/>
		<item id="one" href="text/one.xhtml" media-type="application/xhtml+xml"/>
		<item id="appendix" href="text/a.xhtml" media-type="application/xhtml+xml"/>
		<item id="two" href="text/Two%20Notes.xhtml" media-type="application/xhtml+xml"/>
		<item id="css" href="../assets/theme.css" media-type="text/css"/>
		<item id="script" href="../assets/book.js" media-type="text/javascript"/>
	</manifest><spine page-progression-direction="rtl">
		<itemref idref="one"/><itemref idref="appendix" linear="no"/><itemref idref="two"/>
	</spine></package>`},
		{name: "OPS/toc.xhtml", body: `<html xmlns:epub="http://www.idpf.org/2007/ops"><body>
	<nav epub:type="landmarks"><ol><li><a href="text/one.xhtml">Start</a></li></ol></nav>
	<nav epub:type="toc"><ol><li><span>Part I</span><ol>
		<li><a href="text/one.xhtml#topic">Section first</a></li>
		<li><a href="text/one.xhtml">First <em>Chapter</em></a></li>
		<li><a href="text/Two%20Notes.xhtml#%E5%9B%BD">Second</a></li>
		<li><a href="https://example.com">Remote</a></li>
		<li><a href="../../outside.xhtml">Outside</a></li>
	</ol></li></ol></nav></body></html>`},
		{name: "OPS/text/one.xhtml", body: `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body><p>One</p></body></html>`},
		{name: "OPS/text/Two Notes.xhtml", body: `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Two</title></head><body><p>Two</p></body></html>`},
		{name: "OPS/text/a.xhtml", body: `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Appendix</title></head><body><p>Appendix</p></body></html>`},
		{name: "assets/theme.css", body: "p { color: green }"},
		{name: "assets/book.js", body: "/* not a renderable resource */"},
	}, entries...)
}

func writeEPUBFixture(t *testing.T, entries []epubFixtureEntry) (string, string) {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "fixture.epub")
	output := filepath.Join(dir, "extracted")
	if err := os.Mkdir(output, 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Deflate}
		if entry.name == "mimetype" {
			header.Method = zip.Store
		}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		}
		part, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return source, output
}

func TestDesktopEPUBSpineContentsAndAssets(t *testing.T) {
	source, output := writeEPUBFixture(t, epubFixture())
	book, err := openDesktopEPUB(context.Background(), source, output)
	if err != nil {
		t.Fatal(err)
	}
	if book.Title != "Fixture Book" || book.Author != "An Author" || book.Direction != "rtl" || len(book.Identity) != 64 {
		t.Fatalf("unexpected EPUB metadata: %+v", book)
	}
	if expected := []epubReadingChapter{
		{Path: "OPS/text/one.xhtml", Title: "First Chapter", Linear: true},
		{Path: "OPS/text/a.xhtml", Title: "Appendix", Linear: false},
		{Path: "OPS/text/Two Notes.xhtml", Title: "Second", Linear: true},
	}; !reflect.DeepEqual(book.Chapters, expected) {
		t.Fatalf("spine: %+v", book.Chapters)
	}
	if expected := []epubTOCEntry{
		{Title: "Part I"},
		{Title: "Section first", Path: "OPS/text/one.xhtml", Fragment: "topic", Depth: 1},
		{Title: "First Chapter", Path: "OPS/text/one.xhtml", Depth: 1},
		{Title: "Second", Path: "OPS/text/Two Notes.xhtml", Fragment: "国", Depth: 1},
	}; !reflect.DeepEqual(book.Contents, expected) {
		t.Fatalf("navigation: %+v", book.Contents)
	}
	if data, err := os.ReadFile(filepath.Join(output, "assets/theme.css")); err != nil || string(data) != "p { color: green }" {
		t.Fatalf("local stylesheet: %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(output, "assets/book.js")); !os.IsNotExist(err) {
		t.Fatalf("archive script must not be extracted: %v", err)
	}

	// The identity follows untouched book bytes even after the file is moved.
	moved := filepath.Join(t.TempDir(), "renamed.epub")
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, data, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := openDesktopEPUB(context.Background(), moved, t.TempDir())
	if err != nil || reopened.Identity != book.Identity {
		t.Fatalf("relocated book failed to match identity: %+v, %v", reopened, err)
	}
}

func TestDesktopEPUBMixedLayout(t *testing.T) {
	for _, fixed := range []bool{false, true} {
		entries := epubFixture()
		entries[2].body = strings.NewReplacer(
			`<itemref idref="one"`, `<itemref idref="one" properties="page-spread-left rendition:layout-pre-paginated"`,
			`<itemref idref="two"`, `<itemref idref="two" properties="rendition:layout-reflowable"`,
		).Replace(entries[2].body)
		if fixed {
			entries[2].body = strings.Replace(entries[2].body, "</metadata>",
				`<meta property="rendition:layout"> pre-paginated </meta></metadata>`, 1)
		}
		source, output := writeEPUBFixture(t, entries)
		book, err := openDesktopEPUB(context.Background(), source, output)
		if err != nil {
			t.Fatal(err)
		}
		if len(book.Chapters) != 3 || !book.Chapters[0].FixedLayout || book.Chapters[1].FixedLayout != fixed || book.Chapters[2].FixedLayout {
			t.Errorf("fixed default %t: %+v", fixed, book.Chapters)
		}
	}
}

func TestDesktopEPUBReadsLegacyNCX(t *testing.T) {
	entries := epubFixture(epubFixtureEntry{
		name: "OPS/toc.ncx",
		body: `<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/"><navMap>
	<navPoint id="n1"><navLabel><text>Legacy chapter</text></navLabel><content src="text/one.xhtml"/>
	<navPoint id="n2"><navLabel><text>Nested section</text></navLabel><content src="text/one.xhtml#more"/></navPoint>
	</navPoint></navMap></ncx>`,
	})
	entries[2].body = `<package xmlns="http://www.idpf.org/2007/opf" version="2.0">
	<metadata/><manifest><item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>
	<item id="one" href="text/one.xhtml" media-type="application/xhtml+xml"/></manifest>
	<spine toc="ncx"><itemref idref="one"/></spine></package>`
	source, output := writeEPUBFixture(t, entries)
	book, err := openDesktopEPUB(context.Background(), source, output)
	if err != nil {
		t.Fatal(err)
	}
	if len(book.Contents) != 2 || book.Contents[1].Depth != 1 || book.Contents[1].Fragment != "more" ||
		book.Chapters[0].Title != "Legacy chapter" {
		t.Fatalf("unexpected legacy table of contents: %+v", book)
	}
}

func TestDesktopEPUBRejectsUnsafeArchive(t *testing.T) {
	tests := []struct {
		entry epubFixtureEntry
		want  string
	}{
		{epubFixtureEntry{name: "../outside.xhtml"}, "unsafe"},
		{epubFixtureEntry{name: "/outside.xhtml"}, "unsafe"},
		{epubFixtureEntry{name: "OPS\\outside.xhtml"}, "unsafe"},
		{epubFixtureEntry{name: "OPS/linked.xhtml", body: "../../outside", mode: os.ModeSymlink | 0o777}, "unsafe"},
		{epubFixtureEntry{name: "ops/alternative.xhtml"}, "conflicting"},
		{epubFixtureEntry{name: "OPS/text/one.xhtml"}, "duplicate"},
		{epubFixtureEntry{name: "OPS/text"}, "duplicate"},
		{epubFixtureEntry{name: "META-INF/encryption.xml", body: "<encryption/>"}, "encryption"},
	}
	for _, tt := range tests {
		t.Run(tt.entry.name, func(t *testing.T) {
			source, output := writeEPUBFixture(t, epubFixture(tt.entry))
			_, err := openDesktopEPUB(context.Background(), source, output)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("wanted %q error, got %v", tt.want, err)
			}
			if entries, err := os.ReadDir(output); err != nil || len(entries) > 0 {
				t.Fatalf("rejected ZIP wrote output: %v, %v", entries, err)
			}
		})
	}
}

func TestDesktopEPUBRejectsDeclaredOversizedEntry(t *testing.T) {
	file := &zip.File{FileHeader: zip.FileHeader{Name: "image.jpg", UncompressedSize64: maxEPUBFile + 1}}
	if _, err := epubMembers([]*zip.File{file}); err == nil || !strings.Contains(err.Error(), "size limit") {
		t.Fatalf("wanted oversized ZIP entry error, got %v", err)
	}
}
