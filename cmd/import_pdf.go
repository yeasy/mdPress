package cmd

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/yeasy/mdpress/internal/pdfimport"
)

// importPDF keeps the original page numbers, even when a page is blank.
// Use generated filenames so neither PDF metadata nor page text becomes a path.
func importPDF(ctx context.Context, source string, assets *importAssets) (*importedBook, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	data, err := readLocalDocument(source, pdfimport.MaxBytes)
	if err != nil {
		return nil, fmt.Errorf("could not read PDF %q: %w", source, err)
	}
	pages, err := pdfimport.Extract(ctx, data)
	if err != nil {
		return nil, fmt.Errorf("could not import %q: %w", source, err)
	}
	name := filepath.Base(source)
	title := strings.Join(strings.Fields(strings.TrimSuffix(name, filepath.Ext(name))), " ")
	if title == "" {
		title = "PDF"
	}
	book := &importedBook{title: title}
	width := max(2, len(strconv.Itoa(len(pages))))
	var skipped []string
	usedOCR := false
	for _, page := range pages {
		body := strings.TrimSpace(page.Markdown)
		if body == "" {
			skipped = append(skipped, strconv.Itoa(page.Number))
			continue
		}
		usedOCR = usedOCR || page.OCR
		heading := "Page " + strconv.Itoa(page.Number)
		book.chapters = append(book.chapters, importedChapter{
			title:    heading,
			file:     fmt.Sprintf("%0*d-page-%d.md", width, page.Number, page.Number),
			markdown: "# " + heading + "\n\n" + body + "\n",
		})
	}
	if len(book.chapters) == 0 {
		return nil, fmt.Errorf("%q: %w", source, pdfimport.ErrNoText)
	}
	if len(skipped) > 0 {
		assets.warn("%q: skipped pages with no readable text (%s). For scans, check Tesseract and its language data.",
			name, strings.Join(skipped, ", "))
	}
	if usedOCR {
		assets.warn("%q: some text was recognized with OCR. Check it against the original PDF.", name)
	}
	return book, nil
}
