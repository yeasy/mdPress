package attachment

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveAnchorsAndEscapedExamples(t *testing.T) {
	const example = `<pre><code>&lt;a href="paper.pdf"&gt;Example&lt;/a&gt;</code></pre>`
	const marker = ` title="mdpress&#58;source"`
	const links = `<code><a href="paper.pdf"` + marker + `>Code</a></code>` +
		`<pre><a href="paper.pdf"` + marker + `>Pre</a></pre>` +
		`<svg><a href="paper.pdf"` + marker + `><text>A</text></a>` +
		`<a xlink:href="paper.pdf" xlink:title="mdpress:source"><text>B</text></a></svg>`
	const labels = `<code><span>Code</span></code><pre><span>Pre</span></pre>` +
		`<svg><g><text>A</text></g><g><text>B</text></g></svg>`
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "paper.pdf"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, got := range []string{PDFReferences(links + example), (Selection{}).Apply(links+example, root, ".")} {
		if got != labels+example {
			t.Errorf("unexpected labels: %s", got)
		}
	}
	downloads := (Selection{Mode: Include}).Apply(links+example, root, ".")
	got, err := Rewrite(downloads, root, ".", "site", func(File) (string, error) { return "published.pdf", nil })
	if err != nil || strings.Count(got, "published.pdf") != 4 || !strings.Contains(got, `xlink:href="published.pdf"`) || !strings.HasSuffix(got, example) {
		t.Fatalf("explicit downloads: %s; %v", got, err)
	}
	double := `<svg><a xlink:href="private.pdf" href="https://example.org">Public</a></svg>`
	if got := PDFReferences(double); got != `<svg><a href="https://example.org">Public</a></svg>` {
		t.Fatalf("kept a local fallback or lost the public URL: %s", got)
	}
}

func TestStaticSpellingFollowsFilesystem(t *testing.T) {
	for _, tc := range []struct{ real, linked string }{
		{"static/Books/Notes.pdf", "static/books/Notes.pdf"},
		{"static/Paper.pdf", "static/Paper.PDF"},
		{"static/café.pdf", "static/cafe\u0301.pdf"},
		{"static/Notes.pdf", "STATIC/Notes.pdf"},
	} {
		t.Run(tc.linked, func(t *testing.T) {
			root := t.TempDir()
			write := func(name string) {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write(tc.real)
			want := tc.real
			if _, err := os.Stat(filepath.Join(root, tc.linked)); os.IsNotExist(err) {
				// On a sensitive filesystem the two names are independent.
				write(tc.linked)
				want = tc.linked
			} else if err != nil {
				t.Fatal(err)
			}
			var visited string
			s := Selection{Visit: func(file string, included bool) {
				if included {
					t.Errorf("included a citation: %s", file)
				}
				visited = file
			}}
			s.Apply(`<a href="`+tc.linked+`" title="mdpress:source">Source</a>`, root, ".")
			if visited != want {
				t.Errorf("linked %q, inventoried %q, want %q", tc.linked, visited, want)
			}
			if strings.HasPrefix(tc.linked, "static/") {
				link := func(file string) string {
					u := url.URL{Path: strings.TrimPrefix(file, "static"), RawQuery: "lang=zh", Fragment: "page=2"}
					return `<a href="` + u.String() + `">Download</a>`
				}
				var inventory Inventory
				s.Visit = inventory.Visit
				if got := s.Apply(link(tc.linked), root, "."); got != link(want) || !inventory.Files[want] {
					t.Errorf("wrong site URL or attachment: %s, %v", got, inventory.Files)
				}
			}
		})
	}
}

func TestStaticNavigationAndDirectorySources(t *testing.T) {
	root := t.TempDir()
	const index = "static/help/index.html"
	for _, file := range []string{index, "static/Help.HTML", "guide/index.html", "guide/README.md", "static/LICENSE"} {
		name := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const suffix = "?lang=zh#part"
	for _, tc := range []struct{ dir, link, want, source string }{
		{".", "/help/", "/help/index.html", "/help/index.html"},
		{".", "help/index.html", "help/index.html", "/help/"},
		{".", "help/", "help/index.html", "static/help/"},
		{".", "static/help/", "help/index.html", "help/"},
		{"guide", "../static/help/", "../help/index.html", "../help/"},
		{"guide", "/help", "/help/index.html", "../help"},
	} {
		t.Run(tc.link, func(t *testing.T) {
			var inventory Inventory
			s := Selection{Visit: inventory.Visit, Navigation: inventory.Navigation}
			source := `<a href="` + tc.source + suffix + `" title="mdpress:source">Source</a>`
			if got := s.Apply(source, root, tc.dir); got != "<span>Source</span>" {
				t.Errorf("source not removed: %s", got)
			}
			if included, seen := inventory.Files[index]; !seen || included || len(inventory.Files) != 1 {
				t.Fatalf("expected only the excluded index: %v", inventory.Files)
			}
			link := `<a href="` + tc.link + suffix + `">Go</a>`
			if got := s.Apply(link, root, tc.dir); got != `<a href="`+tc.want+suffix+`">Go</a>` {
				t.Errorf("published link: %s", got)
			}
			if conflicts := inventory.Conflicts(); len(conflicts) != 1 || conflicts[0] != index {
				t.Errorf("expected index conflict: %v", conflicts)
			}
		})
	}
	var inventory Inventory
	s := Selection{Visit: inventory.Visit, Navigation: inventory.Navigation, SelectedFiles: true}
	const routes = `<a href="guide/">Chapter</a><a href="guide/README.md">Read</a><a href="guide/index.html">Local</a><a href="/missing/">Route</a><a href="/LICENSE">File</a>`
	if got := s.Apply(routes, root, "."); got != routes || len(inventory.pages) != 0 || len(inventory.Files) != 0 {
		t.Errorf("unexpected navigation changes: %s, %+v", got, inventory)
	}
	if got := s.Apply(`<a href="/missing/" title="mdpress:source">Missing</a>`, root, "."); got != "<span>Missing</span>" || len(inventory.Files) != 0 {
		t.Errorf("invented static index: %s, %+v", got, inventory)
	}
	const explicit = `<a href="static/Help.HTML?lang=zh#part">Go</a>`
	if got := s.Apply(explicit, root, "."); got != `<a href="Help.HTML?lang=zh#part">Go</a>` || !inventory.pages["static/Help.HTML"] {
		t.Errorf("bad relative page URL: %s, %+v", got, inventory)
	}
	const direct = `<a href="/help.html?lang=zh#part">Go</a>`
	want := direct
	if _, err := os.Stat(filepath.Join(root, "static/help.html")); err == nil {
		want = `<a href="/Help.HTML?lang=zh#part">Go</a>`
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if got := s.Apply(direct, root, "."); got != want {
		t.Errorf("site URL: got %s, want %s", got, want)
	}
}
