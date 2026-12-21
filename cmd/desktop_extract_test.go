package cmd

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopExtractBatchHTMLAndEPUB(t *testing.T) {
	dir := t.TempDir()

	htmlPath := filepath.Join(dir, "article.html")
	htmlContent := `<!doctype html><html lang="zh-CN"><head><title>注意力笔记</title></head><body><article><h1>注意力笔记</h1><p>自注意力机制让序列建模更加高效。</p></article></body></html>`
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0o600); err != nil {
		t.Fatalf("write html: %v", err)
	}

	epubPath := filepath.Join(dir, "sample.epub")
	writeMinimalTestEPUB(t, epubPath)

	outHTML := filepath.Join(dir, "out", "html.md")
	outEPUB := filepath.Join(dir, "out", "epub.md")
	outMissing := filepath.Join(dir, "out", "missing.md")

	req := desktopExtractRequest{
		Items: []desktopExtractItem{
			{ID: "h1", Source: htmlPath, Output: outHTML, Kind: "html"},
			{ID: "e1", Source: epubPath, Output: outEPUB, Kind: "epub"},
			{ID: "m1", Source: filepath.Join(dir, "does-not-exist.html"), Output: outMissing, Kind: "html"},
		},
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	var out bytes.Buffer
	if err := runDesktopExtract(context.Background(), bytes.NewReader(rawReq), &out); err != nil {
		t.Fatalf("runDesktopExtract: %v", err)
	}

	var resp desktopExtractResponse
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if len(resp.Results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(resp.Results))
	}

	if !resp.Results[0].OK || resp.Results[0].Title != "注意力笔记" {
		t.Fatalf("unexpected html result: %+v", resp.Results[0])
	}
	gotHTML, err := os.ReadFile(outHTML)
	if err != nil {
		t.Fatalf("read html output: %v", err)
	}
	if !strings.Contains(string(gotHTML), "自注意力机制让序列建模更加高效") {
		t.Fatalf("unexpected html markdown: %q", string(gotHTML))
	}

	if !resp.Results[1].OK || resp.Results[1].Title != "Test EPUB" {
		t.Fatalf("unexpected epub result: %+v", resp.Results[1])
	}
	gotEPUB, err := os.ReadFile(outEPUB)
	if err != nil {
		t.Fatalf("read epub output: %v", err)
	}
	if !strings.Contains(string(gotEPUB), "First chapter body text") {
		t.Fatalf("unexpected epub markdown: %q", string(gotEPUB))
	}

	if resp.Results[2].OK || resp.Results[2].Error == "" {
		t.Fatalf("expected missing file to fail individually: %+v", resp.Results[2])
	}
}

func writeMinimalTestEPUB(t *testing.T, target string) {
	t.Helper()
	f, err := os.Create(target)
	if err != nil {
		t.Fatalf("create epub: %v", err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	add := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}

	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)
	add("OEBPS/content.opf", `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:identifier id="uid">urn:uuid:12345</dc:identifier>
    <dc:title>Test EPUB</dc:title>
    <dc:language>en</dc:language>
  </metadata>
  <manifest>
    <item id="c1" href="chap1.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine><itemref idref="c1"/></spine>
</package>`)
	add("OEBPS/chap1.xhtml", `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Chapter One</title></head><body><h1>Chapter One</h1><p>First chapter body text for knowledge extraction.</p></body></html>`)

	if err := zw.Close(); err != nil {
		t.Fatalf("close epub zip: %v", err)
	}
}

func TestDesktopExtractPDFAndOffice(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := t.TempDir()
	pdf, docx, rtf := filepath.Join(dir, "notes.PDF"), filepath.Join(dir, "draft.docx"), filepath.Join(dir, "file.rtf")
	writeImportTestPDF(t, pdf, "First", "", "Third")
	var zipData bytes.Buffer
	archive := zip.NewWriter(&zipData)
	entry, err := archive.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(`<document><body><p><r><t>文档内容</t></r></p></body></document>`)); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docx, zipData.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rtf, []byte(`{\rtf1\ansi Formatted \b text\b0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	items := []desktopExtractItem{
		{ID: "pdf", Source: pdf, Output: pdf + ".md"},
		{ID: "docx", Source: docx, Output: docx + ".md"},
		{ID: "rtf", Source: rtf, Output: rtf + ".md", Kind: "rtf"},
		{ID: "bad", Source: rtf, Output: filepath.Join(dir, "bad.md"), Kind: "pdf"},
	}
	raw, err := json.Marshal(desktopExtractRequest{Items: items})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runDesktopExtract(t.Context(), bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var res desktopExtractResponse
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || len(res.Results) != len(items) {
		t.Fatalf("unexpected response %s: %v", out.String(), err)
	}
	for i, want := range []string{"<!-- page 1 -->\n\nFirst\n\n<!-- page 2 -->\n\n<!-- page 3 -->\n\nThird", "文档内容", "Formatted text"} {
		if r := res.Results[i]; !r.OK || (i == 0 && r.Title != "notes") || r.ID != items[i].ID {
			t.Fatalf("unexpected result: %+v", r)
		}
		if got := readImported(t, items[i].Output); strings.TrimSpace(got) != want {
			t.Errorf("extracted %s: %q, want %q", items[i].ID, got, want)
		}
	}
	if r := res.Results[3]; r.OK || r.Error == "" {
		t.Errorf("invalid PDF: %+v", r)
	}
	if _, err := os.Stat(items[3].Output); !os.IsNotExist(err) {
		t.Errorf("unexpected output for invalid PDF: %v", err)
	}
}
