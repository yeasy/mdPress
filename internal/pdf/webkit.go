package pdf

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/webkit"
	"github.com/yeasy/mdpress/pkg/utils"
)

// EngineEnv chooses how PDFs are printed: "chrome" or "webkit". Unset, a book
// is printed in Chrome when it is installed, and in the Mac app's WebKit helper,
// when there is one, if Chrome is missing or fails.
const EngineEnv = "MDPRESS_PDF_ENGINE"

// webKitHelper returns the WebKit helper to print with, or "" to print in
// Chrome.
func (g *Generator) webKitHelper() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EngineEnv))) {
	case "chrome":
		return ""
	case "webkit":
		return webkit.HelperPath()
	}
	if g.browser != nil {
		return ""
	}
	if _, err := resolveChromiumPath(); err == nil {
		return ""
	}
	return webkit.HelperPath()
}

// webKitFallback returns the WebKit helper to print with after Chrome failed
// with err, or "" when there is none, Chrome was asked for by name, or the
// book's margins are at fault.
func webKitFallback(err error) string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv(EngineEnv)), "chrome") ||
		strings.Contains(err.Error(), "content area is empty") {
		return ""
	}
	return webkit.HelperPath()
}

// CheckPDFEngineAvailable reports whether this mdpress can print a PDF: in
// Chrome, or in the Mac app's WebKit helper.
func CheckPDFEngineAvailable() error {
	if webkit.HelperPath() != "" && !strings.EqualFold(strings.TrimSpace(os.Getenv(EngineEnv)), "chrome") {
		return nil
	}
	return CheckChromiumAvailable()
}

// webKitJob is the print request the helper reads. Lengths are in points.
type webKitJob struct {
	Output                string  `json:"output"`
	PaperWidth            float64 `json:"paperWidth"`
	PaperHeight           float64 `json:"paperHeight"`
	MarginTop             float64 `json:"marginTop"`
	MarginRight           float64 `json:"marginRight"`
	MarginBottom          float64 `json:"marginBottom"`
	MarginLeft            float64 `json:"marginLeft"`
	Header                string  `json:"header"`
	Footer                string  `json:"footer"`
	HeaderFooter          bool    `json:"headerFooter"`
	SkipFirstHeaderFooter bool    `json:"skipFirstHeaderFooter"`
	Outline               bool    `json:"outline"`
}

// webKitReport is what the helper says about the PDF it wrote.
type webKitReport struct {
	Pages     map[string]int `json:"pages"`
	PageCount int            `json:"pageCount"`
	Links     int            `json:"links"`
	// Markers is how many of the marked headings, anchors and links were
	// found in the print; Marked is how many anchors were marked.
	Markers  int      `json:"markers"`
	Marked   int      `json:"marked"`
	Warnings []string `json:"warnings"`
	// Outline lists the headings as [title, level, page, x, y].
	Outline [][]any `json:"outline"`
}

// outlineItems returns the report's headings as bookmarks.
func (r webKitReport) outlineItems() []OutlineItem {
	items := make([]OutlineItem, 0, len(r.Outline))
	for _, entry := range r.Outline {
		if len(entry) != 5 {
			continue
		}
		title, _ := entry[0].(string)
		level, _ := entry[1].(float64)
		page, _ := entry[2].(float64)
		x, _ := entry[3].(float64)
		y, _ := entry[4].(float64)
		items = append(items, OutlineItem{Title: title, Level: int(level), Page: int(page), X: x, Y: y})
	}
	return items
}

