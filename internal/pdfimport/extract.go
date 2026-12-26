// Package pdfimport extracts searchable text and editable Markdown from PDFs.
// It uses the same embedded PDFium module on every host, without cgo.
package pdfimport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/klippa-app/go-pdfium"
	pdferr "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// MaxBytes lets callers bound file reads before allocating a PDF buffer.
const MaxBytes = 128 << 20

const (
	maxPages     = 2000
	maxText      = 16 << 20
	maxPageChars = 256 << 10
)

var (
	ErrInvalid  = errors.New("invalid or unreadable PDF")
	ErrPassword = errors.New("password-protected PDF: supply an unlocked copy")
	ErrNoText   = errors.New("PDF contains no readable text: for scans, install Tesseract and the appropriate language data")
)

// Page carries the original 1-based page number, even for a blank page.
type Page struct {
	Number   int
	Text     string
	Markdown string
	OCR      bool
}

// Share compiled code only. Every document gets fresh linear memory and an
// empty virtual filesystem so a PDF cannot read neighboring files.
var compiled = wazero.NewCompilationCache()

// The indexer and CLI can both submit work to a long-running server. Keep
// the WASM memory budget per process, including during cold compilation.
var active = make(chan struct{}, 1)

// Extract reads the text layer first, then tries local OCR on textless pages.
func Extract(ctx context.Context, data []byte) ([]Page, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, fmt.Errorf("PDF exceeds %d MiB", MaxBytes>>20)
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	select {
	case active <- struct{}{}:
		defer func() { <-active }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	runtime := wazero.NewRuntimeConfig().
		WithCompilationCache(compiled).
		WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
		WithMemoryLimitPages(8192). // 512 MiB at 64 KiB per page
		WithCloseOnContextDone(true)
	pool, err := webassembly.Init(webassembly.Config{
		Context: ctx, MaxTotal: 1, RuntimeConfig: runtime,
		FSConfig: wazero.NewFSConfig(), Stdout: io.Discard, Stderr: io.Discard,
	})
	if err != nil {
		return nil, fmt.Errorf("start PDF engine: %w", err)
	}
	defer pool.Close()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	worker, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("start PDF worker: %w", err)
	}
	defer worker.Close()
	pages, err := extractPages(ctx, worker, data)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return pages, err
}

func extractPages(ctx context.Context, worker pdfium.Pdfium, data []byte) ([]Page, error) {
	doc, err := worker.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		if errors.Is(err, pdferr.ErrPassword) || errors.Is(err, pdferr.ErrSecurity) {
			return nil, ErrPassword
		}
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	defer worker.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	count, err := worker.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, fmt.Errorf("count PDF pages: %w", err)
	}
	if count.PageCount < 1 {
		return nil, ErrInvalid
	}
	if count.PageCount > maxPages {
		return nil, fmt.Errorf("PDF exceeds %d pages", maxPages)
	}
	pages := make([]Page, count.PageCount)
	var total int
	var ocrErr error
	for i := range pages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		page := requests.Page{ByIndex: &requests.PageByIndex{Document: doc.Document, Index: i}}
		p, err := readText(worker, page)
		if err != nil {
			return nil, fmt.Errorf("PDF page %d: %w", i+1, err)
		}
		if p.Text == "" {
			// An unusable OCR installation must not discard the text layer
			// on other pages. Callers report the skipped page numbers.
			raw, err := recognize(ctx, worker, page)
			if err != nil && ocrErr == nil {
				ocrErr = fmt.Errorf("PDF page %d: %w", i+1, err)
			}
			if raw != "" {
				p = layout(raw, nil, "")
				p.OCR = p.Text != ""
			}
		}
		total += len(p.Text)
		if total > maxText {
			return nil, fmt.Errorf("PDF text exceeds %d MiB", maxText>>20)
		}
		p.Number = i + 1
		pages[i] = p
	}
	if total == 0 {
		if ocrErr != nil {
			return nil, errors.Join(ErrNoText, ocrErr)
		}
		return nil, ErrNoText
	}
	return pages, nil
}

func readText(worker pdfium.Pdfium, page requests.Page) (Page, error) {
	text, err := worker.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: page})
	if err != nil {
		return Page{}, err
	}
	defer worker.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: text.TextPage})
	count, err := worker.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: text.TextPage})
	if err != nil {
		return Page{}, err
	}
	if count.Count < 0 || count.Count > maxPageChars {
		return Page{}, errors.New("invalid or excessive PDF page character count")
	}
	if count.Count > 0 {
		raw, err := worker.FPDFText_GetText(&requests.FPDFText_GetText{TextPage: text.TextPage, Count: count.Count})
		if err != nil {
			return Page{}, err
		}
		if strings.TrimSpace(raw.Text) != "" {
			// PDFium joins lines at a hyphen and leaves U+FFFE in its
			// place. Restore the printed character in both text and Markdown.
			return layout(strings.ReplaceAll(raw.Text, "\ufffe", "-"), worker, text.TextPage), nil
		}
	}
	return Page{}, nil
}
