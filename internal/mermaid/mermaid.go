// Package mermaid renders Mermaid diagrams to inline SVG at build time.
//
// Mermaid is a browser library: it lays a diagram out by measuring text in a
// real DOM, so it cannot run in an embedded JavaScript interpreter the way
// KaTeX does. The build therefore draws diagrams in headless Chrome — the same
// browser the PDF is printed with — using the Mermaid release vendored in
// assets/, which is byte-for-byte the file the site would otherwise load from
// jsDelivr. A finished book then carries finished pictures: the site and the
// single-file HTML load nothing from a CDN for diagrams, the PDF does not wait
// for a script before printing, and an ePub, whose reading systems run no
// script, shows the diagram instead of its source.
//
// Rendering is local and offline: the render tab blocks every network
// request. Each diagram is drawn with Mermaid's strict security level and
// labels as SVG <text> (no HTML in <foreignObject>), then cleaned with the
// shared SVG sanitizer before it is inlined, so a diagram cannot inject script
// into the book. Results are cached in memory for the life of the process and,
// when a cache directory is given, on disk across builds, so an unchanged
// diagram costs nothing on a rebuild.
//
// When Chrome is missing or cannot start, nothing is rendered: diagrams stay
// <div class="mermaid"> source blocks, which the site, HTML and PDF still draw
// in the browser with the CDN loader, exactly as before build-time rendering.
package mermaid

import (
	"context"
	_ "embed" // go:embed
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yeasy/mdpress/internal/pdf"
	"github.com/yeasy/mdpress/internal/webkit"
	"github.com/yeasy/mdpress/pkg/utils"
)

// Version is the vendored Mermaid release. It must match the version in
// utils.MermaidCDNURL so a diagram drawn at build time and one drawn by the
// client-side fallback come from the same library; the tests pin that, and
// that the embedded file's digest equals utils.MermaidSRI.
const Version = "11.16.0"

//go:embed assets/mermaid.min.js
var script []byte

//go:embed assets/LICENSE
var license []byte

// Script returns the vendored mermaid.min.js.
func Script() []byte { return script }

// License returns the license of the vendored Mermaid bundle.
func License() []byte { return license }

const (
	// cacheVersion invalidates cached diagrams when post-processing changes.
	cacheVersion = "mermaid-v1"
	// defaultDiagramTimeout caps one diagram so a pathological source cannot
	// hang a build whose context has no deadline.
	defaultDiagramTimeout = 30 * time.Second
	// defaultStartTimeout caps starting Chrome and loading Mermaid into it.
	defaultStartTimeout = 60 * time.Second
	// maxMemoryEntries bounds the in-process cache; it is dropped wholesale
	// when exceeded, which only costs a disk-cache read or a re-render.
	maxMemoryEntries = 4096
	// cacheMaxAge is how long an unused disk cache entry is kept.
	cacheMaxAge = 30 * 24 * time.Hour
)

// configFingerprint identifies the render settings (see setupJS); it is part
// of every cache key.
var configFingerprint = utils.StableHash(setupJS)

// ErrUnavailable is wrapped by the error returned when diagrams cannot be
// rendered at all, because Chrome is missing or could not be started.
var ErrUnavailable = errors.New("build-time Mermaid rendering is unavailable")

// DiagramError is a problem with one diagram's source, reported by Mermaid
// (a syntax error, an unknown diagram type) or found in its output.
type DiagramError struct {
	Message string
}

func (e *DiagramError) Error() string { return e.Message }

// Engine draws one diagram and returns Mermaid's raw SVG markup. seed
// initializes the page's random number generator for that diagram. A problem
// with the diagram itself is returned as *DiagramError; any other error means
// the engine is broken and will be replaced.
type Engine interface {
	Render(ctx context.Context, id, source string, seed uint32) (string, error)
	Close()
}

// EngineFactory starts an Engine. ctx bounds the engine's lifetime.
type EngineFactory func(ctx context.Context) (Engine, error)

// Options configures a Renderer.
type Options struct {
	// CacheDir is where rendered diagrams are kept between builds. Empty
	// disables the disk cache.
	CacheDir string
	// Browser is a running Chrome to open the render tab in. Nil starts one
	// on the first diagram that is not cached; Close stops it.
	Browser *pdf.Browser
	// NewEngine replaces Chrome, for tests.
	NewEngine EngineFactory
	// DiagramTimeout caps one diagram; zero means 30 seconds.
	DiagramTimeout time.Duration
	// StartTimeout caps starting Chrome and loading Mermaid; zero means 60
	// seconds.
	StartTimeout time.Duration
}