// generateWithWebKit prints src in the Mac app's WebKit helper at path. The
// helper honors the book's page boxes and draws the running head and folio,
// the links and the bookmarks itself; it reports the page each anchor landed
// on, which fills in the table of contents just as Chrome's named
// destinations do.
func (g *Generator) generateWithWebKit(ctx context.Context, src documentSource, outputPath, path string) error {
	args := []string{"--network", "allow"}
	if g.isolateNetwork {
		origin, err := url.Parse(src.url)
		if err != nil || origin.Host == "" {
			return fmt.Errorf("print in WebKit: the document is not served from a local origin: %q", src.url)
		}
		args = []string{"--network", origin.Scheme + "://" + origin.Host}
	}
	if g.printBackground {
		args = append(args, "--print-backgrounds")
	}
	helper, err := webkit.Start(ctx, path, args...)
	if err != nil {
		return fmt.Errorf("print in WebKit: %w", err)
	}
	defer helper.Close()

	work, err := os.MkdirTemp("", "mdpress-webkit-pdf-*")
	if err != nil {
		return fmt.Errorf("print in WebKit: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	mmToPt := func(mm float64) float64 { return mm * 72 / 25.4 }
	job := webKitJob{
		PaperWidth:            mmToPt(g.pageWidth),
		PaperHeight:           mmToPt(g.pageHeight),
		MarginTop:             mmToPt(g.marginTop),
		MarginRight:           mmToPt(g.marginRight),
		MarginBottom:          mmToPt(g.marginBottom),
		MarginLeft:            mmToPt(g.marginLeft),
		HeaderFooter:          g.displayHeaderFooter,
		Header:                g.headerTemplate,
		Footer:                g.footerTemplate,
		SkipFirstHeaderFooter: g.coverPage,
		Outline:               g.generateDocumentOutline,
	}

	var lastPages map[string]int
	type pass struct {
		data   []byte
		report webKitReport
	}
	var printed []pass
	passes := 0
	print := func() ([]byte, error) {
		passes++
		job.Output = filepath.Join(work, fmt.Sprintf("pass-%d.pdf", passes))
		data, report, err := g.printInWebKit(ctx, helper, src.url, job)
		if err != nil {
			return nil, err
		}
		for _, warning := range report.Warnings {
			slog.Warn(warning)
		}
		lastPages = report.Pages
		printed = append(printed, pass{data, report})
		slog.Debug("Printed the PDF in WebKit", slog.Int("pages", report.PageCount), slog.Int("links", report.Links),
			slog.Int("markers", report.Markers), slog.Int("anchors", report.Marked), slog.Int("bookmarks", len(report.Outline)))
		return data, nil
	}

	cachePath := g.tocPageCachePath(outputPath)
	firstHTML := g.prefillTOCPages(src, cachePath)
	pdfBuf, err := print()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return err
	}
	firstPages := lastPages
	pdfBuf, err = g.printWithTOCPageNumbers(src, pdfBuf, firstHTML, cachePath,
		func([]byte) (map[string]int, error) {
			if len(firstPages) == 0 {
				return nil, errors.New("webkit: the printed document has no anchors")
			}
			return firstPages, nil
		}, print)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return err
	}
	// The helper left the running head and folio off the cover itself, but
	// the bookmarks are written here.
	for _, p := range printed {
		if len(p.data) > 0 && len(pdfBuf) > 0 && &p.data[0] == &pdfBuf[0] {
			if outlined, err := AddOutline(pdfBuf, p.report.outlineItems()); err != nil {
				slog.Debug("Skipped PDF bookmarks", slog.Any("error", err))
			} else {
				pdfBuf = outlined
			}
		}
	}
	pdfBuf = g.stampMetadata(pdfBuf)
	if err := utils.WriteFileAtomic(outputPath, pdfBuf, 0o644); err != nil {
		return fmt.Errorf("failed to write PDF file: %w", err)
	}
	return nil
}

// printInWebKit loads pageURL in the helper, waits for its diagrams and
// fonts, and prints it as job says.
func (g *Generator) printInWebKit(parent context.Context, helper *webkit.Helper, pageURL string, job webKitJob) ([]byte, webKitReport, error) {
	ctx, cancel := context.WithTimeout(parent, g.timeout)
	defer cancel()
	fail := func(err error) ([]byte, webKitReport, error) {
		if timeoutErr := g.timeoutError(ctx, "rendering the PDF in WebKit"); timeoutErr != nil {
			return nil, webKitReport{}, timeoutErr
		}
		return nil, webKitReport{}, fmt.Errorf("print in WebKit: %w", err)
	}
	if err := helper.Load(ctx, pageURL); err != nil {
		return fail(err)
	}
	status, err := helper.Eval(ctx, mermaidWaitJS, true)
	if err != nil {
		slog.Warn("mermaid wait exception", slog.String("text", err.Error()))
	} else {
		g.reportMermaidStatus(status)
	}
	if _, err := helper.Eval(ctx, "document.fonts.ready.then(() => 'ok')", true); err != nil {
		return fail(fmt.Errorf("font-face loading wait: %w", err))
	}
	raw, err := helper.Print(ctx, job)
	if err != nil {
		return fail(err)
	}
	var report webKitReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		return fail(fmt.Errorf("read the helper's report: %w", err))
	}
	data, err := os.ReadFile(job.Output)
	if err != nil {
		return fail(err)
	}
	return data, report, nil
}
