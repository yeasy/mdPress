package kb

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

func putScanFile(t *testing.T, root, rel, contents string) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWalkSourcesAndFilter(t *testing.T) {
	root := t.TempDir()
	putScanFile(t, root, ".mdpressignore", "\uFEFF# skip drafts\r\n/root.md\r\n"+`
drafts/
papers/**/版本?.pdf
**/*.tmp.*
!papers/**/keep.tmp.md
!**/password.md
!vendor/
!.hidden.md
!drafts/restore.md
`)
	want := []string{"doc.DOCX", "ebook.epub", "file.RTF", "folder/root.md", "frame.htm",
		"guide.xhtml", "notes/hello.markdown", "page.html", "papers/keep.tmp.md",
		"papers/old/keep.tmp.md", "papers/版本11.pdf", "readme.TXT"}
	blocked := []string{"drafts/restore.md", "nested/drafts/a.md", "papers/版本甲.pdf", "papers/old/版本1.pdf",
		"papers/scratch.tmp.md", "scratch.tmp.md", "root.md", "not.png", ".hidden.md",
		".mdpress/knowledge/text/doc.md", "notes/.private/file.txt", "a/.git/b.md", "Editor.app/Contents/readme.txt",
		"note.KEYChain.txt", "credentials.md", "mySECRETnotes.md", "password.md", "id_rsa_backup.txt",
		"ID_ed25519.txt", ".env.prod.md"}
	for dir := range defaultExcludedDirs {
		blocked = append(blocked, "notes/"+dir+"/file.txt")
	}
	for _, rel := range slices.Concat(want, blocked) {
		putScanFile(t, root, rel, "doc")
	}
	filter, err := SourceFilterFor(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range append(blocked, "../elsewhere.md", "notes/../outside.md", "/abs.md", "a\\b.md", "a//b.md") {
		if filter(rel) {
			t.Errorf("unexpectedly allowed %s", rel)
		}
	}
	var got []string
	err = WalkSources(t.Context(), root, func(rel string, info fs.FileInfo) error {
		if info.Name() != path.Base(rel) || info.Size() != 3 || !filter(rel) {
			t.Errorf("bad entry %q (%v)", rel, info)
		}
		got = append(got, rel)
		return nil
	})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("WalkSources = %v, %v, want %v", got, err, want)
	}
}

func TestWalkSourcesSymlinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	putScanFile(t, outside, "other.md", "private")
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "other.md"), filepath.Join(root, "alias.md")); err != nil {
		t.Fatal(err)
	}
	visit := func(rel string, info fs.FileInfo) error {
		t.Fatalf("followed symlink: %s", rel)
		return nil
	}
	if err := WalkSources(t.Context(), root, visit); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "other.md"), filepath.Join(root, ".mdpressignore")); err != nil {
		t.Fatal(err)
	}
	if err := WalkSources(t.Context(), root, visit); err == nil {
		t.Fatal("unsafe .mdpressignore must fail closed")
	}
}

func TestWalkSourcesErrors(t *testing.T) {
	root := t.TempDir()
	putScanFile(t, root, "notes.md", "data")
	stop := errors.New("visitor stopped")
	visit := func(string, fs.FileInfo) error { return stop }
	if err := WalkSources(t.Context(), root, visit); !errors.Is(err, stop) {
		t.Fatalf("visitor error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := WalkSources(ctx, root, visit); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel = %v", err)
	}
	putScanFile(t, root, ".mdpressignore", "\xff")
	if _, err := SourceFilterFor(root); err == nil {
		t.Fatal("must not ignore a malformed exclusion file")
	}
}

func TestFullSearchHonorsSourceRules(t *testing.T) {
	root := t.TempDir()
	putScanFile(t, root, ".mdpress/knowledge/_index.md", "")
	putScanFile(t, root, ".mdpressignore", "ignored/\n")
	for _, rel := range []string{"included.md", "ignored/excluded.md", ".hidden.md", "backup.keychain.md"} {
		putScanFile(t, root, rel, "tropical")
	}
	hits, err := Search(root, "tropical", SearchOptions{Full: true})
	if err != nil || len(hits) != 1 || hits[0].Artifact != "included.md" {
		t.Fatalf("full search = %+v, %v", hits, err)
	}
}
