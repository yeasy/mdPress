package mermaid

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yeasy/mdpress/pkg/utils"
)

// TestVendoredScriptMatchesCDNIntegrity pins the vendored bundle to the
// pinned CDN asset: its SHA-384 digest must equal utils.MermaidSRI, so the
// build-time renderer and the client-side fallback run the same bytes.
func TestVendoredScriptMatchesCDNIntegrity(t *testing.T) {
	sum := sha512.Sum384(Script())
	got := "sha384-" + base64.StdEncoding.EncodeToString(sum[:])
	if got != utils.MermaidSRI {
		t.Fatalf("vendored mermaid.min.js digest %s != utils.MermaidSRI %s", got, utils.MermaidSRI)
	}
}

func TestVendoredVersionMatchesCDN(t *testing.T) {
	if !strings.Contains(utils.MermaidCDNURL, "mermaid@"+Version+"/") {
		t.Errorf("CDN URL %q does not use the vendored Mermaid %s", utils.MermaidCDNURL, Version)
	}
	if !strings.Contains(string(Script()), `version:"`+Version+`"`) {
		t.Errorf("vendored mermaid.min.js does not report version %s", Version)
	}
	if !strings.Contains(string(License()), "MIT License") {
		t.Error("vendored Mermaid license is missing")
	}
}

// fakeEngine draws a tiny SVG naming the source, or fails for sources that
// contain "BAD".
type fakeEngine struct {
	calls  *atomic.Int64
	closed *atomic.Int64
	svg    func(id, source string) string
}

func (f *fakeEngine) Render(ctx context.Context, id, source string, _ uint32) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	f.calls.Add(1)
	if strings.Contains(source, "BAD") {
		return "", &DiagramError{Message: "Parse error on line 1"}
	}
	if f.svg != nil {
		return f.svg(id, source), nil
	}
	return fmt.Sprintf(`<svg id="%s" width="100%%" viewBox="0 0 120 40" style="max-width: 120px;"><style>#%s .node{fill:red}</style><g class="node"><text>%s</text></g></svg>`,
		id, id, utils.EscapeXML(source)), nil
}

func (f *fakeEngine) Close() { f.closed.Add(1) }

type fakeFactory struct {
	starts, calls, closed atomic.Int64
	startErr              error
	svg                   func(id, source string) string
}

func (ff *fakeFactory) New(context.Context) (Engine, error) {
	ff.starts.Add(1)
	if ff.startErr != nil {
		return nil, ff.startErr
	}
	return &fakeEngine{calls: &ff.calls, closed: &ff.closed, svg: ff.svg}, nil
}

// resetCaches empties the process-wide caches so tests do not see each
// other's diagrams.
func resetCaches(t *testing.T) {
	t.Helper()
	memCache.Clear()
	memCount.Store(0)
	failed.Clear()
	t.Cleanup(func() {
		memCache.Clear()
		memCount.Store(0)
		failed.Clear()
	})
}

func chapterHTML(sources ...string) string {
	var b strings.Builder
	b.WriteString("<h2>Intro</h2>\n")
	for _, s := range sources {
		b.WriteString("<div class=\"mermaid\">\n" + utils.EscapeXML(s) + "\n</div>\n<p>after</p>\n")
	}
	return b.String()
}

func TestCountAndSources(t *testing.T) {
	h := chapterHTML("graph TD\n  A-->B", "classDiagram\n  class A {\n    <<interface>>\n  }")
	if got := CountDiagrams(h); got != 2 {
		t.Fatalf("CountDiagrams = %d, want 2", got)
	}
	src := Sources(h)
	if len(src) != 2 || src[0] != "graph TD\n  A-->B" || !strings.Contains(src[1], "<<interface>>") {
		t.Fatalf("Sources = %q", src)
	}
	if CountDiagrams(`<div class="mermaid-diagram"><svg></svg></div>`) != 0 {
		t.Error("a rendered diagram was counted as a source block")
	}
}

