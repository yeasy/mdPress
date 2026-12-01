package markdown

import (
	"strings"
	"testing"
)

// markCode is a ProcessOutsideCode callback that makes every byte it is
// handed visible: it upper-cases the text, so whatever stays lower case was
// classified as code.
func markCode(s string) string { return strings.ToUpper(s) }

// TestProcessOutsideCodeSkipsIndentedCode pins that CommonMark indented code
// blocks are code, like fenced ones: variables and math used to be replaced
// inside them.
func TestProcessOutsideCodeSkipsIndentedCode(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{
			name: "indented block after a paragraph",
			in:   "text\n\n    code {{ x }}\n    more\n\ntext\n",
			want: "TEXT\n\n    code {{ x }}\n    more\n\nTEXT\n",
		},
		{
			name: "tab-indented block",
			in:   "text\n\n\tcode\n\ntext\n",
			want: "TEXT\n\n\tcode\n\nTEXT\n",
		},
		{
			name: "blank lines inside the block stay code",
			in:   "a\n\n    one\n\n    two\nb\n",
			want: "A\n\n    one\n\n    two\nB\n",
		},
		{
			// An indented line right after a paragraph line is a lazy
			// continuation, not code.
			name: "paragraph continuation is not code",
			in:   "text\n    continued\n",
			want: "TEXT\n    CONTINUED\n",
		},
		{
			// A list item's content is indented but is not code.
			name: "list item paragraphs are not code",
			in:   "1. item\n\n    still the item\n",
			want: "1. ITEM\n\n    STILL THE ITEM\n",
		},
		{
			name: "code nested in a list item",
			in:   "- item\n\n        code in item\n",
			want: "- ITEM\n\n        code in item\n",
		},
		{
			name: "fenced code in a list item",
			in:   "1. item\n\n    ```\n    code\n    ```\n\nafter\n",
			want: "1. ITEM\n\n    ```\n    code\n    ```\n\nAFTER\n",
		},
		{
			name: "fence on a list item's first line",
			in:   "- ```\n  code\n  ```\n- next\n",
			want: "- ```\n  code\n  ```\n- NEXT\n",
		},
		{
			name: "fenced code in a blockquote",
			in:   "> quote\n> ```\n> code\n> ```\n\nafter\n",
			want: "> QUOTE\n> ```\n> code\n> ```\n\nAFTER\n",
		},
		{
			name: "footnote continuation paragraph is not code",
			in:   "a[^1]\n\n[^1]: note\n\n    second paragraph\n",
			want: "A[^1]\n\n[^1]: NOTE\n\n    SECOND PARAGRAPH\n",
		},
		{
			name: "fenced code still skipped",
			in:   "a\n```go\nx := 1\n```\nb\n",
			want: "A\n```go\nx := 1\n```\nB\n",
		},
		{
			name: "unclosed fence runs to the end",
			in:   "a\n~~~\nx\ny\n",
			want: "A\n~~~\nx\ny\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProcessOutsideCode(tc.in, markCode); got != tc.want {
				t.Errorf("ProcessOutsideCode(%q)\n got %q\nwant %q", tc.in, got, tc.want)
			}
		})
	}
}

// BenchmarkProcessOutsideCode measures code detection on a ~270 KB chapter.
func BenchmarkProcessOutsideCode(b *testing.B) {
	var sb strings.Builder
	for sb.Len() < 270*1024 {
		sb.WriteString("Some prose with $x$ and {{ book.title }}.\n\n    indented code\n\n```go\nfenced()\n```\n\n- item\n\n    item para\n\n")
	}
	src := sb.String()
	b.SetBytes(int64(len(src)))
	for i := 0; i < b.N; i++ {
		_ = ProcessOutsideCode(src, func(s string) string { return s })
	}
}

// TestMathNotTokenizedInIndentedCode pins the math-side effect: a formula in
// an indented code block is left as source text.
func TestMathNotTokenizedInIndentedCode(t *testing.T) {
	m := newMathPreprocessor()
	got := m.preprocess("Text $x$.\n\n    echo $HOME $PATH\n")
	if !strings.Contains(got, "    echo $HOME $PATH\n") || len(m.inlines) != 1 {
		t.Errorf("preprocess = %q (inlines %q)", got, m.inlines)
	}
}
