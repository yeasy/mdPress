package markdown

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseWithDiagnosticsOrderedListGap(t *testing.T) {
	parser := NewParser()
	md := "1. 第一项\n3. 第三项\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diagnostics))
	}
	if diagnostics[0].Rule != "ordered-list-sequence" {
		t.Fatalf("unexpected rule: %s", diagnostics[0].Rule)
	}
	if diagnostics[0].Line != 2 || diagnostics[0].Column != 1 {
		t.Fatalf("unexpected position: %d:%d", diagnostics[0].Line, diagnostics[0].Column)
	}
}

func TestParseWithDiagnosticsOrderedListAllowsAllOnes(t *testing.T) {
	parser := NewParser()
	md := "1. 第一项\n1. 第二项\n1. 第三项\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	for _, diag := range diagnostics {
		if diag.Rule == "ordered-list-sequence" {
			t.Fatalf("did not expect ordered-list warning: %+v", diag)
		}
	}
}

func TestParseWithDiagnosticsMermaidUnknownDiagram(t *testing.T) {
	parser := NewParser()
	md := "```mermaid\nnot-a-diagram\n```\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diagnostics))
	}
	if diagnostics[0].Rule != "mermaid-unknown-diagram" {
		t.Fatalf("unexpected rule: %s", diagnostics[0].Rule)
	}
	if diagnostics[0].Line != 2 || diagnostics[0].Column != 1 {
		t.Fatalf("unexpected position: %d:%d", diagnostics[0].Line, diagnostics[0].Column)
	}
}

func TestParseWithDiagnosticsMermaidBracketMismatch(t *testing.T) {
	parser := NewParser()
	md := "```mermaid\ngraph TD\n    A[Start --> B\n```\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	found := false
	for _, diag := range diagnostics {
		if diag.Rule == "mermaid-bracket-mismatch" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected mermaid bracket diagnostic, got %+v", diagnostics)
	}
}

func TestParseWithDiagnosticsMermaidUnclosedFence(t *testing.T) {
	parser := NewParser()
	md := "```mermaid\ngraph TD\n    A-->B\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(diagnostics) != 1 {
		t.Fatalf("expected 1 diagnostic, got %d", len(diagnostics))
	}
	if diagnostics[0].Rule != "mermaid-unclosed-fence" {
		t.Fatalf("unexpected rule: %s", diagnostics[0].Rule)
	}
	if diagnostics[0].Line != 1 || diagnostics[0].Column != 1 {
		t.Fatalf("unexpected position: %d:%d", diagnostics[0].Line, diagnostics[0].Column)
	}
}

func TestParseWithDiagnosticsHeadingTooLong(t *testing.T) {
	parser := NewParser()
	// Simulate a Setext heading: a long paragraph followed by --- (no blank line)
	// Goldmark treats the paragraph + --- as a Setext h2 heading.
	longText := "这是一段非常长的文字，它本来应该是普通段落，但因为后面紧跟了三个短横线而没有空行，所以被错误地解析为了 Setext 风格的二级标题，这会严重影响目录的生成质量。"
	md := longText + "\n---\n\n正常段落。\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	found := false
	for _, diag := range diagnostics {
		if diag.Rule == "heading-too-long" {
			found = true
			if diag.Line != 1 {
				t.Errorf("expected line 1, got %d", diag.Line)
			}
			break
		}
	}
	if !found {
		t.Fatalf("expected heading-too-long diagnostic, got %+v", diagnostics)
	}
}

func TestParseWithDiagnosticsNormalHeadingNoWarning(t *testing.T) {
	parser := NewParser()
	md := "# 正常标题\n\n这是正常段落。\n\n## 另一个标题\n\n还有内容。\n"

	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	for _, diag := range diagnostics {
		if diag.Rule == "heading-too-long" {
			t.Fatalf("did not expect heading-too-long for normal headings, got: %+v", diag)
		}
	}
}

func TestIsMatchingBracket(t *testing.T) {
	tests := []struct {
		open  rune
		close rune
		want  bool
	}{
		{'(', ')', true},
		{'[', ']', true},
		{'{', '}', true},
		{'(', ']', false},
		{'(', '}', false},
		{'[', ')', false},
		{'[', '}', false},
		{'{', ')', false},
		{'{', ']', false},
		{'<', '>', false},
		{')', '(', false},
	}
	for _, tt := range tests {
		name := string(tt.open) + string(tt.close)
		t.Run(name, func(t *testing.T) {
			got := isMatchingBracket(tt.open, tt.close)
			if got != tt.want {
				t.Errorf("isMatchingBracket(%q, %q) = %v, want %v",
					tt.open, tt.close, got, tt.want)
			}
		})
	}
}

