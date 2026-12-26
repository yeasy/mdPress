package utils

import (
	"slices"
	"testing"
)

// Parsing stops at the last image, and what looks like one but is none does
// not hide those before it.
func TestHTMLImagesFindsAllOfThem(t *testing.T) {
	for content, want := range map[string][]string{
		"":                       nil,
		"<p>no pictures < here":  nil,
		"text <im":               nil,
		`<img src="a.png">`:      {"a.png"},
		`<p><IMG SRC="a.png"/>x`: {"a.png"},
		`<img src="a.png"><code><img src="b.png"></code>`:                     {"a.png"},
		`<code>&lt;x</code><ImG src="a.png"><p><img src="b.png"><p>after</p>`: {"a.png", "b.png"},
		`<img src="a.png"><!-- <img src="b.png"> --><imgx src="c.png">`:       {"a.png"},
		`<img alt="<img src='b.png'>" src="a.png"> 1 < 2`:                     {"a.png"},
	} {
		var got []string
		for img := range HTMLImages(content) {
			got = append(got, img.Src)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: got %v, want %v", content, got, want)
		}
	}
}
