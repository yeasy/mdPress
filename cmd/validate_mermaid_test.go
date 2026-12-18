package cmd

import (
	"crypto/rand"
	"errors"
	"strings"
	"testing"
)

// validate render-checks diagrams with the build's renderer: what it rejects
// is what the build would publish as source, named with Mermaid's message.
func TestValidateReportsRejectedMermaidDiagram(t *testing.T) {
	calls := installFakeMermaid(t, nil)
	// A fresh tag keeps -count=N runs from being answered by the process-wide
	// diagram cache instead of the engine.
	tag := rand.Text()
	pipeline := mermaidBook(t, tag, "graph TD\n  "+tag+rejectMarker+" -->")
	issues, warnings, _, err := validateChapterContentAndSequence(pipeline.Config)
	if err != nil {
		t.Fatal(err)
	}
	var mermaidIssues []string
	for _, issue := range issues {
		if strings.Contains(issue, "Mermaid render check failed") {
			mermaidIssues = append(mermaidIssues, issue)
		}
	}
	if len(mermaidIssues) != 1 || !strings.Contains(mermaidIssues[0], "three.md") ||
		!strings.Contains(mermaidIssues[0], "Parse error on line 2") {
		t.Errorf("issues = %q", issues)
	}
	for _, w := range warnings {
		if strings.Contains(w, "Mermaid") {
			t.Errorf("unexpected Mermaid warning: %s", w)
		}
	}
	if calls.Load() != 2 {
		t.Errorf("engine drew %d diagrams, want 2 (one source is shared)", calls.Load())
	}
}

// Without Chrome, validate cannot check diagrams; it says so once as a
// warning instead of failing every chapter that has one.
func TestValidateWarnsOnceWhenMermaidCannotBeChecked(t *testing.T) {
	installFakeMermaid(t, errors.New("chrome not found"))
	pipeline := mermaidBook(t, "validate-nochrome", "graph LR\n  C --> D")
	issues, warnings, _, err := validateChapterContentAndSequence(pipeline.Config)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		if strings.Contains(issue, "Mermaid") {
			t.Errorf("unexpected Mermaid issue: %s", issue)
		}
	}
	var notes []string
	for _, w := range warnings {
		if strings.Contains(w, "Mermaid") {
			notes = append(notes, w)
		}
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "3 Mermaid diagrams") ||
		!strings.Contains(notes[0], "chrome not found") || !strings.Contains(notes[0], "not checked") {
		t.Errorf("warnings = %q", warnings)
	}
}
