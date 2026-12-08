package pdf

import (
	"strings"
	"testing"
	"time"
)

// threePagePDF is a document with three pages (objects 3, 4 and 5) and an
// /Info dictionary, as WebKit's PDF writer leaves one.
func threePagePDF() []byte {
	data := buildTestPDFObjects(map[int]string{
		1: "<</Type /Catalog\n/Pages 2 0 R>>",
		2: "<</Type /Pages\n/Kids [3 0 R 4 0 R 5 0 R]\n/Count 3>>",
		3: "<</Type /Page\n/Parent 2 0 R>>",
		4: "<</Type /Page\n/Parent 2 0 R>>",
		5: "<</Type /Page\n/Parent 2 0 R>>",
		6: "<</Producer (Quartz PDFContext)>>",
	}, 1)
	return []byte(strings.Replace(string(data), "/Root 1 0 R>>", "/Root 1 0 R\n/Info 6 0 R>>", 1))
}

// outlineObject returns the body of the object num in data's latest revision.
func outlineObject(t *testing.T, data []byte, num int) []byte {
	t.Helper()
	offsets, _, _, ok := resolveXref(data)
	if !ok {
		t.Fatal("the cross-reference table is not readable")
	}
	body, ok := indirectDictBody(data, offsets, num, 0)
	if !ok {
		t.Fatalf("object %d is not readable", num)
	}
	return body
}

func TestAddOutlineNestsHeadingsByLevel(t *testing.T) {
	data, err := AddOutline(threePagePDF(), []OutlineItem{
		{Title: "Preface", Level: 1, Page: 1, X: 56, Y: 790},
		{Title: "Why", Level: 2, Page: 1, X: 56, Y: 600},
		{Title: "How", Level: 3, Page: 2, X: 56, Y: 700},
		{Title: "第一章", Level: 1, Page: 3, X: 56.5, Y: 790.25},
		{Title: "Nowhere", Level: 1, Page: 9},
		{Title: "  ", Level: 1, Page: 2},
	})
	if err != nil {
		t.Fatalf("AddOutline: %v", err)
	}

	_, trailer, _, _ := resolveXref(data)
	if size, _ := dictInt(trailer, "Size"); size != 12 {
		t.Fatalf("trailer /Size = %d, want 12 (objects 0-6, the outline root and 4 bookmarks)", size)
	}
	if info, ok := dictRawValue(trailer, "Info"); !ok || string(info) != "6 0 R" {
		t.Fatalf("the update must keep the /Info reference, got %q", info)
	}
	catalog := outlineObject(t, data, 1)
	if ref, ok := dictRawValue(catalog, "Outlines"); !ok || string(ref) != "7 0 R" {
		t.Fatalf("the catalog must point at the outline, got %s", catalog)
	}
	if pages, _ := dictRawValue(catalog, "Pages"); string(pages) != "2 0 R" {
		t.Fatalf("the catalog must keep its pages, got %s", catalog)
	}

	root := string(outlineObject(t, data, 7))
	for _, want := range []string{"/Type /Outlines", "/First 8 0 R", "/Last 11 0 R", "/Count 2"} {
		if !strings.Contains(root, want) {
			t.Errorf("outline root %q lacks %q", root, want)
		}
	}
	preface := string(outlineObject(t, data, 8))
	for _, want := range []string{"/Title (Preface)", "/Parent 7 0 R", "/Next 11 0 R", "/First 9 0 R", "/Last 9 0 R", "/Count -1", "/Dest [3 0 R /XYZ 56.00 790.00 null]"} {
		if !strings.Contains(preface, want) {
			t.Errorf("first bookmark %q lacks %q", preface, want)
		}
	}
	how := string(outlineObject(t, data, 10))
	if !strings.Contains(how, "/Parent 9 0 R") || !strings.Contains(how, "/Dest [4 0 R ") {
		t.Errorf("a level-3 heading must nest under the level-2 one before it, got %q", how)
	}
	chapter := string(outlineObject(t, data, 11))
	for _, want := range []string{"/Title <FEFF7B2C4E007AE0>", "/Prev 8 0 R", "/Dest [5 0 R /XYZ 56.50 790.25 null]"} {
		if !strings.Contains(chapter, want) {
			t.Errorf("last bookmark %q lacks %q", chapter, want)
		}
	}

	// The metadata rewrite that follows must still understand the file.
	if _, err := SetDocumentInfo(data, DocumentMetadata{Title: "Book"}, time.Unix(0, 0)); err != nil {
		t.Fatalf("SetDocumentInfo after AddOutline: %v", err)
	}
}

func TestAddOutlineLeavesDocumentsWithoutHeadingsAlone(t *testing.T) {
	original := threePagePDF()
	for _, items := range [][]OutlineItem{nil, {{Title: "Lost", Level: 1, Page: 4}}} {
		data, err := AddOutline(original, items)
		if err != nil || string(data) != string(original) {
			t.Fatalf("AddOutline(%v) changed the document (err %v)", items, err)
		}
	}
	if _, err := AddOutline([]byte("not a pdf"), []OutlineItem{{Title: "A", Level: 1, Page: 1}}); err == nil {
		t.Fatal("an unreadable document must be reported")
	}
}
