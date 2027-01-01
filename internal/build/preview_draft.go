package build

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/katex"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"github.com/yeasy/mdpress/internal/mermaid"
	"github.com/yeasy/mdpress/pkg/utils"
)

// A book that is opened for the first time has formulas to typeset and
// diagrams to draw, which takes ten times as long as everything else together.
// A draft is the whole preview without those that are not in the cache yet. It
// can be read at once:
//
//   - a page is finished when somebody asks for it (Finish), so nobody sees
//     the source of a formula, or a page that changes under their eyes;
//   - the others are finished meanwhile (FinishAll). What they needed is then
//     in the cache, and an ordinary build replaces the draft in no time.

// PreviewDraft finishes the pages of a preview that was built as a draft.
type PreviewDraft struct {
	// ctx ends with the draft, not with the request for a page: a drawing
	// browser lives as long as the context it was started with.
	ctx      context.Context
	stop     context.CancelFunc
	dir      string
	formulas katex.Document
	diagrams *mermaid.Renderer
	drawing  sync.Once
	left     atomic.Bool
	unset    []string // The pages with formulas that are not typeset.
	pages    []string // Those to be finished, in the book's order.
	work     map[string]*pageWork
}

// pageWork lets one visitor at a time finish a page. The next one finds
// everything in the cache.
type pageWork struct {
	sync.Mutex
	scope string // See MermaidScope.
}

// canDraft reports whether a book can be shown before it is finished. Without
// a cache the work would be done twice, and a plugin that changes chapters
// would see them twice, the first time without their diagrams.
func canDraft(cfg *config.BookConfig) bool {
	return !utils.CacheDisabled() && len(cfg.Plugins) == 0
}

func newPreviewDraft(ctx context.Context, dir string) *PreviewDraft {
	draft := &PreviewDraft{dir: dir, diagrams: NewMermaidRenderer(MermaidOptions(nil)), work: map[string]*pageWork{}}
	draft.formulas.Cache = newMathCache()
	draft.ctx, draft.stop = context.WithCancel(ctx)
	return draft
}

// startDrawing has the browser for diagrams ready by the time the first page is
// asked for. Chapters are read at the same time; the first one starts it.
func (d *PreviewDraft) startDrawing() {
	d.left.Store(true)
	d.drawing.Do(func() { go d.diagrams.Start(d.ctx) })
}

// needed reports whether anything was left out.
func (d *PreviewDraft) needed() bool { return d.left.Load() }

// leave notes which pages of a site, one language of the book, have formulas
// that are not typeset.
func (d *PreviewDraft) leave(pages []string) {
	if d.unset = pages; len(pages) > 0 {
		d.left.Store(true)
	}
}

// take notes which pages of the book have to be finished. Those of its other
// languages are finished when somebody asks for them, or by the next build.
func (d *PreviewDraft) take(cfg *config.BookConfig, book *builtBook, siteDir string, pages []string) {
	folder, err := filepath.Rel(d.dir, siteDir)
	if err != nil {
		return
	}
	// The same names as in a full build, for the same ids.
	scopes := map[string]string{}
	for i, chapter := range FlattenChaptersWithDepth(cfg.Chapters) {
		file := linkrewrite.NormalizePath(chapter.Def.File)
		if _, twice := scopes[file]; !twice {
			scopes[file] = MermaidScope(i, chapter.Def.File)
		}
	}
	for i, page := range pages {
		if !slices.Contains(d.unset, page) && mermaid.CountDiagrams(book.Chapters[i].Content) == 0 {
			continue
		}
		at := path.Join(filepath.ToSlash(folder), page)
		work := &pageWork{scope: scopes[book.ChapterFiles[i]]}
		d.pages = append(d.pages, at)
		d.work[at] = work
		if i == 0 {
			// The home page repeats the first chapter.
			d.work[path.Join(filepath.ToSlash(folder), "index.html")] = work
		}
	}
}

// Finish returns a page with its formulas typeset and its diagrams drawn.
func (d *PreviewDraft) Finish(page, html string) string {
	scope := page
	if work := d.work[page]; work != nil {
		work.Lock()
		defer work.Unlock()
		scope = work.scope
	}
	html, _ = d.formulas.RenderMathSpans(html)
	if drawn, err := d.diagrams.RenderHTML(d.ctx, html, scope); err == nil {
		html = drawn.HTML
	}
	return html
}

// FinishAll finishes every page, the first ones first. It leaves half of the
// processors to the pages that are asked for.
func (d *PreviewDraft) FinishAll(ctx context.Context) {
	var (
		group sync.WaitGroup
		next  = make(chan string)
	)
	for range max(1, min(runtime.GOMAXPROCS(0)/2, maxConcurrency)) {
		group.Go(func() {
			for page := range next {
				if html, err := os.ReadFile(filepath.Join(d.dir, filepath.FromSlash(page))); err == nil {
					d.Finish(page, string(html))
				}
			}
		})
	}
	for _, page := range d.pages {
		if ctx.Err() != nil {
			break
		}
		next <- page
	}
	close(next)
	group.Wait()
}

// Close stops drawing.
func (d *PreviewDraft) Close() {
	d.stop()
	d.diagrams.Close()
}
