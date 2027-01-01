package build

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/markdown"
	"github.com/yeasy/mdpress/internal/mermaid"
	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/pkg/utils"
)

// MermaidCacheSubdir holds rendered Mermaid diagrams under the cache root.
const MermaidCacheSubdir = "mermaid"

// NewMermaidRenderer creates the build-time Mermaid renderer; a variable so
// tests can substitute a fake engine for Chrome.
var NewMermaidRenderer = mermaid.New

// MermaidOptions returns the renderer options for a build. browser, when
// non-nil, is a Chrome the build already runs (the shared PDF browser).
func MermaidOptions(browser *pdf.Browser) mermaid.Options {
	opts := mermaid.Options{Browser: browser}
	if !utils.CacheDisabled() {
		opts.CacheDir = filepath.Join(utils.CacheRootDir(), MermaidCacheSubdir)
	}
	return opts
}

// MermaidUnavailableMessage is the one note a book gets when its diagrams
// cannot be drawn at build time.
func MermaidUnavailableMessage(diagrams int, reason error) string {
	subject := "Mermaid diagrams are"
	switch {
	case diagrams == 1:
		subject = "1 Mermaid diagram is"
	case diagrams > 1:
		subject = fmt.Sprintf("%d Mermaid diagrams are", diagrams)
	}
	why := strings.TrimPrefix(reason.Error(), mermaid.ErrUnavailable.Error()+": ")
	return fmt.Sprintf("%s not drawn at build time because Chrome could not be used (%s). "+
		"The site, HTML and PDF draw them in the browser with Mermaid from the jsDelivr CDN, "+
		"and the ePub shows their source. Install Google Chrome or Chromium (or set MDPRESS_CHROME_PATH) "+
		"to embed them as SVG", subject, why)
}

// mermaidStage renders the Mermaid blocks of one pipeline run in the parallel
// parse workers and collects what could not be rendered, so the pipeline can
// report it once, in chapter order.
type mermaidStage struct {
	print    *mermaid.PrintLayout
	once     sync.Once
	renderer *mermaid.Renderer

	mu          sync.Mutex
	unavailable error
	unrendered  map[int]int      // chapter index -> blocks left as source (no Chrome)
	failures    map[int][]string // chapter index -> per-diagram render errors
}

func (s *mermaidStage) rendererFor(browser *pdf.Browser) *mermaid.Renderer {
	s.once.Do(func() {
		opts := MermaidOptions(browser)
		opts.Print = s.print
		s.renderer = NewMermaidRenderer(opts)
	})
	return s.renderer
}

// close stops the render tab and any Chrome the stage started.
func (s *mermaidStage) close() {
	if s.renderer != nil {
		s.renderer.Close()
	}
}

// MermaidScope names a chapter for the SVG ids of its diagrams: unique within
// the book and stable across builds.
func MermaidScope(index int, file string) string {
	return strconv.Itoa(index) + ":" + file
}

// renderMermaid replaces the Mermaid blocks of a parsed chapter with inline
// SVG. It runs in a parse worker after the chapter is loaded.
func (p *chapterPipeline) renderMermaid(ctx context.Context, job *parsedChapterData) {
	if job.err != nil || mermaid.CountDiagrams(job.htmlContent) == 0 {
		return
	}
	s := &p.mermaid
	r := s.rendererFor(p.mermaidBrowser)
	if p.draft != nil && !r.Ready(job.htmlContent) {
		p.draft.startDrawing()
		return
	}
	res, err := r.RenderHTML(ctx, job.htmlContent, MermaidScope(job.index, job.chDef.File))
	if err != nil {
		job.err = err
		return
	}
	job.htmlContent = res.HTML
	if res.Unavailable == nil && len(res.Failures) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if res.Unavailable != nil {
		s.unavailable = res.Unavailable
		if s.unrendered == nil {
			s.unrendered = make(map[int]int)
		}
		s.unrendered[job.index] = res.Diagrams - res.Rendered - len(res.Failures)
	}
	if len(res.Failures) > 0 && s.failures == nil {
		s.failures = make(map[int][]string)
	}
	for _, e := range res.Failures {
		s.failures[job.index] = append(s.failures[job.index], e.Error())
	}
}

// mermaidIssues reports, in chapter order, the diagrams Mermaid rejected,
// and — once for the whole book — the diagrams left to the browser because
// Chrome could not be used.
func (p *chapterPipeline) mermaidIssues(parsed []parsedChapterData) []projectIssue {
	s := &p.mermaid
	s.mu.Lock()
	defer s.mu.Unlock()
	var issues []projectIssue

	failed := make([]int, 0, len(s.failures))
	for idx := range s.failures {
		failed = append(failed, idx)
	}
	slices.Sort(failed)
	for _, idx := range failed {
		for _, msg := range s.failures[idx] {
			issues = append(issues, projectIssue{
				Rule:    "mermaid-render-failed",
				File:    chapterFileAt(parsed, idx),
				Message: "Mermaid diagram not drawn at build time, published as source: " + msg,
			})
		}
	}

	if len(s.unrendered) > 0 {
		total, first := 0, -1
		for idx, n := range s.unrendered {
			total += n
			if first < 0 || idx < first {
				first = idx
			}
		}
		issues = append(issues, projectIssue{
			Rule:    "mermaid-not-prerendered",
			File:    chapterFileAt(parsed, first),
			Message: MermaidUnavailableMessage(total, s.unavailable),
		})
	}
	s.unrendered, s.failures, s.unavailable = nil, nil, nil
	return issues
}

// typstMermaid replaces Mermaid fences in a chapter's Markdown with the
// rendered diagram as an SVG image, for the Typst backend, which is generated
// from Markdown rather than from the chapter HTML. The chapter pipeline has
// already rendered every diagram, so these are cache hits; a diagram that
// could not be rendered stays a code block (the build has already said so).
func typstMermaid(ctx context.Context, r *mermaid.Renderer, md, scope string, logger *slog.Logger) string {
	if r == nil || !strings.Contains(md, "mermaid") {
		return md
	}
	index := 0
	return markdown.RewriteFencedBlocks(md, "mermaid", func(code string) (string, bool) {
		if ctx.Err() != nil {
			return "", false
		}
		id := mermaid.DiagramID("typst:"+scope, index)
		index++
		svg, err := r.RenderSVG(ctx, code, id)
		if err != nil {
			if !errors.Is(err, context.Canceled) && !errors.Is(err, mermaid.ErrUnavailable) {
				logger.Debug("Mermaid diagram not rendered in Typst output", slog.Any("error", err))
			}
			return "", false
		}
		return "![Mermaid diagram](data:image/svg+xml;base64," +
			base64.StdEncoding.EncodeToString([]byte(svg)) + ")", true
	})
}
