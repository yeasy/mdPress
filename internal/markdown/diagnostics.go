package markdown

import (
	"bytes"
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
)

// Diagnostic represents a document issue found during the build.
type Diagnostic struct {
	Rule    string
	Line    int
	Column  int
	Message string
	// WikiImage identifies simple Obsidian images to check against the current project.
	WikiImage string `json:",omitempty"`
}

var (
	orderedListMarkerPattern = regexp.MustCompile(`^(\s*)(\d+)([.)])\s+`)
	fenceLinePattern         = regexp.MustCompile(`^( {0,3})(` + "```" + `+|~~~+)([ \t]*)(.*)$`)
	gitBookTagPattern        = regexp.MustCompile(`\{%-?\s*(end)?(hint|tabs|tab|content-ref|page-ref|embed|file|code|swagger|api-method|include)\b`)
	inlineCodeSpanPattern    = regexp.MustCompile("`[^`]*`")
)

var mermaidDiagramPrefixes = []string{
	"architecture-beta",
	"block-beta",
	"c4component",
	"c4container",
	"c4context",
	"c4deployment",
	"c4dynamic",
	"classdiagram",
	"erdiagram",
	"flowchart",
	"gantt",
	"gitgraph",
	"journey",
	"kanban",
	"mindmap",
	"packet-beta",
	"pie",
	"quadrantchart",
	"requirementdiagram",
	"sankey-beta",
	"sequencediagram",
	"statediagram",
	"statediagram-v2",
	"timeline",
	"xychart-beta",
	"graph",
}

type sourceIndex struct {
	source     []byte
	lineStarts []int
}

func newSourceIndex(source []byte) *sourceIndex {
	starts := []int{0}
	for i, b := range source {
		if b == '\n' && i+1 < len(source) {
			starts = append(starts, i+1)
		}
	}
	return &sourceIndex{
		source:     source,
		lineStarts: starts,
	}
}

func (s *sourceIndex) lineCol(offset int) (int, int) {
	if len(s.lineStarts) == 0 {
		return 1, 1
	}
	if offset < 0 {
		offset = 0
	}
	if offset > len(s.source) {
		offset = len(s.source)
	}
	lineIdx, found := slices.BinarySearchFunc(s.lineStarts, offset, cmp.Compare)
	if !found {
		lineIdx--
	}
	if lineIdx < 0 {
		lineIdx = 0
	}
	lineStart := s.lineStarts[lineIdx]
	col := runeCountBytes(s.source[lineStart:offset]) + 1
	return lineIdx + 1, col
}

// collectDiagnostics collects structured warnings from a Markdown document.
func collectDiagnostics(document ast.Node, source []byte) []Diagnostic {
	index := newSourceIndex(source)
	lines := strings.Split(string(source), "\n")
	// Which lines are code, by goldmark's own block parser: fences inside
	// lists and blockquotes, fences that interrupt a paragraph, ```` runs and
	// indented blocks included. Examples of Markdown shown in code are
	// documentation, not content, and must not raise content warnings.
	isCode := sourceCodeLines(string(source), len(lines))
	diagnostics := collectOrderedListDiagnostics(lines, isCode)
	if bytes.Contains(source, []byte("![[")) {
		diagnostics = append(diagnostics, wikiEmbedDiagnostics(document, index)...)
	}
	diagnostics = append(diagnostics, collectMermaidDiagnostics(lines)...)
	diagnostics = append(diagnostics, collectUnclosedFenceDiagnostics(lines)...)
	diagnostics = append(diagnostics, collectLongHeadingDiagnostics(document, source, index)...)
	diagnostics = append(diagnostics, collectGitBookTagDiagnostics(lines, isCode)...)
	slices.SortStableFunc(diagnostics, func(a, b Diagnostic) int {
		if c := cmp.Compare(a.Line, b.Line); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Column, b.Column); c != 0 {
			return c
		}
		return cmp.Compare(a.Rule, b.Rule)
	})
	return diagnostics
}

// sourceCodeLines reports, for each of n lines (as strings.Split on "\n"
// yields them), whether it belongs to a code block.
func sourceCodeLines(md string, n int) []bool {
	isCode := make([]bool, n)
	copy(isCode, codeLines(md, splitLinesKeepEndings(md)))
	return isCode
}