func TestRenderHTMLWrapsDiagrams(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New})
	defer r.Close()
	in := chapterHTML("graph TD\n  A-->B", "sequenceDiagram\n  A->>B: a < b & c")
	res, err := r.RenderHTML(context.Background(), in, "ch1.md")
	if err != nil {
		t.Fatal(err)
	}
	if res.Diagrams != 2 || res.Rendered != 2 || len(res.Failures) != 0 || res.Unavailable != nil {
		t.Fatalf("result = %+v", res)
	}
	if strings.Contains(res.HTML, `class="mermaid"`) {
		t.Errorf("source block left behind:\n%s", res.HTML)
	}
	if n := strings.Count(res.HTML, `<div class="mermaid-diagram"><svg`); n != 2 {
		t.Errorf("want 2 wrapped diagrams, got %d:\n%s", n, res.HTML)
	}
	for i := range 2 {
		id := DiagramID("ch1.md", i)
		if !strings.Contains(res.HTML, `id="`+id+`"`) || !strings.Contains(res.HTML, "#"+id+" .node") {
			t.Errorf("diagram %d does not carry id %s (root and style):\n%s", i, id, res.HTML)
		}
	}
	if strings.Contains(res.HTML, "mmdc") {
		t.Errorf("canonical id leaked into the output:\n%s", res.HTML)
	}
	// The source reached the engine unescaped.
	if !strings.Contains(res.HTML, "a &lt; b &amp; c") {
		t.Errorf("label text was not round-tripped:\n%s", res.HTML)
	}
	if !strings.Contains(res.HTML, `width="120"`) || !strings.Contains(res.HTML, "max-width:100%") {
		t.Errorf("root was not given its natural size:\n%s", res.HTML)
	}
	if !strings.Contains(res.HTML, "<p>after</p>") || !strings.HasPrefix(res.HTML, "<h2>Intro</h2>") {
		t.Errorf("surrounding HTML changed:\n%s", res.HTML)
	}
}

func TestIDsUniqueAcrossDocuments(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New})
	defer r.Close()
	same := chapterHTML("graph TD\n  A-->B", "graph TD\n  A-->B")
	a, _ := r.RenderHTML(context.Background(), same, "0:a.md")
	b, _ := r.RenderHTML(context.Background(), same, "1:b.md")
	ids := map[string]bool{}
	for _, h := range []string{a.HTML, b.HTML} {
		for _, part := range strings.Split(h, `<svg id="`)[1:] {
			id := part[:strings.IndexByte(part, '"')]
			if ids[id] {
				t.Errorf("id %s used twice", id)
			}
			ids[id] = true
		}
	}
	if len(ids) != 4 {
		t.Errorf("want 4 distinct ids, got %v", ids)
	}
	if got := ff.calls.Load(); got != 1 {
		t.Errorf("the same source was drawn %d times, want 1 (cached)", got)
	}
	// Deterministic: the same document renders identically again.
	again, _ := r.RenderHTML(context.Background(), same, "0:a.md")
	if again.HTML != a.HTML {
		t.Error("rendering the same document twice gave different HTML")
	}
}

func TestRenderHTMLReportsFailuresAndKeepsSource(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New})
	defer r.Close()
	in := chapterHTML("graph TD\n  A-->B", "graph TD\n  BAD -->")
	res, err := r.RenderHTML(context.Background(), in, "ch.md")
	if err != nil {
		t.Fatal(err)
	}
	if res.Rendered != 1 || len(res.Failures) != 1 {
		t.Fatalf("result = %+v", res)
	}
	var de *DiagramError
	if !errors.As(res.Failures[0], &de) || !strings.Contains(res.Failures[0].Error(), "diagram 2 (graph): Parse error") {
		t.Errorf("failure = %v", res.Failures[0])
	}
	// The rejected diagram is published as code, not as a block the browser
	// would load Mermaid from the CDN for and fail on again.
	if CountDiagrams(res.HTML) != 0 || !strings.Contains(res.HTML, `<pre class="mermaid-source"><code>graph TD
  BAD --&gt;</code></pre>`) {
		t.Errorf("failed diagram did not become a code block:\n%s", res.HTML)
	}
	// The failure is remembered: a rebuild does not ask the engine again.
	before := ff.calls.Load()
	if _, err := r.RenderHTML(context.Background(), in, "ch.md"); err != nil {
		t.Fatal(err)
	}
	if ff.calls.Load() != before {
		t.Error("a rejected diagram was drawn again")
	}
}

