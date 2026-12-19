package build

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/mermaid"
)

// rejectMarker makes fakeMermaidEngine reject a source. It is lowercase on
// purpose: tests tag sources with rand.Text(), whose base32 alphabet is A-Z and
// 2-7, so an uppercase marker such as "BAD" turned up inside a random tag
// ("ABQBADLQJ...") in roughly one run in 1,400 and failed
// TestPipelineRendersMermaid with "Parse error on line 2".
const rejectMarker = "bad!"

// fakeMermaidEngine draws a small SVG holding the source text, and rejects
// sources containing rejectMarker the way Mermaid rejects a syntax error.
type fakeMermaidEngine struct{ calls *atomic.Int64 }

func (e fakeMermaidEngine) Render(_ context.Context, id, source string, _ uint32) (string, error) {
	e.calls.Add(1)
	if strings.Contains(source, rejectMarker) {
		return "", &mermaid.DiagramError{Message: "Parse error on line 2"}
	}
	return fmt.Sprintf(`<svg id="%s" viewBox="0 0 50 20"><script>alert(1)</script><text>%s</text></svg>`,
		id, strings.ReplaceAll(source, "<", "&lt;")), nil
}

func (fakeMermaidEngine) Close() {}

// installFakeMermaid makes the build draw Mermaid diagrams with a fake
// engine, or, when startErr is set, behave as if Chrome could not start.
func installFakeMermaid(t *testing.T, startErr error) *atomic.Int64 {
	t.Helper()
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	calls := &atomic.Int64{}
	prev := NewMermaidRenderer
	NewMermaidRenderer = func(opts mermaid.Options) *mermaid.Renderer {
		opts.NewEngine = func(context.Context) (mermaid.Engine, error) {
			if startErr != nil {
				return nil, startErr
			}
			return fakeMermaidEngine{calls: calls}, nil
		}
		return mermaid.New(opts)
	}
	t.Cleanup(func() { NewMermaidRenderer = prev })
	return calls
}

// mermaidBook writes a three-chapter book; chapters one and three hold three
// Mermaid blocks between them. tag keeps the sources unique to the test, so
// the process-wide diagram cache cannot answer for the engine.
func mermaidBook(t *testing.T, tag, third string) *chapterPipeline {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"one.md":   "# One\n\n```mermaid\ngraph TD\n  A" + tag + " --> B\n```\n",
		"two.md":   "# Two\n\nNo diagrams here.\n",
		"three.md": "# Three\n\n```mermaid\ngraph TD\n  A" + tag + " --> B\n```\n\ntext\n\n```mermaid\n" + third + "\n```\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := &config.BookConfig{
		Book: config.BookMeta{Title: "Diagrams"},
		Chapters: []config.ChapterDef{
			{Title: "One", File: "one.md"},
			{Title: "Two", File: "two.md"},
			{Title: "Three", File: "three.md"},
		},
	}
	cfg.SetBaseDir(dir)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return newChapterPipeline(cfg, nil, nil, logger, nil)
}

func mermaidIssuesOf(issues []projectIssue) []projectIssue {
	var out []projectIssue
	for _, issue := range issues {
		if strings.HasPrefix(issue.Rule, "mermaid-not-") || strings.HasPrefix(issue.Rule, "mermaid-render") {
			out = append(out, issue)
		}
	}
	return out
}

func TestPipelineRendersMermaid(t *testing.T) {
	calls := installFakeMermaid(t, nil)
	tag := rand.Text() // Keep repeated runs independent of the process-wide cache.
	result, err := mermaidBook(t, tag, "sequenceDiagram\n  X"+tag+"->>Y: a < b").Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if issues := mermaidIssuesOf(result.Issues); len(issues) != 0 {
		t.Errorf("unexpected Mermaid issues: %+v", issues)
	}
	all := ""
	for _, ch := range result.Chapters {
		all += ch.Content
	}
	if got := strings.Count(all, `<div class="mermaid-diagram"><svg`); got != 3 {
		t.Errorf("rendered diagrams = %d, want 3:\n%s", got, all)
	}
	if strings.Contains(all, `class="mermaid"`) || strings.Contains(all, "<script") {
		t.Errorf("unrendered or unsanitized diagram in output:\n%s", all)
	}
	// The same source in two chapters is drawn once and gets two ids.
	if calls.Load() != 2 {
		t.Errorf("engine drew %d diagrams, want 2", calls.Load())
	}
	ids := regexp.MustCompile(`<svg id="([^"]+)"`).FindAllStringSubmatch(all, -1)
	seen := map[string]bool{}
	for _, m := range ids {
		if seen[m[1]] {
			t.Errorf("duplicate diagram id %s", m[1])
		}
		seen[m[1]] = true
	}
}