// Renderer converts Mermaid diagrams to SVG. It is safe for concurrent use;
// diagrams are drawn one at a time in a single browser tab, which is started
// lazily, so a book whose diagrams are all cached never starts Chrome.
type Renderer struct {
	opts Options

	mu       sync.Mutex // guards engine and startErr; held while drawing
	engine   Engine
	startErr error // sticky: the engine could not be started
	closed   bool

	rendered atomic.Int64 // diagrams drawn by the engine (cache misses)
}

// New returns a Renderer. It never starts Chrome; that happens on the first
// diagram that is not cached.
func New(opts Options) *Renderer {
	if opts.DiagramTimeout <= 0 {
		opts.DiagramTimeout = defaultDiagramTimeout
	}
	if opts.StartTimeout <= 0 {
		opts.StartTimeout = defaultStartTimeout
	}
	if opts.NewEngine == nil {
		browser, startTimeout, helper := opts.Browser, opts.StartTimeout, webkit.HelperPath()
		opts.NewEngine = func(ctx context.Context) (Engine, error) {
			// The Mac app's WebKit helper needs no Chrome; Chrome is the
			// fallback when there is no helper or it cannot start.
			if helper != "" {
				engine, err := newHelperEngine(ctx, helper, startTimeout)
				if err == nil || ctx.Err() != nil {
					return engine, err
				}
				chrome, chromeErr := newChromeEngine(ctx, browser, startTimeout)
				if chromeErr != nil {
					return nil, fmt.Errorf("%v; Chrome: %w", err, chromeErr)
				}
				return chrome, nil
			}
			return newChromeEngine(ctx, browser, startTimeout)
		}
	}
	return &Renderer{opts: opts}
}

// Close stops the render tab and any Chrome the renderer started. The
// Renderer still serves cached diagrams afterwards but renders nothing new.
func (r *Renderer) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.engine != nil {
		r.engine.Close()
		r.engine = nil
	}
	r.closed = true
}

// Unavailable returns the error that keeps this renderer from drawing
// diagrams (it wraps ErrUnavailable), or nil when it can, or has not tried.
func (r *Renderer) Unavailable() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.startErr
}

// Rendered reports how many diagrams were drawn rather than served from a
// cache.
func (r *Renderer) Rendered() int { return int(r.rendered.Load()) }

// diagramPattern matches the source blocks the Markdown post-processor emits
// for ```mermaid fences: <div class="mermaid"> with HTML-escaped text and no
// markup inside (see markdown.processMermaid).
var diagramPattern = regexp.MustCompile(`<div class="mermaid">([^<]*)</div>`)

// CountDiagrams returns the number of unrendered Mermaid blocks in HTML.
func CountDiagrams(htmlContent string) int {
	if !strings.Contains(htmlContent, `<div class="mermaid">`) {
		return 0
	}
	return len(diagramPattern.FindAllStringIndex(htmlContent, -1))
}

// Sources returns the source of each unrendered Mermaid block in HTML.
func Sources(htmlContent string) []string {
	if CountDiagrams(htmlContent) == 0 {
		return nil
	}
	var out []string
	for _, m := range diagramPattern.FindAllStringSubmatch(htmlContent, -1) {
		out = append(out, strings.TrimSpace(html.UnescapeString(m[1])))
	}
	return out
}

// HTMLResult is the outcome of RenderHTML.
type HTMLResult struct {
	// HTML is the input with every diagram that rendered replaced.
	HTML string
	// Diagrams is the number of Mermaid blocks found; Rendered how many of
	// them were replaced with SVG.
	Diagrams, Rendered int
	// Failures holds one *DiagramError-wrapping error per diagram that
	// Mermaid rejected ("diagram 2: …"); those stay source blocks.
	Failures []error
	// Unavailable is set when nothing could be rendered because Chrome is
	// missing or failed to start; every remaining diagram stays a source
	// block.
	Unavailable error
}