func TestRenderHTMLUnavailableKeepsSource(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{startErr: errors.New("no Chrome here")}
	r := New(Options{NewEngine: ff.New})
	defer r.Close()
	in := chapterHTML("graph TD\n  A-->B", "graph LR\n  C-->D")
	res, err := r.RenderHTML(context.Background(), in, "ch.md")
	if err != nil {
		t.Fatal(err)
	}
	if res.HTML != in || res.Rendered != 0 || len(res.Failures) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if !errors.Is(res.Unavailable, ErrUnavailable) || !strings.Contains(res.Unavailable.Error(), "no Chrome here") {
		t.Errorf("Unavailable = %v", res.Unavailable)
	}
	if ff.starts.Load() != 1 {
		t.Errorf("engine start attempted %d times, want 1 (sticky)", ff.starts.Load())
	}
	if !errors.Is(r.Unavailable(), ErrUnavailable) {
		t.Error("Unavailable() does not report the start failure")
	}
}

func TestNoEngineStartWhenEverythingIsCached(t *testing.T) {
	resetCaches(t)
	dir := t.TempDir()
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New, CacheDir: dir})
	in := chapterHTML("graph TD\n  A-->B")
	first, _ := r.RenderHTML(context.Background(), in, "ch.md")
	r.Close()
	if ff.starts.Load() != 1 || ff.closed.Load() != 1 {
		t.Fatalf("starts=%d closed=%d", ff.starts.Load(), ff.closed.Load())
	}

	// A new process: the memory cache is empty, the disk cache is not.
	memCache.Clear()
	ff2 := &fakeFactory{}
	r2 := New(Options{NewEngine: ff2.New, CacheDir: dir})
	defer r2.Close()
	second, _ := r2.RenderHTML(context.Background(), in, "ch.md")
	if ff2.starts.Load() != 0 {
		t.Error("the engine was started although the diagram was cached on disk")
	}
	if second.HTML != first.HTML {
		t.Errorf("disk-cached rendering differs:\n%s\n%s", first.HTML, second.HTML)
	}
}

func TestTamperedDiskCacheIsSanitized(t *testing.T) {
	resetCaches(t)
	dir := t.TempDir()
	source := "graph TD\n  A-->B"
	key := cacheKey(source)
	path := filepath.Join(dir, key[:2], key+".svg")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	evil := `<svg id="x" viewBox="0 0 1 1"><script>alert(1)</script><rect onload="alert(2)"/></svg>`
	if err := os.WriteFile(path, []byte(evil), 0o644); err != nil {
		t.Fatal(err)
	}
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New, CacheDir: dir})
	defer r.Close()
	svg, err := r.RenderSVG(context.Background(), source, "mermaid-test")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(svg, "script") || strings.Contains(svg, "onload") {
		t.Errorf("tampered cache entry reached the output: %s", svg)
	}
}

func TestFinishSVGSanitizesAndRejectsHTMLLabels(t *testing.T) {
	out, err := finishSVG(`<svg id="c" viewBox="0 0 10 10"><script>alert(1)</script><a href="javascript:alert(1)"><text onclick="x()">hi</text></a></svg>`, "c")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"<script", "javascript:", "onclick"} {
		if strings.Contains(out, bad) {
			t.Errorf("%q survived: %s", bad, out)
		}
	}
	_, err = finishSVG(`<svg id="c"><foreignObject><div>label</div></foreignObject></svg>`, "c")
	var de *DiagramError
	if !errors.As(err, &de) {
		t.Errorf("foreignObject output was not rejected: %v", err)
	}
	if _, err := finishSVG(`not svg`, "c"); !errors.As(err, &de) {
		t.Errorf("non-SVG output was not rejected: %v", err)
	}
}

