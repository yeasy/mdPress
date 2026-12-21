package kb

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func docxFixture(t *testing.T, name string, content string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, err := z.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestOfficeTextDOCX(t *testing.T) {
	const doc = `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:r><w:t>Hello &amp; </w:t></w:r><w:r><w:t>世界</w:t><w:tab/><w:t>tab</w:t></w:r></w:p>
<w:p><w:del><w:r><w:t>deleted</w:t></w:r></w:del><w:r><w:instrText>private</w:instrText>
<w:t>Line 1</w:t><w:br/><w:t>Line 2</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Cell</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
</w:body></w:document>`
	got, err := OfficeText(t.Context(), ".docx", docxFixture(t, "word/document.xml", doc))
	if err != nil || got != "Hello & 世界\ttab\n\nLine 1\nLine 2\n\n| Cell |\n| --- |" {
		t.Fatalf("DOCX = %q, %v", got, err)
	}
}

func TestOfficeTextRTF(t *testing.T) {
	for doc, want := range map[string]string{
		`{\rtf1\ansi{\fonttbl{\f0 Arial;}}{\*\metadata hidden}{\info\title hidden}Hello {\b world}\par next\tab item}`: "Hello world\nnext\titem",
		`{\rtf1 {\pict\bin4 {}{} }before {\field{\*\fldinst hidden}{\fldrslt link}}{\v private} after}`:                "before link after",
		`{\rtf1\ansi\ansicpg1252 Caf\'e9 \{hi\} \\}`:                                                                   "Café {hi} \\",
		`{\rtf1\ansi\ansicpg936 \'d6\'d0\'ce\'c4}`:                                                                     "中文",
		`{\rtf1\uc1\u20013?{\uc2\u25991\'ce\'c4}\u-10179?\u-8704?}`:                                                    "中文😀",
	} {
		got, err := OfficeText(t.Context(), ".rtf", []byte(doc))
		if err != nil || got != want {
			t.Errorf("%q -> %q, %v, want %q", doc, got, err, want)
		}
	}
}

func TestOfficeTextRejectsInvalid(t *testing.T) {
	for _, tc := range []struct {
		ext  string
		data []byte
	}{
		{".doc", nil},
		{".docx", []byte("not a ZIP")},
		{".docx", docxFixture(t, "other.xml", "<document/>")},
		{".docx", docxFixture(t, "word/document.xml", "<document>")},
		{".docx", docxFixture(t, "word/document.xml", "<document>"+strings.Repeat("a", 2<<20)+"</document>")},
		{".rtf", []byte("plain text")},
		{".rtf", []byte(`{\rtf1 missing brace`)},
		{".rtf", []byte(`{\rtf1\bin12345 value}`)},
		{".rtf", []byte(`{\rtf1 bad\'xx}`)},
	} {
		if _, err := OfficeText(t.Context(), tc.ext, tc.data); err == nil {
			t.Errorf("accepted malformed %s (%d bytes)", tc.ext, len(tc.data))
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := OfficeText(ctx, ".docx", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
}

func TestOfficeTextDOCXStructure(t *testing.T) {
	const doc = `<w:document xmlns:w="urn:word"><w:body>
<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Architecture Plan</w:t></w:r></w:p>
<w:p><w:pStyle w:val="标题 2"/><w:t>数据来源</w:t></w:p>
<w:p><w:numPr/><w:t>Keep </w:t><w:del><w:t>removed</w:t></w:del><w:ins><w:t>revision</w:t></w:ins></w:p>
<w:tbl>
<w:tr><w:tc><w:p><w:t>Module</w:t></w:p></w:tc><w:tc><w:p><w:t>Role</w:t></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:t>Index|Docs</w:t></w:p></w:tc><w:tc><w:p><w:t>Full text</w:t></w:p><w:p><w:t>FTS5</w:t></w:p></w:tc></w:tr>
</w:tbl>
</w:body></w:document>`
	got, err := OfficeText(t.Context(), ".docx", docxFixture(t, "word/document.xml", doc))
	want := "# Architecture Plan\n\n## 数据来源\n\n- Keep revision\n\n| Module | Role |\n| --- | --- |\n| Index\\|Docs | Full text FTS5 |"
	if err != nil || got != want {
		t.Fatalf("DOCX structure = %q, %v", got, err)
	}
}