// Without Chrome, diagrams stay source blocks for the browser to draw, and
// the book gets exactly one note naming the reason and the fix.
func TestPipelineNotesOnceWithoutChrome(t *testing.T) {
	installFakeMermaid(t, errors.New("chrome not found"))
	result, err := mermaidBook(t, "nochrome", "graph LR\n  C --> D").Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	issues := mermaidIssuesOf(result.Issues)
	if len(issues) != 1 {
		t.Fatalf("Mermaid issues = %+v, want exactly one", issues)
	}
	got := issues[0]
	if got.Rule != "mermaid-not-prerendered" || got.File != "one.md" {
		t.Errorf("issue = %+v", got)
	}
	for _, want := range []string{"3 Mermaid diagrams", "chrome not found", "jsDelivr", "ePub", "Chromium"} {
		if !strings.Contains(got.Message, want) {
			t.Errorf("message lacks %q: %s", want, got.Message)
		}
	}
	if !strings.Contains(result.Chapters[0].Content, `<div class="mermaid">`) {
		t.Error("blocks should stay source blocks for the client-side loader")
	}
}

func TestPipelineReportsEachRejectedMermaidDiagram(t *testing.T) {
	installFakeMermaid(t, nil)
	result, err := mermaidBook(t, "rejected", "graph TD\n  "+rejectMarker+" -->").Process(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	issues := mermaidIssuesOf(result.Issues)
	if len(issues) != 1 {
		t.Fatalf("issues = %+v, want one", issues)
	}
	if issues[0].File != "three.md" || issues[0].Rule != "mermaid-render-failed" ||
		!strings.Contains(issues[0].Message, "diagram 2 (graph): Parse error on line 2") {
		t.Errorf("issue = %+v", issues[0])
	}
	three := result.Chapters[2].Content
	if strings.Count(three, `<div class="mermaid-diagram">`) != 1 || !strings.Contains(three, `<pre class="mermaid-source">`) {
		t.Errorf("chapter three should hold one rendered and one source code block:\n%s", three)
	}
}

func TestTypstMermaidEmbedsSVGImages(t *testing.T) {
	installFakeMermaid(t, nil)
	r := NewMermaidRenderer(MermaidOptions(nil))
	defer r.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	md := "# T\n\n```mermaid\ngraph TD\n  Typst --> Image\n```\n\n````markdown\n```mermaid\nexample\n```\n````\n\n```mermaid\n" + rejectMarker + "\n```\n"
	out := typstMermaid(context.Background(), r, md, "0:t.md", logger)
	img := regexp.MustCompile(`!\[Mermaid diagram\]\(data:image/svg\+xml;base64,([A-Za-z0-9+/=]+)\)`).FindStringSubmatch(out)
	if img == nil {
		t.Fatalf("no SVG image in:\n%s", out)
	}
	svg, err := base64.StdEncoding.DecodeString(img[1])
	if err != nil || !strings.Contains(string(svg), "Typst --&gt; Image") || strings.Contains(string(svg), "script") {
		t.Errorf("embedded SVG = %s (%v)", svg, err)
	}
	if !strings.Contains(out, "```mermaid\nexample\n```") {
		t.Error("a fence inside another code block was rewritten")
	}
	if !strings.Contains(out, "```mermaid\n"+rejectMarker+"\n```") {
		t.Error("a rejected diagram should stay a code block")
	}
}