func collectOrderedListDiagnostics(lines []string, isCode []bool) []Diagnostic {
	diagnostics := make([]Diagnostic, 0)

	lastMarkerByIndent := make(map[int]int)
	for i, rawLine := range lines {
		if isCode[i] {
			// A code block inside a list item does not end the list, and the
			// numbers of a list shown as an example are not this list's.
			continue
		}
		lineText := strings.TrimRight(rawLine, "\r")
		match := orderedListMarkerPattern.FindStringSubmatchIndex(lineText)
		if match == nil {
			if strings.TrimSpace(lineText) != "" {
				clear(lastMarkerByIndent)
			}
			continue
		}

		indentWidth := utf8.RuneCountInString(lineText[:match[2]])
		actual, err := strconv.Atoi(lineText[match[4]:match[5]])
		if err != nil {
			continue
		}
		column := utf8.RuneCountInString(lineText[:match[4]]) + 1

		for depth := range lastMarkerByIndent {
			if depth > indentWidth {
				delete(lastMarkerByIndent, depth)
			}
		}

		if prevMarker, ok := lastMarkerByIndent[indentWidth]; ok && (prevMarker != 1 || actual != 1) && actual != prevMarker+1 {
			diagnostics = append(diagnostics, Diagnostic{
				Rule:    "ordered-list-sequence",
				Line:    i + 1,
				Column:  column,
				Message: fmt.Sprintf("ordered list number out of sequence: expected %d, got %d", prevMarker+1, actual),
			})
		}
		lastMarkerByIndent[indentWidth] = actual
	}
	return diagnostics
}

type mermaidFence struct {
	startLine   int
	startColumn int
	content     []string
}

// collectUnclosedFenceDiagnostics reports a code fence that is never closed.
//
// Everything after the opening delimiter is swallowed into the code block, so
// the rest of the chapter silently disappears from the rendered page — no
// error, no warning, and the source still looks plausible. Mermaid fences are
// handled separately (with a more specific message), so they are skipped here
// to avoid reporting the same line twice.

// collectGitBookTagDiagnostics flags GitBook liquid tags ({% hint %},
// {% tabs %}, {% content-ref %}, ...) that survive into a build. mdpress does
// not render them — the raw tag ships to the reader as literal text — and the
// author gets no signal that "mdpress migrate" would have converted the file.
// Tags inside code fences or inline code spans are documentation about the
// syntax, not stray markup, and stay silent.
func collectGitBookTagDiagnostics(lines []string, isCode []bool) []Diagnostic {
	var diagnostics []Diagnostic
	for i, rawLine := range lines {
		if isCode[i] {
			continue
		}
		line := strings.TrimRight(rawLine, "\r")
		stripped := inlineCodeSpanPattern.ReplaceAllString(line, "")
		m := gitBookTagPattern.FindStringSubmatchIndex(stripped)
		if m == nil {
			continue
		}
		if m[2] != -1 {
			// Closing tags ({% endhint %}) always pair with an opening tag
			// that was already flagged; one warning per block is enough.
			continue
		}
		tag := stripped[m[4]:m[5]]
		diagnostics = append(diagnostics, Diagnostic{
			Rule:    "gitbook-tag",
			Line:    i + 1,
			Column:  strings.Index(line, "{%") + 1,
			Message: fmt.Sprintf("GitBook {%% %s %%} tag is not rendered and ships as literal text; run \"mdpress migrate\" to convert it", tag),
		})
	}
	return diagnostics
}

func collectUnclosedFenceDiagnostics(lines []string) []Diagnostic {
	var (
		openLine   int
		openColumn int
		fenceChar  byte
		fenceLen   int
		isMermaid  bool
		open       bool
	)

	for i, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		if !open {
			info, ok := parseFenceOpen(line)
			if !ok {
				continue
			}
			open = true
			openLine = i + 1
			openColumn = len(info.indent) + 1
			fenceChar = info.marker[0]
			fenceLen = len(info.marker)
			isMermaid = strings.EqualFold(firstFenceToken(info.rest), "mermaid")
			continue
		}
		if isFenceClose(line, fenceChar, fenceLen) {
			open = false
		}
	}

	if !open || isMermaid {
		return nil
	}
	return []Diagnostic{{
		Rule:    "unclosed-code-fence",
		Line:    openLine,
		Column:  openColumn,
		Message: "code block is never closed; everything after this line is rendered as code",
	}}
}

