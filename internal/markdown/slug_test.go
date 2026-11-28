package markdown

import (
	"strings"
	"testing"
)

// TestGenerateHeadingIDMatchesGitHub pins GitHub's heading slug algorithm
// (github-slugger), which GitHub and GitBook-style books link against:
// lower-case, keep letters, marks, numbers, connector punctuation ("_") and
// "-", turn each space into "-", drop everything else. "## my_func" used to
// become "myfunc", so every [link](#my_func) was dead.
func TestGenerateHeadingIDMatchesGitHub(t *testing.T) {
	cases := map[string]string{
		"my_func":                "my_func",
		"snake_case_name()":      "snake_case_name",
		"Hello, World!":          "hello-world",
		"Foo & Bar":              "foo--bar",
		"C++ & C#":               "c--c",
		"API v2.0":               "api-v20",
		"4.1 归纳法与机器学习":           "41-归纳法与机器学习",
		"Café au lait":           "café-au-lait",
		"नमस्ते दुनिया":          "नमस्ते-दुनिया",
		"Emoji 🚀 launch":         "emoji--launch",
		"-leading and trailing-": "-leading-and-trailing-",
		"en – dash":              "en--dash",
		"  padded  ":             "padded",
		"!!!":                    "heading",
	}
	for in, want := range cases {
		if got := generateHeadingID(in); got != want {
			t.Errorf("generateHeadingID(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestHeadingIDKeepsUnderscoreEndToEnd checks the rendered page.
func TestHeadingIDKeepsUnderscoreEndToEnd(t *testing.T) {
	html, headings, err := NewParser().Parse([]byte("## my_func\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(headings) != 1 || headings[0].ID != "my_func" {
		t.Errorf("headings = %+v", headings)
	}
	if want := `<h2 id="my_func">`; !strings.Contains(html, want) {
		t.Errorf("html = %s, want %s", html, want)
	}
}