// RenderHTML replaces each Mermaid source block in htmlContent with
// <div class="mermaid-diagram"><svg …></svg></div>. scope names the document
// the HTML belongs to (a chapter); SVG ids are derived from it and the
// diagram's position, so they are stable across builds and unique across the
// documents of one book. The returned error is only ever ctx's.
func (r *Renderer) RenderHTML(ctx context.Context, htmlContent, scope string) (HTMLResult, error) {
	res := HTMLResult{HTML: htmlContent}
	if CountDiagrams(htmlContent) == 0 {
		return res, nil
	}
	matches := diagramPattern.FindAllStringSubmatchIndex(htmlContent, -1)
	res.Diagrams = len(matches)
	var b strings.Builder
	b.Grow(len(htmlContent))
	last := 0
	for i, m := range matches {
		if err := ctx.Err(); err != nil {
			return HTMLResult{HTML: htmlContent}, err
		}
		b.WriteString(htmlContent[last:m[0]])
		last = m[1]
		source := strings.TrimSpace(html.UnescapeString(htmlContent[m[2]:m[3]]))
		svg, err := r.RenderSVG(ctx, source, DiagramID(scope, i))
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return HTMLResult{HTML: htmlContent}, ctxErr
			}
			b.WriteString(htmlContent[m[0]:m[1]])
			if errors.Is(err, ErrUnavailable) {
				res.Unavailable = err
				continue
			}
			res.Failures = append(res.Failures, fmt.Errorf("diagram %d%s: %w", i+1, diagramKind(source), err))
			continue
		}
		b.WriteString(Wrap(svg))
		res.Rendered++
	}
	b.WriteString(htmlContent[last:])
	res.HTML = b.String()
	return res, nil
}

// diagramKind returns " (<keyword>)" naming the diagram type from the first
// statement of source ("flowchart", "sequenceDiagram"), skipping front matter,
// %% comments and %%{init}%% directives, or "" when there is none.
func diagramKind(source string) string {
	inFrontMatter := false
	for i, line := range strings.Split(source, "\n") {
		line = strings.TrimSpace(line)
		if line == "---" && (i == 0 || inFrontMatter) {
			inFrontMatter = !inFrontMatter
			continue
		}
		if inFrontMatter || line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if f := strings.Fields(line); len(f) > 0 {
			return " (" + f[0] + ")"
		}
	}
	return ""
}

// Wrap returns the markup a rendered diagram is published as.
func Wrap(svg string) string {
	return `<div class="mermaid-diagram">` + svg + `</div>`
}

// DiagramID returns the SVG id of the index-th diagram (0-based) of the
// document named scope.
func DiagramID(scope string, index int) string {
	return "mermaid-" + utils.StableHash(scope, strconv.Itoa(index))[:12]
}

// RenderSVG renders one diagram and returns its sanitized <svg> element,
// whose id is id (a DiagramID). Errors wrap ErrUnavailable when no diagram
// can be rendered, are *DiagramError for a problem with this one, or are
// ctx's error.
func (r *Renderer) RenderSVG(ctx context.Context, source, id string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", &DiagramError{Message: "Mermaid diagram is empty"}
	}
	key := cacheKey(source)
	canonical := canonicalID(key)
	if id == "" {
		id = "mermaid-" + key[:12]
	}
	if svg, ok := memLoad(key); ok {
		return instantiate(svg, canonical, id), nil
	}
	if msg, ok := failedLoad(key); ok {
		return "", &DiagramError{Message: msg}
	}
	if raw, ok := r.loadDisk(key); ok {
		if svg, err := finishSVG(raw, canonical); err == nil {
			memStore(key, svg)
			return instantiate(svg, canonical, id), nil
		}
	}

	svg, err := r.draw(ctx, canonical, source, key)
	if err != nil {
		return "", err
	}
	return instantiate(svg, canonical, id), nil
}

// draw renders source with the engine, starting it on first use, and returns
// the finished SVG (with the canonical id), which it also caches.
func (r *Renderer) draw(ctx context.Context, canonical, source, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Another worker may have drawn the same diagram while this one waited.
	if svg, ok := memLoad(key); ok {
		return svg, nil
	}
	if msg, ok := failedLoad(key); ok {
		return "", &DiagramError{Message: msg}
	}
	if r.startErr != nil {
		return "", r.startErr
	}
	if r.closed {
		return "", fmt.Errorf("%w: the renderer is closed", ErrUnavailable)
	}
	if r.engine == nil {
		engine, err := r.opts.NewEngine(ctx)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", ctxErr
			}
			r.startErr = fmt.Errorf("%w: %v", ErrUnavailable, err)
			return "", r.startErr
		}
		r.engine = engine
	}

	drawCtx, cancel := context.WithTimeout(ctx, r.opts.DiagramTimeout)
	defer cancel()
	raw, err := r.engine.Render(drawCtx, canonical, source, seedFor(key))
	if err == nil {
		r.rendered.Add(1)
		svg, err := finishSVG(raw, canonical)
		if err != nil {
			rememberFailure(key, err)
			return "", err
		}
		r.storeDisk(key, svg)
		memStore(key, svg)
		return svg, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		r.resetEngine()
		return "", ctxErr
	}
	var de *DiagramError
	if errors.As(err, &de) {
		rememberFailure(key, err)
		return "", err
	}
	// The page is in an unknown state (a diagram that never finished, a
	// crashed tab): start a fresh one for the next diagram.
	r.resetEngine()
	if drawCtx.Err() != nil {
		return "", &DiagramError{Message: fmt.Sprintf("Mermaid did not finish within %s", r.opts.DiagramTimeout)}
	}
	return "", &DiagramError{Message: "rendering failed: " + err.Error()}
}

