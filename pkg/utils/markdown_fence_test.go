package utils

import (
	"strings"
	"testing"
)

func TestFenceTracker(t *testing.T) {
	lines := []string{
		"see [real](real.md)", // 0 content
		"```go",               // 1 fence open
		"[fake](fake.md)",     // 2 code
		"```",                 // 3 fence close
		"[real2](real2.md)",   // 4 content
		"~~~",                 // 5 tilde fence open
		"![img](nope.png)",    // 6 code
		"~~~",                 // 7 tilde close
		"after",               // 8 content
	}
	wantCode := []bool{false, true, true, true, false, true, true, true, false}

	var f FenceTracker
	for i, line := range lines {
		if got := f.InCode(line); got != wantCode[i] {
			t.Errorf("line %d (%q): InCode = %v, want %v", i, line, got, wantCode[i])
		}
	}
}

func TestFenceTracker_NestedAndLongerFences(t *testing.T) {
	// A ``` line inside a ```` block is content, not a close.
	lines := []string{"````md", "```go", "```", "````", "out"}
	wantCode := []bool{true, true, true, true, false}

	var f FenceTracker
	for i, line := range lines {
		if got := f.InCode(line); got != wantCode[i] {
			t.Errorf("line %d (%q): InCode = %v, want %v", i, line, got, wantCode[i])
		}
	}
}

func TestExtractTitleSkipsFencedExamples(t *testing.T) {
	if got := ExtractTitle(strings.NewReader("~~~sh\n# comment\n~~~\n\n# Book\n")); got != "Book" {
		t.Errorf("title = %q", got)
	}
}