func TestFinishSVGNamespacesStrayIDs(t *testing.T) {
	raw := `<svg id="c" viewBox="0 0 10 10" aria-labelledby="chart-title-c other" aria-describedby="chart-desc-c"><title id="chart-title-c">T</title><desc id="chart-desc-c">D</desc><defs><linearGradient id="linearGradient-4"></linearGradient>` +
		`<symbol id="computer"></symbol><marker id="c_arrow"></marker></defs>` +
		`<style>#c .link{stroke:url(#linearGradient-4)}</style>` +
		`<path stroke="url(#linearGradient-4)" marker-end="url(#c_arrow)"></path><use href="#computer"></use><g id="c-node_1"></g><path id="c-node_1"></path></svg>`
	out, err := finishSVG(raw, "c")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<title id="c-1">`, `aria-labelledby="c-1 other"`, `<desc id="c-2">`, `aria-describedby="c-2"`,
		`id="c-3"`, `id="c-4"`, `id="c_arrow"`, `stroke="url(#c-3)"`, `url(#c-3)}`, `href="#c-4"`, `marker-end="url(#c_arrow)"`, `<g id="c-node_1">`, `<path id="c-dup1">`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	if strings.Contains(out, "linearGradient-4") || strings.Contains(out, `"#computer"`) {
		t.Errorf("stray id left: %s", out)
	}
}

func TestRenderHTMLHonorsCancellation(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New})
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in := chapterHTML("graph TD\n  A-->B")
	res, err := r.RenderHTML(ctx, in, "ch.md")
	if !errors.Is(err, context.Canceled) || res.HTML != in {
		t.Fatalf("err=%v html changed=%v", err, res.HTML != in)
	}
}

func TestRendererIsConcurrencySafe(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New, CacheDir: t.TempDir()})
	defer r.Close()
	var wg sync.WaitGroup
	for w := range 8 {
		wg.Go(func() {
			for i := range 20 {
				src := fmt.Sprintf("graph TD\n  N%d-->M", i%5)
				in := chapterHTML(src, "graph TD\n  BAD")
				res, err := r.RenderHTML(context.Background(), in, fmt.Sprintf("%d:%d", w, i))
				if err != nil || res.Rendered != 1 || len(res.Failures) != 1 {
					t.Errorf("worker %d: res=%+v err=%v", w, res, err)
					return
				}
			}
		})
	}
	wg.Wait()
	if ff.starts.Load() != 1 {
		t.Errorf("engine started %d times, want 1", ff.starts.Load())
	}
	if got := ff.calls.Load(); got != 6 {
		t.Errorf("engine drew %d diagrams, want 6 (5 distinct + 1 failing)", got)
	}
}

func TestClosedRendererServesCacheOnly(t *testing.T) {
	resetCaches(t)
	ff := &fakeFactory{}
	r := New(Options{NewEngine: ff.New})
	if _, err := r.RenderSVG(context.Background(), "graph TD\n  A-->B", ""); err != nil {
		t.Fatal(err)
	}
	r.Close()
	if _, err := r.RenderSVG(context.Background(), "graph TD\n  A-->B", ""); err != nil {
		t.Errorf("cached diagram after Close: %v", err)
	}
	if _, err := r.RenderSVG(context.Background(), "graph TD\n  X-->Y", ""); !errors.Is(err, ErrUnavailable) {
		t.Errorf("new diagram after Close: %v", err)
	}
}

func TestErrorMessageAndKind(t *testing.T) {
	msg := "Parse error on line 2:\n...lowchart LR  A --> (\n----------------------^\nExpecting 'AMP', got 'PS'"
	if got, want := cleanErrorMessage(msg), "Parse error on line 2: ...lowchart LR  A --> ( Expecting 'AMP', got 'PS'"; got != want {
		t.Errorf("cleanErrorMessage = %q, want %q", got, want)
	}
	for src, want := range map[string]string{
		"flowchart LR\n  A-->B":                          " (flowchart)",
		"%%{init: {}}%%\nsequenceDiagram\n  A->>B: x":    " (sequenceDiagram)",
		"---\ntitle: T\n---\n%% note\nclassDiagram\n  A": " (classDiagram)",
		"": "",
	} {
		if got := diagramKind(src); got != want {
			t.Errorf("diagramKind(%q) = %q, want %q", src, got, want)
		}
	}
}