func TestFindMermaidBracketIssueComprehensive(t *testing.T) {
	tests := []struct {
		name     string
		content  []string
		wantDiag bool
		wantRule string
	}{
		{
			name:     "balanced brackets",
			content:  []string{"graph TD", "    A[Start] --> B(End)"},
			wantDiag: false,
		},
		{
			name:     "nested brackets",
			content:  []string{"graph TD", "    A[Start {inner}] --> B"},
			wantDiag: false,
		},
		{
			name:     "unclosed bracket",
			content:  []string{"graph TD", "    A[Start --> B"},
			wantDiag: true,
			wantRule: "mermaid-bracket-mismatch",
		},
		{
			name:     "unexpected closing bracket",
			content:  []string{"graph TD", "    A] --> B"},
			wantDiag: true,
			wantRule: "mermaid-bracket-mismatch",
		},
		{
			name:     "mismatched pair",
			content:  []string{"graph TD", "    A[Start) --> B"},
			wantDiag: true,
			wantRule: "mermaid-bracket-mismatch",
		},
		{
			name:     "brackets in quotes ignored",
			content:  []string{`graph TD`, `    A["text with [ and ]"] --> B`},
			wantDiag: false,
		},
		{
			name:     "comment lines skipped",
			content:  []string{"graph TD", "    %% A[unclosed", "    B[OK]"},
			wantDiag: false,
		},
		{
			name:     "interleaved bracket types",
			content:  []string{"graph TD", "    A[text](link){style} --> B"},
			wantDiag: false,
		},
		{
			name:     "empty content",
			content:  []string{},
			wantDiag: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			block := &mermaidFence{
				startLine: 1,
				content:   tt.content,
			}
			diag, found := findMermaidBracketIssue(block)
			if found != tt.wantDiag {
				t.Errorf("findMermaidBracketIssue() found = %v, want %v; diag = %+v",
					found, tt.wantDiag, diag)
			}
			if found && tt.wantRule != "" && diag.Rule != tt.wantRule {
				t.Errorf("rule = %q, want %q", diag.Rule, tt.wantRule)
			}
		})
	}
}

// TestIsFenceCloseComprehensive tests isFenceClose with table-driven test cases.
func TestIsFenceCloseComprehensive(t *testing.T) {
	tests := []struct {
		name           string
		line           string
		fenceChar      byte
		fenceLen       int
		expectedResult bool
	}{
		{
			name:           "exact fence length match with backticks",
			line:           "```",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "exact fence length match with tildes",
			line:           "~~~",
			fenceChar:      '~',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "longer closing fence than opening",
			line:           "`````",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "too short closing fence",
			line:           "``",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: false,
		},
		{
			name:           "wrong fence character",
			line:           "~~~",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: false,
		},
		{
			name:           "closing fence with trailing whitespace",
			line:           "```   ",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "closing fence with trailing tabs",
			line:           "```\t\t",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "closing fence with trailing non-whitespace",
			line:           "```text",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: false,
		},
		{
			name:           "no leading spaces - 0 leading spaces",
			line:           "```",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "1 leading space valid",
			line:           " ```",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "2 leading spaces valid",
			line:           "  ```",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "3 leading spaces valid",
			line:           "   ```",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "4 leading spaces invalid",
			line:           "    ```",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: false,
		},
		{
			name:           "leading spaces with trailing whitespace",
			line:           "  ```  ",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: true,
		},
		{
			name:           "leading spaces with trailing non-whitespace",
			line:           "  ```text",
			fenceChar:      '`',
			fenceLen:       3,
			expectedResult: false,
		},
		{
			name:           "fence length 4 with exact match",
			line:           "````",
			fenceChar:      '`',
			fenceLen:       4,
			expectedResult: true,
		},
		{
			name:           "fence length 4 with longer closing",
			line:           "`````",
			fenceChar:      '`',
			fenceLen:       4,
			expectedResult: true,
		},
		{
			name:           "fence length 4 with shorter closing",
			line:           "```",
			fenceChar:      '`',
			fenceLen:       4,
			expectedResult: false,
		},
	}

	for _, test := range tests {
		result := isFenceClose(test.line, test.fenceChar, test.fenceLen)
		if result != test.expectedResult {
			t.Errorf("%s: expected %v, got %v (line=%q, char=%c, len=%d)",
				test.name, test.expectedResult, result, test.line, test.fenceChar, test.fenceLen)
		}
	}
}