func collectMermaidDiagnostics(lines []string) []Diagnostic {
	diagnostics := make([]Diagnostic, 0)

	var current *mermaidFence
	var fenceChar byte
	var fenceLen int

	for i, rawLine := range lines {
		lineNo := i + 1
		line := strings.TrimRight(rawLine, "\r")

		if current == nil {
			info, ok := parseFenceOpen(line)
			if !ok {
				continue
			}
			if strings.EqualFold(firstFenceToken(info.rest), "mermaid") {
				current = &mermaidFence{
					startLine:   lineNo,
					startColumn: len(info.indent) + 1,
				}
				fenceChar = info.marker[0]
				fenceLen = len(info.marker)
			}
			continue
		}

		if isFenceClose(line, fenceChar, fenceLen) {
			diagnostics = append(diagnostics, validateMermaidFence(current)...)
			current = nil
			fenceChar = 0
			fenceLen = 0
			continue
		}

		current.content = append(current.content, line)
	}

	if current != nil {
		diagnostics = append(diagnostics, Diagnostic{
			Rule:    "mermaid-unclosed-fence",
			Line:    current.startLine,
			Column:  current.startColumn,
			Message: "Mermaid code block is unclosed, missing closing fence",
		})
	}

	return diagnostics
}

type fenceOpen struct {
	indent string
	marker string
	rest   string
}

func parseFenceOpen(line string) (fenceOpen, bool) {
	matches := fenceLinePattern.FindStringSubmatch(line)
	if matches == nil {
		return fenceOpen{}, false
	}
	return fenceOpen{
		indent: matches[1],
		marker: matches[2],
		rest:   strings.TrimSpace(matches[4]),
	}, true
}

func isFenceClose(line string, fenceChar byte, fenceLen int) bool {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return false
	}
	// Count consecutive fence characters at the start.
	count := 0
	for count < len(trimmed) && trimmed[count] == fenceChar {
		count++
	}
	// Closing fence must have at least as many fence chars as the opening.
	if count < fenceLen {
		return false
	}
	// Everything after the fence characters must be whitespace only.
	return strings.TrimRight(trimmed[count:], " \t") == ""
}

