package utils

import (
	"math/rand"
	"testing"
)

// ReplaceHTMLTags must strip exactly what HTMLTagPattern matches.
func TestReplaceHTMLTagsMatchesPattern(t *testing.T) {
	cases := []string{
		"", "plain", "<p>a</p>", `<a href="x>y">t</a>`, `<a title='q"'>t</a>`, `a < b > c`,
		`<a href="open>`, `1 < 2`, `<<b>>`, `<img alt='x'/>`, "<p\n class=\"c\">z</p>", `<"">`, `x<'>'y`,
	}
	pieces := []string{"<", ">", `"`, "'", "a", " ", "p", "=", "/", "中", "\n"}
	random := rand.New(rand.NewSource(1))
	for range 20000 {
		var s []byte
		for range random.Intn(14) {
			s = append(s, pieces[random.Intn(len(pieces))]...)
		}
		cases = append(cases, string(s))
	}
	for _, input := range cases {
		for _, repl := range []string{"", " "} {
			if got, want := ReplaceHTMLTags(input, repl), HTMLTagPattern.ReplaceAllString(input, repl); got != want {
				t.Fatalf("ReplaceHTMLTags(%q, %q) = %q, want %q", input, repl, got, want)
			}
		}
	}
}