// TestCollectUnclosedFenceDiagnostics covers a silent content-loss case: an
// unterminated fence swallows the rest of the chapter into the code block, so
// the remaining sections vanish from the rendered page with no error and a
// source file that still looks plausible.
func TestCollectUnclosedFenceDiagnostics(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		wantRule bool
	}{
		{
			name:     "unterminated fence is reported",
			source:   "# T\n\nbefore\n\n```go\nfunc x() {}\n\nafter\n",
			wantRule: true,
		},
		{
			name:     "closed fence is fine",
			source:   "# T\n\n```go\nfunc x() {}\n```\n\nafter\n",
			wantRule: false,
		},
		{
			name:     "tilde fence is tracked too",
			source:   "# T\n\n~~~\nbody\n",
			wantRule: true,
		},
		{
			// Mermaid has its own, more specific diagnostic; reporting both
			// would name the same line twice.
			name:     "unterminated mermaid fence is left to the mermaid check",
			source:   "# T\n\n```mermaid\nflowchart LR\n",
			wantRule: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := collectUnclosedFenceDiagnostics(strings.Split(tt.source, "\n"))
			if tt.wantRule && len(got) == 0 {
				t.Error("expected an unclosed-code-fence diagnostic")
			}
			if !tt.wantRule && len(got) != 0 {
				t.Errorf("unexpected diagnostics: %+v", got)
			}
		})
	}
}

// TestGitBookTagDiagnostics: raw GitBook liquid tags ship as literal text with
// no signal that migrate would convert them; fenced or inline-code examples of
// the syntax must stay silent.
func TestGitBookTagDiagnostics(t *testing.T) {
	src := "# T\n\n" +
		"{% hint style=\"info\" %}\nBe careful.\n{% endhint %}\n\n" +
		"```\n{% tabs %}\n```\n\n" +
		"Use `{% embed %}` for embeds.\n\n" +
		"{% content-ref url=\"a.md\" %}\n"
	p := NewParser()
	_, _, diags, err := p.ParseWithDiagnostics([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range diags {
		if d.Rule == "gitbook-tag" {
			got = append(got, fmt.Sprintf("%d:%s", d.Line, d.Message))
		}
	}
	if len(got) != 2 {
		t.Fatalf("want 2 gitbook-tag diagnostics (hint, content-ref — endhint pairs with hint), got %d: %v", len(got), got)
	}
	if !strings.Contains(got[0], "{% hint %}") || !strings.Contains(got[0], "mdpress migrate") {
		t.Errorf("first diagnostic should name the tag and the fix, got %q", got[0])
	}
	for _, g := range got {
		if strings.Contains(g, "tabs") || strings.Contains(g, "embed") {
			t.Errorf("fenced/inline-code examples must not be flagged: %q", g)
		}
	}
}

// ER cardinality markers and mind-map shapes use unbalanced brackets by
// design; the balance check used to flag every such diagram.
func TestParseWithDiagnosticsMermaidUnbalancedByDesign(t *testing.T) {
	parser := NewParser()
	for name, md := range map[string]string{
		"er":      "```mermaid\nerDiagram\n    CUSTOMER ||--o{ ORDER : places\n    ORDER }|..|{ LINE-ITEM : contains\n```\n",
		"mindmap": "```mermaid\nmindmap\n  root((mdpress))\n    )Cloud(\n    ))Bang((\n```\n",
	} {
		_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
		if err != nil {
			t.Fatalf("%s: parse failed: %v", name, err)
		}
		for _, diag := range diagnostics {
			if diag.Rule == "mermaid-bracket-mismatch" {
				t.Errorf("%s: false bracket diagnostic: %+v", name, diag)
			}
		}
	}
}

// Markdown shown inside code is documentation: a nested list example in a
// fence, or a fence inside a list item, must not raise content warnings.
func TestParseWithDiagnosticsSkipsCodeExamples(t *testing.T) {
	parser := NewParser()
	md := "1. Step one\n\n   ```markdown\n   1. a\n   1. b\n   ```\n\n2. Step two\n\n" +
		"```markdown\n1. First\n2. Second\n   1. Nested\n   2. Nested\n3. Third\n```\n\n" +
		"GitBook:\n```\n{% hint style=\"danger\" %}\nx\n{% endhint %}\n```\n"
	_, _, diagnostics, err := parser.ParseWithDiagnostics([]byte(md))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diagnostics {
		if d.Rule == "ordered-list-sequence" || d.Rule == "gitbook-tag" {
			t.Errorf("false diagnostic inside code: %+v", d)
		}
	}
}
