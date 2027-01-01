package cmd

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A book opens before its formulas are typeset. A reader never sees one that
// is not, neither then nor after the complete build or an edit.
func TestBookOpensBeforeItIsComplete(t *testing.T) {
	root := shelfOf(t)
	book := filepath.Join(root, "go")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(book, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("README.md", "# Start\n\n$a_{start}$\n")
	write("types.md", "# Types\n\n$$\\sum_{i=1}^{types} i$$\n")
	address := startBrowserPreview(t, root, false) + "/go"
	complete := func(name string) bool {
		text := getPage(t, address+name)
		_, text, _ = strings.Cut(text, `id="main-content"`)
		return strings.Contains(text, `class="katex"`)
	}
	for _, name := range []string{"/types.html", "/"} {
		if !complete(name) {
			t.Errorf("%s was served with a formula that is not typeset", name)
		}
	}
	// An edit counts, whether the complete build is done by then or not.
	write("errors.md", "# Errors\n\nQuokka $e_{edited}$\n")
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(getPage(t, address+"/errors.html"), "Quokka"); time.Sleep(25 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the edit never showed")
		}
	}
	for _, name := range []string{"/errors.html", "/types.html"} {
		if !complete(name) {
			t.Errorf("after the edit %s has a formula that is not typeset", name)
		}
	}
}

// A single book among others leads to them, and keeps its own address.
func TestBookServedAloneHasItsShelf(t *testing.T) {
	root := shelfOf(t)
	address := startBrowserPreview(t, filepath.Join(root, "go"), false)
	if page := getPage(t, address+"/types.html"); !strings.Contains(page, `href="/__mdpress_library/"`) {
		t.Error("the book does not lead to the other ones")
	}
	if list := getPage(t, address+"/__mdpress_library/"); !strings.Contains(list, "Learning Rust") {
		t.Errorf("the shelf lacks a book: %s", list)
	}
	if page := getPage(t, address+"/__mdpress_library/rust/"); !strings.Contains(page, "Learning Rust") || !strings.Contains(page, `href="/__mdpress_library/"`) {
		t.Errorf("the other book cannot be read: %s", page)
	}
	if exists(root, "rust", "_book") {
		t.Error("reading the other book wrote into its folder")
	}
}

// getPage waits for a book that is still being opened, as a browser does.
func getPage(t *testing.T, address string) string {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), " data-waiting>") {
		time.Sleep(25 * time.Millisecond)
		return getPage(t, address)
	}
	return string(text)
}