func firstFenceToken(rest string) string {
	if rest == "" {
		return ""
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func validateMermaidFence(block *mermaidFence) []Diagnostic {
	diagnostics := make([]Diagnostic, 0)

	firstLine, firstColumn, firstContent := firstMeaningfulMermaidLine(block)
	if firstContent == "" {
		diagnostics = append(diagnostics, Diagnostic{
			Rule:    "mermaid-empty",
			Line:    block.startLine,
			Column:  block.startColumn,
			Message: "Mermaid diagram is empty, nothing to render",
		})
		return diagnostics
	}

	if !isKnownMermaidDiagram(firstContent) {
		diagnostics = append(diagnostics, Diagnostic{
			Rule:    "mermaid-unknown-diagram",
			Line:    firstLine,
			Column:  firstColumn,
			Message: fmt.Sprintf("Mermaid diagram first statement is not a known diagram type: %q", firstContent),
		})
	}

	if mermaidBracketsBalance(firstContent) {
		if diag, ok := findMermaidBracketIssue(block); ok {
			diagnostics = append(diagnostics, diag)
		}
	}

	return diagnostics
}

func firstMeaningfulMermaidLine(block *mermaidFence) (int, int, string) {
	for i, line := range block.content {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "%%") {
			continue
		}
		col := utf8.RuneCountInString(line[:len(line)-len(strings.TrimLeft(line, " \t"))]) + 1
		return block.startLine + i + 1, col, trimmed
	}
	return 0, 0, ""
}

func isKnownMermaidDiagram(line string) bool {
	lower := strings.ToLower(strings.TrimSpace(line))
	for _, prefix := range mermaidDiagramPrefixes {
		if lower == prefix || strings.HasPrefix(lower, prefix+" ") {
			return true
		}
	}
	return false
}

// mermaidBracketsBalance reports whether brackets in this diagram type are
// expected to pair up. In an entity-relationship diagram the cardinality
// markers are unbalanced by design (CUSTOMER ||--o{ ORDER : places), and a
// mind map draws shapes with reversed or doubled ones ()bang(, )cloud(), so
// the balance check only raised false alarms there. Those diagrams are still
// checked for real by the Mermaid renderer itself.
func mermaidBracketsBalance(firstLine string) bool {
	lower := strings.ToLower(strings.TrimSpace(firstLine))
	for _, kind := range []string{"erdiagram", "mindmap"} {
		if lower == kind || strings.HasPrefix(lower, kind+" ") {
			return false
		}
	}
	return true
}

type mermaidBracket struct {
	char   rune
	line   int
	column int
}

func findMermaidBracketIssue(block *mermaidFence) (Diagnostic, bool) {
	stack := make([]mermaidBracket, 0)
	var quote rune

	for i, rawLine := range block.content {
		lineNo := block.startLine + i + 1
		line := strings.TrimRight(rawLine, "\r")
		if strings.HasPrefix(strings.TrimSpace(line), "%%") {
			continue
		}

		for byteIdx, r := range line {
			if quote != 0 {
				if r == quote {
					quote = 0
				}
				continue
			}

			if r == '"' || r == '\'' {
				quote = r
				continue
			}

			switch r {
			case '(', '[', '{':
				stack = append(stack, mermaidBracket{
					char:   r,
					line:   lineNo,
					column: utf8.RuneCountInString(line[:byteIdx]) + 1,
				})
			case ')', ']', '}':
				if len(stack) == 0 {
					return Diagnostic{
						Rule:    "mermaid-bracket-mismatch",
						Line:    lineNo,
						Column:  utf8.RuneCountInString(line[:byteIdx]) + 1,
						Message: fmt.Sprintf("Mermaid diagram bracket mismatch: unexpected %q", string(r)),
					}, true
				}
				open := stack[len(stack)-1]
				if !isMatchingBracket(open.char, r) {
					return Diagnostic{
						Rule:    "mermaid-bracket-mismatch",
						Line:    lineNo,
						Column:  utf8.RuneCountInString(line[:byteIdx]) + 1,
						Message: fmt.Sprintf("Mermaid diagram bracket mismatch: found %q, but nearest unclosed bracket is %q", string(r), string(open.char)),
					}, true
				}
				stack = stack[:len(stack)-1]
			}
		}
	}

	if len(stack) > 0 {
		open := stack[len(stack)-1]
		return Diagnostic{
			Rule:    "mermaid-bracket-mismatch",
			Line:    open.line,
			Column:  open.column,
			Message: fmt.Sprintf("Mermaid diagram unclosed bracket: missing closing bracket for %q", string(open.char)),
		}, true
	}

	return Diagnostic{}, false
}

func isMatchingBracket(open, close rune) bool {
	switch {
	case open == '(' && close == ')':
		return true
	case open == '[' && close == ']':
		return true
	case open == '{' && close == '}':
		return true
	default:
		return false
	}
}

func runeCountBytes(b []byte) int {
	return utf8.RuneCount(b)
}

// longHeadingThreshold is the character count that triggers a "heading too long" warning.
// Headings exceeding this length are likely created accidentally by Setext syntax:
// a `---` immediately after a paragraph (without a blank line) turns the paragraph into h2.
const longHeadingThreshold = 80

// collectLongHeadingDiagnostics detects abnormally long heading text.
// Such headings are typically caused by accidental Setext syntax in Markdown --
// when `---` follows a paragraph without a blank line, goldmark parses the
// paragraph text as an h2 heading. This causes serious issues for TOC and PDF layout.
func collectLongHeadingDiagnostics(document ast.Node, source []byte, index *sourceIndex) []Diagnostic {
	var diagnostics []Diagnostic

	for child := document.FirstChild(); child != nil; child = child.NextSibling() {
		heading, ok := child.(*ast.Heading)
		if !ok {
			continue
		}

		headingText := extractNodeText(heading, source)
		runeLen := utf8.RuneCountInString(headingText)
		if runeLen <= longHeadingThreshold {
			continue
		}

		line, column := 0, 0
		if lines := heading.Lines(); lines != nil && lines.Len() > 0 {
			line, column = index.lineCol(lines.At(0).Start)
		}

		// Truncate the text for the message to avoid overly long diagnostics.
		preview := headingText
		if runeLen > 60 {
			runes := []rune(headingText)
			preview = string(runes[:57]) + "..."
		}

		diagnostics = append(diagnostics, Diagnostic{
			Rule:   "heading-too-long",
			Line:   line,
			Column: column,
			Message: fmt.Sprintf(
				"heading text too long (%d chars): %q -- likely an accidental Setext heading (--- after paragraph parsed as h%d); add a blank line before ---",
				runeLen, preview, heading.Level),
		})
	}

	return diagnostics
}