func (r *Renderer) resetEngine() {
	if r.engine != nil {
		r.engine.Close()
		r.engine = nil
	}
}

// cacheKey identifies a rendering: the Mermaid release, the render settings,
// the post-processing and the source.
func cacheKey(source string) string {
	return utils.StableHash(cacheVersion, Version, configFingerprint, source)
}

// canonicalID is the id a diagram is drawn and cached with. Mermaid scopes its
// <style> rules and names its markers after it; instantiate swaps it for the
// diagram's real id.
func canonicalID(key string) string { return "mmdc" + key[:20] }

func instantiate(svg, canonical, id string) string {
	return strings.ReplaceAll(svg, canonical, id)
}

func seedFor(key string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return h.Sum32() | 1
}

// The in-memory cache is shared by every Renderer in the process, so the
// rebuilds of a long-running `mdpress serve` reuse it.
var (
	memCache sync.Map // cache key -> finished SVG with the canonical id
	memCount atomic.Int64
)

func memLoad(key string) (string, bool) {
	v, ok := memCache.Load(key)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// failed remembers, for the life of the process, the diagrams Mermaid
// rejected, so the rebuilds of `mdpress serve` do not start Chrome again to
// hear the same syntax error. Failures are not kept on disk: an author fixing
// a diagram changes its source, and with it the key.
var failed sync.Map // cache key -> error message

func failedLoad(key string) (string, bool) {
	v, ok := failed.Load(key)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func rememberFailure(key string, err error) {
	var de *DiagramError
	if errors.As(err, &de) {
		failed.Store(key, de.Message)
	}
}

func memStore(key, svg string) {
	if memCount.Add(1) > maxMemoryEntries {
		memCache.Clear()
		memCount.Store(1)
	}
	memCache.Store(key, svg)
}

// cachePath returns the disk cache file for key, or "" without a cache.
func (r *Renderer) cachePath(key string) string {
	if r.opts.CacheDir == "" {
		return ""
	}
	return filepath.Join(r.opts.CacheDir, key[:2], key+".svg")
}

// loadDisk reads a cached rendering. Entries are sanitized again on load (by
// finishSVG), so a tampered cache cannot inject script.
func (r *Renderer) loadDisk(key string) (string, bool) {
	path := r.cachePath(key)
	if path == "" {
		return "", false
	}
	sweepOnce(r.opts.CacheDir)
	data, err := utils.ReadFile(path)
	if err != nil {
		return "", false
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now) // keep recently used entries out of the sweep
	return string(data), true
}

func (r *Renderer) storeDisk(key, svg string) {
	path := r.cachePath(key)
	if path == "" {
		return
	}
	if err := utils.EnsureDir(filepath.Dir(path)); err != nil {
		return
	}
	_ = utils.WriteFileAtomic(path, []byte(svg), 0o644)
}

var sweptDirs sync.Map // cache dir -> struct{}

// sweepOnce deletes disk cache entries unused for cacheMaxAge, at most once
// per directory per process. Best-effort: errors are ignored.
func sweepOnce(dir string) {
	if _, done := sweptDirs.LoadOrStore(dir, struct{}{}); done {
		return
	}
	cutoff := time.Now().Add(-cacheMaxAge)
	shards, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, shard := range shards {
		if !shard.IsDir() {
			continue
		}
		shardDir := filepath.Join(dir, shard.Name())
		files, err := os.ReadDir(shardDir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if info, err := f.Info(); err == nil && !info.IsDir() && info.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(shardDir, f.Name()))
			}
		}
	}
}
