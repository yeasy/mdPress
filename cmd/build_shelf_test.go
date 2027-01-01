package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setBuildFlags(t *testing.T, format, output, as string) {
	t.Helper()
	oldFormat, oldOutput, oldAs, oldQuiet := buildFormat, buildOutput, openFolderAs, quiet
	t.Cleanup(func() { buildFormat, buildOutput, openFolderAs, quiet = oldFormat, oldOutput, oldAs, oldQuiet })
	buildFormat, buildOutput, openFolderAs, quiet = format, output, as, true
}

func TestBuildShelf(t *testing.T) {
	root := shelfOf(t)
	setBuildFlags(t, "site", "", "")
	if err := executeBuild(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if !exists(root, "go", "_book", "types.html") || !exists(root, "rust", "_book", "index.html") {
		t.Error("a book was not built in its own folder")
	}
	if exists(root, "_book") || exists(root, "notes", "_book") {
		t.Error("the folder or its notes were built as a book")
	}

	// One broken book does not keep the others from being built.
	if err := os.RemoveAll(filepath.Join(root, "rust", "_book")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go", "book.yaml"), []byte("book: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := executeBuild(t.Context(), root)
	if err == nil || !strings.Contains(err.Error(), "1 of 2 books failed") || !strings.Contains(err.Error(), "go: ") {
		t.Errorf("a failed book is reported as %v", err)
	}
	if !exists(root, "rust", "_book", "index.html") {
		t.Error("the book after the broken one was not built")
	}
}

func TestBuildShelfRefusesOneOutput(t *testing.T) {
	root := shelfOf(t)
	out := filepath.Join(t.TempDir(), "out")
	setBuildFlags(t, "site", out, "")
	err := executeBuild(t.Context(), root)
	if err == nil || !strings.Contains(err.Error(), "--output") || !strings.Contains(err.Error(), "--as book") {
		t.Errorf("--output with a library gives %v", err)
	}
	if exists(out) || exists(root, "go", "_book") {
		t.Error("a refused build wrote something")
	}
	openFolderAs = asBook
	if err := executeBuild(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if !exists(out, "index.html") || exists(root, "go", "_book") {
		t.Error("--as book does not merge the folder into one site")
	}
}

func TestBuildWithSummaryIsOneBook(t *testing.T) {
	root, out := shelfOf(t), filepath.Join(t.TempDir(), "out")
	setBuildFlags(t, "site", out, "")
	old := buildSummary
	t.Cleanup(func() { buildSummary = old })
	buildSummary = filepath.Join(root, "order.md")
	if err := os.WriteFile(buildSummary, []byte("* [Types](go/types.md)\n* [One](rust/one.md)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := executeBuild(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	if !exists(out, "index.html") || exists(root, "go", "_book") {
		t.Error("--summary does not make one book of the folder")
	}
}

func TestAsFlag(t *testing.T) {
	root := shelfOf(t)
	for _, test := range []struct{ dir, as, want string }{
		{root, "shelf", "--as must be"},
		{filepath.Join(root, "go"), asLibrary, "is a book itself"},
		{filepath.Join(root, "notes"), asLibrary, "no books found"},
	} {
		setBuildFlags(t, "site", "", test.as)
		if err := executeBuild(t.Context(), test.dir); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("build %s --as %s gives %v", test.dir, test.as, err)
		}
		opts := serveOptions{Host: "127.0.0.1", PortChanged: true, As: test.as}
		if err := executeServe(t.Context(), test.dir, opts); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("serve %s --as %s gives %v", test.dir, test.as, err)
		}
	}
}
