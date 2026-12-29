package exportrecord

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOutputIdentityFollowsFileNotProjectRootOrName(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	t.Setenv("MDPRESS_CACHE_DIR", cache)
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	parent := t.TempDir()
	docs := filepath.Join(parent, "docs")
	site := filepath.Join(docs, "site")
	if err := os.MkdirAll(site, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name string) string {
		t.Helper()
		if err := os.WriteFile(name, []byte("same content"), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	index := write(filepath.Join(site, "index.html"))
	page := write(filepath.Join(site, "second.html"))
	write(filepath.Join(site, "robots.txt"))
	write(filepath.Join(site, "external.html"))
	outside := write(filepath.Join(parent, "library.epub"))
	Remember(docs, map[string]string{"site": index, "epub": outside}, "index.html", "second.html")
	project := ForProject(parent)
	digest := contentDigest(page)
	for rel, want := range map[string]bool{
		"docs/site/index.html":    true,
		"docs/site/second.html":   true,
		"docs/site/robots.txt":    true,
		"docs/site/external.html": false,
		"library.epub":            false,
	} {
		if project.Matches(rel, digest) != want {
			t.Errorf("output status of %q should be %v", rel, want)
		}
	}
	if !ForProject(docs).Matches("site/second.html", digest) {
		t.Error("indexing docs/ must recognize the same output as its parent")
	}
	t.Setenv("MDPRESS_DISABLE_CACHE", "true")
	if ForProject(parent).Matches("docs/site/second.html", digest) {
		t.Error("disabled cache must not hide files")
	}
}

func TestVerifiedDownloadsKeepIndependentFilesAndReplacements(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", filepath.Join(t.TempDir(), "cache"))
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	root := t.TempDir()
	project := ForProject(root)
	write := func(rel, body string) string {
		t.Helper()
		name := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	digest := contentDigest(write("notes.txt", "unique"))
	dir := "assets/downloads/" + digest[:16] + "/"
	for _, file := range []string{"a b.txt", "a.pdf", "a.docx", "svg.txt", "empty.pdf", "external.pdf"} {
		write("web/"+dir+file, "unique")
	}
	write("web/"+dir+"wrong.txt", "independent")
	write("web/chapters/next.html", `<a href="../`+dir+`a%20b.txt">Notes</a><a href="../`+dir+`a.pdf#page=4">PDF</a><a href="../`+dir+`a.docx">Word</a><a href="../`+dir+`wrong.txt">Another</a>
<svg><a xlink:href="../`+dir+`svg.txt"><text>Text</text></a>
<a xlink:href="../`+dir+`empty.pdf#page=2"/>
<a xlink:href="../`+dir+`external.pdf" href="https://example.org">Web</a></svg>
<a xlink:href="../`+dir+`external.pdf">No link outside SVG</a>`)
	site := map[string]string{"site": write("web/index.html", "home")}
	Remember(root, site, "chapters/next.html")
	for _, file := range []string{"a b.txt", "a.pdf", "a.docx", "svg.txt", "empty.pdf"} {
		if !project.Matches("web/"+dir+file, digest) {
			t.Errorf("missing %s download receipt", file)
		}
	}
	if project.Matches("notes.txt", digest) || project.Matches("web/"+dir+"external.pdf", digest) ||
		project.Matches("web/"+dir+"wrong.txt", contentDigest(filepath.Join(root, "web", dir, "wrong.txt"))) {
		t.Fatal("unrelated file was marked as an export")
	}
	changed := contentDigest(write("web/"+dir+"a b.txt", "replaced"))
	Remember(root, site, "chapters/next.html")
	if project.Matches("web/"+dir+"a b.txt", changed) {
		t.Fatal("replacement document was hidden")
	}
}
