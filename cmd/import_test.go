package cmd

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"
)

// A 1×1 transparent PNG.
var importTestPNG, _ = base64.StdEncoding.DecodeString(
	"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

func importTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/one", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html lang="en"><head><title>Part One - Example Site</title>
<meta name="author" content="Ada"><meta name="description" content="The first part."></head><body>
<nav><a href="/">Home</a> <a href="/about">About</a></nav>
<article><h1>Part One</h1>
<p>This is the first part of the series, long enough to be the article that readers want to keep.</p>
<p><img src="/pic.png" alt="A picture"> See <a href="/two#details">the details</a> and <a href="#end">the end</a>.</p>
<h2 id="end">End</h2><p>Closing words of the first part, with a <a href="/missing.png">broken image link</a>.</p>
<p><img src="/missing.png" alt="gone"></p>
</article><footer>Copyright</footer></body></html>`))
	})
	mux.HandleFunc("/two", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>Part Two</title></head><body><main>
<h1>Part Two</h1><p>The second part continues the story with enough words to be chosen as content.</p>
<h2 id="details">Details</h2><p>Here are the details, which the first part links to by fragment.</p>
<p><img src="/pic.png" alt="Same picture"></p></main></body></html>`))
	})
	mux.HandleFunc("/pic.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(importTestPNG)
	})
	mux.HandleFunc("/missing.png", http.NotFound)
	mux.HandleFunc("/data.pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4"))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func readImported(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestImportWebPages(t *testing.T) {
	server := importTestServer(t)
	output := filepath.Join(t.TempDir(), "series")
	result, err := runImport(context.Background(), []string{server.URL + "/one", server.URL + "/two"},
		importOptions{output: output, images: true, client: server.Client(), now: time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if result.Chapters != 2 || result.Images != 1 || result.Output != output {
		t.Fatalf("result = %+v", result)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "missing.png") {
		t.Fatalf("warnings = %q", result.Warnings)
	}
	summary := readImported(t, filepath.Join(output, "SUMMARY.md"))
	if !strings.Contains(summary, "* [Part One](01-part-one.md)") || !strings.Contains(summary, "* [Part Two](02-part-two.md)") {
		t.Fatalf("SUMMARY.md = %s", summary)
	}
	one := readImported(t, filepath.Join(output, "01-part-one.md"))
	for _, want := range []string{
		"title: \"Part One\"", "author: \"Ada\"", "source: \"" + server.URL + "/one\"",
		"# Part One\n\nThis is the first part",
		"](images/",
		"[the details](02-part-two.md#details)",
		"[the end](#end)",
		"## End {#end}",
	} {
		if !strings.Contains(one, want) {
			t.Errorf("chapter one lacks %q:\n%s", want, one)
		}
	}
	// An image that could not be saved links to the original.
	if !strings.Contains(one, "![gone]("+server.URL+"/missing.png)") {
		t.Errorf("unsaved image lost its original address:\n%s", one)
	}
	for _, unwanted := range []string{"Home", "Copyright", "# Part One\n\n## Part One"} {
		if strings.Contains(one, unwanted) {
			t.Errorf("chapter one contains %q:\n%s", unwanted, one)
		}
	}
	two := readImported(t, filepath.Join(output, "02-part-two.md"))
	if !strings.Contains(two, "## Details {#details}") {
		t.Errorf("chapter two keeps no targeted heading ID:\n%s", two)
	}
	config := readImported(t, filepath.Join(output, "book.yaml"))
	if !strings.Contains(config, "allow_html: false") || !strings.Contains(config, "2026-12-05") ||
		!strings.Contains(config, "language: en") {
		t.Fatalf("book.yaml = %s", config)
	}
	entries, _ := os.ReadDir(filepath.Dir(output))
	if len(entries) != 1 {
		t.Fatalf("staging folder left behind: %v", entries)
	}
}

func TestImportNamesFolderAfterTitle(t *testing.T) {
	server := importTestServer(t)
	dir := t.TempDir()
	t.Chdir(dir)
	result, err := runImport(context.Background(), []string{server.URL + "/two"},
		importOptions{images: false, client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(result.Output) != "part-two" {
		t.Fatalf("output = %s", result.Output)
	}
	chapter := readImported(t, filepath.Join(result.Output, "01-part-two.md"))
	if !strings.Contains(chapter, "]("+server.URL+"/pic.png)") {
		t.Fatalf("--no-images should keep remote images:\n%s", chapter)
	}
	again, err := runImport(context.Background(), []string{server.URL + "/two"},
		importOptions{images: false, client: server.Client()})
	if err != nil || filepath.Base(again.Output) != "part-two-2" {
		t.Fatalf("second import = %+v, %v", again, err)
	}
}

func TestImportRejectsUnsupportedSources(t *testing.T) {
	server := importTestServer(t)
	dir := t.TempDir()
	occupied := filepath.Join(dir, "occupied")
	if err := os.MkdirAll(occupied, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(occupied, "keep.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		sources []string
		output  string
		want    string
	}{
		{[]string{"book.pdf"}, filepath.Join(dir, "a"), "PDF"},
		{[]string{"notes.txt"}, filepath.Join(dir, "b"), "not a web address"},
		{[]string{server.URL + "/one"}, occupied, "not empty"},
		{[]string{server.URL + "/data.pdf"}, filepath.Join(dir, "d"), "not a web page"},
	}
	for _, tc := range cases {
		_, err := runImport(context.Background(), tc.sources, importOptions{output: tc.output, client: server.Client()})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("import %v: err = %v, want %q", tc.sources, err, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(occupied, "keep.md")); err != nil {
		t.Fatal("an occupied folder was changed")
	}
}

func TestImportLocalHTMLCopiesImages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), importTestPNG, 0o644); err != nil {
		t.Fatal(err)
	}
	page := `<html><head><title>Saved Page</title></head><body><p>Saved text with an image that is long enough to keep.</p>
<p><img src="pic.png" alt="local"></p></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "saved.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := runImport(context.Background(), []string{filepath.Join(dir, "saved.html")},
		importOptions{output: filepath.Join(dir, "book"), images: true})
	if err != nil {
		t.Fatal(err)
	}
	chapter := readImported(t, filepath.Join(result.Output, "01-saved-page.md"))
	if result.Images != 1 || !strings.Contains(chapter, "![local](images/") || strings.Contains(chapter, "source:") {
		t.Fatalf("result = %+v, chapter:\n%s", result, chapter)
	}
}

func TestFileURLPathRoundTrip(t *testing.T) {
	file := filepath.Join(t.TempDir(), "saved.html")
	base := &url.URL{Scheme: "file", Path: fileURLPath(file)}
	image, err := base.Parse("images/pic.png")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(filepath.Dir(file), "images", "pic.png")
	if got := pathFromFileURL(image.Path); got != want {
		t.Fatalf("pathFromFileURL(%q) = %q, want %q", image.Path, got, want)
	}
}

func writeImportTestEPUB(t *testing.T, name string) {
	t.Helper()
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	add := func(name, content string, method uint16) {
		writer, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	add("mimetype", "application/epub+zip", zip.Store)
	add("META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
<rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`, zip.Deflate)
	add("OEBPS/content.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0">
<metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Test Novel</dc:title><dc:creator>Lin</dc:creator><dc:language>zh</dc:language></metadata>
<manifest>
<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>
<item id="cover" href="cover.xhtml" media-type="application/xhtml+xml"/>
<item id="c1" href="text/discovery.xhtml" media-type="application/xhtml+xml"/>
<item id="c2" href="text/ch2.xhtml" media-type="application/xhtml+xml"/>
<item id="img" href="images/pic.png" media-type="image/png" properties="cover-image"/>
</manifest>
<spine><itemref idref="cover"/><itemref idref="c1"/><itemref idref="c2"/></spine></package>`, zip.Deflate)
	add("OEBPS/nav.xhtml", `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><body>
<nav epub:type="toc"><ol><li><a href="cover.xhtml">Cover</a></li><li><span>第一部</span><ol>
<li><a href="text/discovery.xhtml">第一章</a></li><li><a href="text/ch2.xhtml">第二章</a></li></ol></li></ol></nav></body></html>`, zip.Deflate)
	add("OEBPS/cover.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><img src="images/pic.png" alt="cover"/></body></html>`, zip.Deflate)
	// The first chapter's filename contains "cover". Only the preceding
	// image-only cover should be replaced by the book's cover image.
	add("OEBPS/text/discovery.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><h2>第一章</h2>
<p>开头的段落。<a href="ch2.xhtml#scene">跳到场景</a>，或<a href="ch2.xhtml#note">看注释</a>。</p>
<p><img src="../images/pic.png" alt="插图"/></p></body></html>`, zip.Deflate)
	add("OEBPS/text/ch2.xhtml", `<html xmlns="http://www.w3.org/1999/xhtml"><body><h2>第二章</h2>
<h3 id="scene">场景</h3><p id="note">第二章的正文。</p></body></html>`, zip.Deflate)
	add("OEBPS/images/pic.png", string(importTestPNG), zip.Store)
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImportEPUB(t *testing.T) {
	dir := t.TempDir()
	epub := filepath.Join(dir, "novel.epub")
	writeImportTestEPUB(t, epub)
	result, err := runImport(context.Background(), []string{epub}, importOptions{output: filepath.Join(dir, "novel"), images: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Chapters != 2 || result.Title != "Test Novel" || len(result.Warnings) != 0 {
		t.Fatalf("result = %+v", result)
	}
	summary := readImported(t, filepath.Join(result.Output, "SUMMARY.md"))
	if want := "# Summary\n\n## 第一部\n\n* [第一章](01-第一章.md)\n* [第二章](02-第二章.md)\n"; summary != want {
		t.Fatalf("SUMMARY.md = %q, want %q", summary, want)
	}
	one := readImported(t, filepath.Join(result.Output, "01-第一章.md"))
	for _, want := range []string{"# 第一章", "[跳到场景](02-第二章.md#scene)", "[看注释](02-第二章.md)", "![插图](images/"} {
		if !strings.Contains(one, want) {
			t.Errorf("chapter one lacks %q:\n%s", want, one)
		}
	}
	two := readImported(t, filepath.Join(result.Output, "02-第二章.md"))
	if !strings.Contains(two, "# 第二章\n\n## 场景 {#scene}") {
		t.Errorf("chapter two headings:\n%s", two)
	}
	config := readImported(t, filepath.Join(result.Output, "book.yaml"))
	if !strings.Contains(config, "author: Lin") || !strings.Contains(config, "language: zh") ||
		!strings.Contains(config, "image: images/") {
		t.Fatalf("book.yaml = %s", config)
	}
}

func TestEPUBCoverPage(t *testing.T) {
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`<body epub:type="frontmatter cover"><h1>Title</h1></body>`, true},
		{`<body> <section epub:type="cover"><h1>Title</h1><p>Author</p></section> </body>`, true},
		{`<body><div><img src="../images/front.png"></div></body>`, true},
		{`<body><svg><image xlink:href="../images/front.png"/></svg></body>`, true},
		{`<body><img src="../images/map.png"></body>`, false},
		{`<body><img role="doc-cover" src="../images/front.png"><p>Chapter one</p></body>`, false},
		{`<body><h1>Cover crops</h1><p>Chapter one</p></body>`, false},
	} {
		doc, err := html.Parse(strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if got := isEPUBCoverPage(epubBody(doc), "text/cover.xhtml", "images/front.png"); got != tc.want {
			t.Errorf("cover detection for %s = %t, want %t", tc.body, got, tc.want)
		}
	}
}

func TestImportCollection(t *testing.T) {
	dir := t.TempDir()
	epub := filepath.Join(dir, "novel.epub")
	writeImportTestEPUB(t, epub)
	page := func(name, part, title string) string {
		file := filepath.Join(dir, name)
		html := `<html><head><title>` + title + `</title><meta name="mdpress:part" content="` + part + `"></head>` +
			`<body><h1>` + title + `</h1><p>Text of ` + title + ` that is long enough to be kept as the article.</p></body></html>`
		if err := os.WriteFile(file, []byte(html), 0o644); err != nil {
			t.Fatal(err)
		}
		return file
	}
	sources := []string{page("a1.html", "Report", "Findings"), page("a2.html", "Report", "Methods"), epub,
		page("b.html", "", "Loose Note"), epub}
	result, err := runImport(context.Background(), sources, importOptions{output: filepath.Join(dir, "reading"), images: true, title: "Reading"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Chapters != 7 || result.Title != "Reading" || result.Images != 1 {
		t.Fatalf("result = %+v", result)
	}
	summary := readImported(t, filepath.Join(result.Output, "SUMMARY.md"))
	want := "# Summary\n\n## Report\n\n* [Findings](01-findings.md)\n* [Methods](02-methods.md)\n\n" +
		"## Test Novel · 第一部\n\n* [第一章](test-novel/01-第一章.md)\n* [第二章](test-novel/02-第二章.md)\n\n---\n\n" +
		"* [Loose Note](03-loose-note.md)\n\n" +
		"## Test Novel · 第一部\n\n* [第一章](test-novel-2/01-第一章.md)\n* [第二章](test-novel-2/02-第二章.md)\n"
	if summary != want {
		t.Fatalf("SUMMARY.md = %q, want %q", summary, want)
	}
	one := readImported(t, filepath.Join(result.Output, "test-novel", "01-第一章.md"))
	for _, want := range []string{"[跳到场景](02-第二章.md#scene)", "![插图](../images/"} {
		if !strings.Contains(one, want) {
			t.Errorf("EPUB chapter lacks %q:\n%s", want, one)
		}
	}
	if config := readImported(t, filepath.Join(result.Output, "book.yaml")); strings.Contains(config, "cover:") {
		t.Errorf("a collection took one book's cover:\n%s", config)
	}
}

func TestImportIgnoresPartsOfWebPages(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><title>Page</title><meta name="mdpress:part" content="Injected"></head>` +
			`<body><p>Some text that is long enough to be the article of this page.</p></body></html>`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	result, err := runImport(context.Background(), []string{server.URL + "/a", server.URL + "/b"},
		importOptions{output: filepath.Join(t.TempDir(), "web"), client: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if summary := readImported(t, filepath.Join(result.Output, "SUMMARY.md")); strings.Contains(summary, "Injected") {
		t.Fatalf("SUMMARY.md = %q", summary)
	}
}

func TestImportLocalHTMLReadsLateUTF8(t *testing.T) {
	dir := t.TempDir()
	// The first non-ASCII letters come after the kilobyte the charset package reads.
	page := "<html><head><title>Late</title></head><body><p>" + strings.Repeat("plain text ", 200) +
		"</p><p>“Quotes”, café, and 中文 come later in this page.</p></body></html>"
	if err := os.WriteFile(filepath.Join(dir, "late.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := runImport(context.Background(), []string{filepath.Join(dir, "late.html")}, importOptions{output: filepath.Join(dir, "book")})
	if err != nil {
		t.Fatal(err)
	}
	chapter := readImported(t, filepath.Join(result.Output, "01-late.md"))
	if !strings.Contains(chapter, "“Quotes”, café, and 中文") {
		t.Fatalf("text was garbled:\n%s", chapter)
	}
}

func TestPlaceImagesTouchesOnlyPlaceholders(t *testing.T) {
	markdown := "```cpp\nauto f = [](){ return 1; };\n```\n\nInline `[](){}` stays.\n\n" +
		"[![gone](mdpress-import-image-0-placeholder)](https://example.com/big)\n\n" +
		"![kept](mdpress-import-image-1-placeholder) and ![remote](mdpress-import-image-2-placeholder)"
	got := placeImages(markdown, map[string]string{
		"mdpress-import-image-0-placeholder": "",
		"mdpress-import-image-1-placeholder": "images/a.png",
		"mdpress-import-image-2-placeholder": "https://example.com/a (1).png",
	}, "../")
	for _, want := range []string{"auto f = [](){ return 1; };", "Inline `[](){}` stays.", "![kept](../images/a.png)",
		"![remote](<https://example.com/a (1).png>)"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "gone") || strings.Contains(got, "example.com/big") || strings.Contains(got, "placeholder") {
		t.Fatalf("the unsaved image or its link stayed:\n%s", got)
	}
}

func TestImportKeepsSamePageLinksUnderBaseHref(t *testing.T) {
	dir := t.TempDir()
	page := `<html><head><title>Guide</title><base href="/"></head><body>
<p>Jump to <a href="#setup">the setup section</a> to begin with enough text here.</p>
<h2 id="setup">Setup</h2><p>Install the tool and run it; this paragraph is long enough to keep.</p></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "guide.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := runImport(context.Background(), []string{filepath.Join(dir, "guide.html")}, importOptions{output: filepath.Join(dir, "book")})
	if err != nil {
		t.Fatal(err)
	}
	chapter := readImported(t, filepath.Join(result.Output, "01-guide.md"))
	if !strings.Contains(chapter, "[the setup section](#setup)") || !strings.Contains(chapter, "{#setup}") {
		t.Fatalf("the same-page link was lost:\n%s", chapter)
	}
}

func TestImportFillsAnEmptyOutputFolder(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "book")
	if err := os.Mkdir(output, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := runImport(context.Background(), []string{filepath.Join(dir, "missing.html")}, importOptions{output: output}); err == nil {
		t.Fatal("importing a missing file succeeded")
	}
	if info, err := os.Stat(output); err != nil || !info.IsDir() {
		t.Fatal("a failed import removed the empty output folder")
	}
	page := `<html><head><title>Kept</title></head><body><p>Text that is long enough to keep as a chapter.</p></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "kept.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := runImport(context.Background(), []string{filepath.Join(dir, "kept.html")}, importOptions{output: output})
	if err != nil {
		t.Fatal(err)
	}
	if result.Output != output {
		t.Fatalf("output = %s, want %s", result.Output, output)
	}
	if _, err := os.Stat(filepath.Join(output, "01-kept.md")); err != nil {
		t.Fatal("the book was not placed in the empty folder")
	}
}

// A page the user names may be on their own network, but a redirect or an
// image the page leads to must not reach a private address.
func TestImportTransportOnlyTrustsNamedHosts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hop" {
			http.Redirect(w, r, strings.Replace(serverURL(r), "127.0.0.1", "localhost", 1)+"/secret", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(server.Close)
	client := &http.Client{Transport: newImportTransport([]string{server.URL + "/page"})}
	get := func(address string) (*http.Response, error) {
		request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, address, nil)
		if err != nil {
			t.Fatal(err)
		}
		return client.Do(request)
	}

	response, err := get(server.URL + "/page")
	if err != nil {
		t.Fatalf("a named host on a private address should be reachable: %v", err)
	}
	_ = response.Body.Close()

	other := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
	if response, err := get(other + "/secret"); err == nil {
		_ = response.Body.Close()
		t.Fatal("a host the page leads to on a private address should be refused")
	}
	if response, err := get(server.URL + "/hop"); err == nil {
		_ = response.Body.Close()
		t.Fatal("a redirect to a private host the user did not name should be refused")
	}
}

func serverURL(r *http.Request) string { return "http://" + r.Host }

func TestImportConfinesLocalImages(t *testing.T) {
	t.Run("CLI", func(t *testing.T) { checkImportLocalImages(t, false) })
	t.Run("desktop", func(t *testing.T) { checkImportLocalImages(t, true) })
}

func checkImportLocalImages(t *testing.T, desktop bool) {
	t.Helper()
	parent := t.TempDir()
	dir := filepath.Join(parent, "pages")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"outside.png", "pages/pic.png", "pages/.private.png"} {
		if err := os.WriteFile(filepath.Join(parent, file), importTestPNG, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	page := filepath.Join(dir, "article.html")
	body := `<title>Saved</title><article><p>Article</p><img src="pic.png" alt="safe">
<img src="../outside.png" alt="outside"><img src=".private.png" alt="hidden">`
	if err := os.Symlink(parent, filepath.Join(dir, "alias")); err == nil {
		body += `<img src="alias/outside.png" alt="linked">`
	}
	writeTestFile(t, page, body+"</article>")
	result, err := runImport(t.Context(), []string{page}, importOptions{
		output: filepath.Join(parent, "result"), images: true, desktopSafe: desktop,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := readImported(t, filepath.Join(result.Output, "01-saved.md"))
	if result.Images != 1 || !strings.Contains(got, "![safe](images/") || strings.Count(got, "![") != 1 || len(result.Warnings) < 2 {
		t.Fatalf("images = %+v, chapter = %q", result, got)
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

func TestImportExplainsUnreachableAddress(t *testing.T) {
	const page = "https://books.example/page"
	for want, cause := range map[string]error{
		"could not find the server books.example. Check the address and your network connection": &net.DNSError{Err: "no such host", Name: "books.example", IsNotFound: true},
		"could not download " + page + ": connection refused":                                    errors.New("connection refused"),
	} {
		_, err := loadImportPage(context.Background(), page, &http.Client{Transport: failingTransport{cause}})
		if err == nil || err.Error() != want {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
