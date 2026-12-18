package cmd

import (
	"context"
	"fmt"

	"github.com/yeasy/mdpress/internal/build"
	"github.com/yeasy/mdpress/internal/mermaid"
)

// mermaidValidator render-checks Mermaid diagrams for `mdpress validate` with
// the renderer the build uses: the vendored Mermaid in headless Chrome, with
// the same settings and the same cache. A diagram validate accepts is
// therefore one the build draws, and validate needs no network. Chrome is
// started on the first diagram that is not cached, once per run.
type mermaidValidator struct {
	renderer *mermaid.Renderer
	// unavailable is why diagrams could not be checked; unchecked counts them.
	unavailable error
	unchecked   int
}

func newMermaidValidator() *mermaidValidator {
	return &mermaidValidator{renderer: build.NewMermaidRenderer(build.MermaidOptions(nil))}
}

// check renders the diagrams of one chapter and returns an issue for each
// one Mermaid rejects.
func (v *mermaidValidator) check(ctx context.Context, htmlContent string, index int, file string) []string {
	res, err := v.renderer.RenderHTML(ctx, htmlContent, build.MermaidScope(index, file))
	if err != nil {
		return []string{fmt.Sprintf("Mermaid render check failed in %s: %v", file, err)}
	}
	var issues []string
	for _, f := range res.Failures {
		issues = append(issues, fmt.Sprintf("Mermaid render check failed in %s: %v", file, f))
	}
	if res.Unavailable != nil {
		v.unavailable = res.Unavailable
		v.unchecked += res.Diagrams - res.Rendered - len(res.Failures)
	}
	return issues
}

// warning returns the note for diagrams that could not be checked, or "".
func (v *mermaidValidator) warning() string {
	if v.unavailable == nil || v.unchecked == 0 {
		return ""
	}
	return build.MermaidUnavailableMessage(v.unchecked, v.unavailable) +
		"; their syntax was not checked"
}

func (v *mermaidValidator) close() { v.renderer.Close() }
