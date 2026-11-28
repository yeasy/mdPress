package glossary

import "testing"

// RenderMarkdown is the glossary appendix for the Markdown-based (Typst)
// backend. Its output was previously assembled in cmd; this pins it byte for
// byte: a level-1 heading, then "**Name**: definition" paragraphs in the
// order RenderHTML uses, with the definition trimmed and an empty
// definition leaving just the bold name.
func TestRenderMarkdown(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "zeta", Definition: "Last letter."},
		{Name: "API", Definition: "  Application programming interface.  "},
		{Name: "Bare"},
		{Name: "alpha", Definition: "First letter."},
	}}
	want := "# Glossary\n\n" +
		"**alpha**: First letter.\n\n" +
		"**API**: Application programming interface.\n\n" +
		"**Bare**\n\n" +
		"**zeta**: Last letter.\n\n"
	if got := g.RenderMarkdown("Glossary"); got != want {
		t.Errorf("RenderMarkdown() =\n%q\nwant\n%q", got, want)
	}
}

func TestRenderMarkdownEmpty(t *testing.T) {
	if got := (&Glossary{}).RenderMarkdown("Glossary"); got != "" {
		t.Errorf("empty glossary rendered %q, want \"\"", got)
	}
	var g *Glossary
	if got := g.RenderMarkdown("Glossary"); got != "" {
		t.Errorf("nil glossary rendered %q, want \"\"", got)
	}
}

// Terms that differ only in case are ordered as RenderHTML orders them, so
// the Typst appendix and the HTML appendix list them identically.
func TestRenderMarkdownOrderMatchesRenderHTML(t *testing.T) {
	g := &Glossary{Terms: []Term{
		{Name: "go", Definition: "verb"},
		{Name: "Go", Definition: "language"},
	}}
	want := "# G\n\n**Go**: language\n\n**go**: verb\n\n"
	if got := g.RenderMarkdown("G"); got != want {
		t.Errorf("RenderMarkdown() = %q, want %q", got, want)
	}
}
