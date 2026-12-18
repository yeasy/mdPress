package build

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/plantuml"
	"github.com/yeasy/mdpress/pkg/utils"
)

// PlantUMLCacheSubdir holds rendered diagrams under the mdpress cache root.
const PlantUMLCacheSubdir = "plantuml"

// plantUMLJarWarning keeps the "plantuml.jar ignored" notice to one line per
// process, however many builds a serve session runs.
var plantUMLJarWarning sync.Once

// PlantUMLOptions maps book.yaml's plantuml section onto renderer options.
// book.yaml may choose what PlantUML runs or reaches on this machine only when
// trust lets the book run code: plantuml.jar is code it could ship, so a
// remote project without --allow-plugins, --no-plugins and the reading
// preview all leave it out.
func PlantUMLOptions(cfg *config.BookConfig, trust TrustPolicy) plantuml.Options {
	opts := plantuml.Options{Server: cfg.PlantUML.Server, Jar: cfg.PlantUMLJarPath()}
	if !trust.Code {
		// `java -jar` on a jar the project chose is arbitrary code execution;
		// fall back to PLANTUML_JAR or plantuml on PATH, which the user chose.
		if opts.Jar != "" {
			hint := "this build runs none of the book's code"
			if !trust.Local && !trust.codeOff {
				hint = "pass --allow-plugins to trust a remote project"
			}
			plantUMLJarWarning.Do(func() {
				slog.Warn("Ignoring plantuml.jar from book.yaml: it would run code the project chose. "+
					"Using PLANTUML_JAR or plantuml on PATH instead ("+hint+").",
					slog.String("jar", cfg.PlantUML.Jar))
			})
			opts.Jar = ""
		}
		opts.RefuseLoopbackServer = true
	}
	if !utils.CacheDisabled() {
		opts.CacheDir = filepath.Join(utils.CacheRootDir(), PlantUMLCacheSubdir)
	}
	return opts
}

// PlantUMLUnavailableMessage is the one warning a book with diagrams gets when
// nothing can render them. build, validate and doctor all print it; a count
// of 0 means "unknown" (doctor only detects that blocks exist).
func PlantUMLUnavailableMessage(diagrams int, reason string) string {
	subject := "PlantUML diagrams are"
	switch {
	case diagrams == 1:
		subject = "1 PlantUML diagram is"
	case diagrams > 1:
		subject = fmt.Sprintf("%d PlantUML diagrams are", diagrams)
	}
	return fmt.Sprintf("%s published as code blocks: %s. To render them, %s", subject, reason, plantuml.InstallHint)
}

// PlantUMLAvailabilityWarning is validate's version of the build warning: it
// returns the message when the book has diagrams and nothing can render them,
// and "" otherwise. It only discovers the renderer; nothing is rendered.
func PlantUMLAvailabilityWarning(cfg *config.BookConfig, diagrams int) string {
	if diagrams == 0 {
		return ""
	}
	r := plantuml.New(PlantUMLOptions(cfg, LocalTrust()))
	if r.Available() {
		return ""
	}
	return PlantUMLUnavailableMessage(diagrams, r.Reason())
}

// plantUMLStage renders the PlantUML blocks of one pipeline run. Chapters are
// rendered by the parallel parse workers; the stage collects what could not
// be rendered so the pipeline can report it once, in chapter order.
type plantUMLStage struct {
	once     sync.Once
	renderer *plantuml.Renderer

	mu         sync.Mutex
	unrendered map[int]int      // chapter index -> blocks left as code (no renderer)
	failures   map[int][]string // chapter index -> per-diagram render errors
}

// rendererFor discovers the renderer on first use, so a book without
// diagrams never looks for one.
func (s *plantUMLStage) rendererFor(cfg *config.BookConfig, trust TrustPolicy, logger *slog.Logger) *plantuml.Renderer {
	s.once.Do(func() {
		s.renderer = plantuml.New(PlantUMLOptions(cfg, trust))
		switch s.renderer.Backend() {
		case plantuml.BackendServer:
			logger.Info("Rendering PlantUML diagrams on the configured server; their source is sent to it",
				slog.String("server", cfg.PlantUML.Server))
		case plantuml.BackendLocal:
			logger.Debug("Rendering PlantUML diagrams locally", slog.String("renderer", s.renderer.Describe()))
		}
	})
	return s.renderer
}

// renderPlantUML replaces the PlantUML blocks of a parsed chapter with inline
// SVG. It runs in a parse worker after the chapter is loaded.
func (p *chapterPipeline) renderPlantUML(ctx context.Context, job *parsedChapterData) {
	if job.err != nil {
		return
	}
	count := plantuml.CountDiagrams(job.htmlContent)
	if count == 0 {
		return
	}
	s := &p.plantUML
	r := s.rendererFor(p.Config, p.trust, p.Logger)
	if !r.Available() {
		s.mu.Lock()
		if s.unrendered == nil {
			s.unrendered = make(map[int]int)
		}
		s.unrendered[job.index] = count
		s.mu.Unlock()
		return
	}
	out, err := r.RenderHTML(ctx, job.htmlContent)
	if err != nil && ctx.Err() != nil {
		job.err = ctx.Err()
		return
	}
	job.htmlContent = out
	if err == nil {
		return
	}
	errs := []error{err}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		errs = joined.Unwrap()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures == nil {
		s.failures = make(map[int][]string)
	}
	for _, e := range errs {
		s.failures[job.index] = append(s.failures[job.index], e.Error())
	}
}

// plantUMLIssues reports, in chapter order, the diagrams that failed to
// render, and — once for the whole book — the diagrams left as code because
// no renderer is available.
func (p *chapterPipeline) plantUMLIssues(parsed []parsedChapterData) []projectIssue {
	s := &p.plantUML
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
				Rule:    "plantuml-render-failed",
				File:    chapterFileAt(parsed, idx),
				Message: "PlantUML diagram not rendered, published as code: " + msg,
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
			Rule:    "plantuml-not-rendered",
			File:    chapterFileAt(parsed, first),
			Message: PlantUMLUnavailableMessage(total, s.renderer.Reason()),
		})
	}
	s.unrendered, s.failures = nil, nil
	return issues
}

func chapterFileAt(parsed []parsedChapterData, idx int) string {
	if idx >= 0 && idx < len(parsed) {
		return parsed[idx].chDef.File
	}
	return ""
}

// typstPlantUML replaces PlantUML fences in a chapter's Markdown with the
// rendered diagram as an SVG image, for the Typst backend, which is generated
// from Markdown rather than from the chapter HTML. The image is a data: URI,
// which the Typst generator stages into a file under its root. Without a
// renderer the fences stay code blocks (the build has already said so).
func typstPlantUML(ctx context.Context, cfg *config.BookConfig, trust TrustPolicy, md string, logger *slog.Logger) string {
	if !strings.Contains(md, "plantuml") {
		return md
	}
	r := plantuml.New(PlantUMLOptions(cfg, trust))
	if !r.Available() {
		return md
	}
	return plantuml.RewriteMarkdownBlocks(md, func(code string) (string, bool) {
		if ctx.Err() != nil {
			return "", false
		}
		svg, err := r.RenderSVG(ctx, code)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				logger.Warn("PlantUML diagram not rendered in Typst output", slog.Any("error", err))
			}
			return "", false
		}
		return "![PlantUML diagram](data:image/svg+xml;base64," +
			base64.StdEncoding.EncodeToString([]byte(svg)) + ")", true
	})
}
