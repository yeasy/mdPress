package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopPublishAttachments(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{
		"mkdocs.yml":      "site_name: Lessons\ndocs_dir: notes\nnav:\n  - Home: index.md\n",
		"notes/index.md":  "# Labs\n\n[Missing](absent.pdf) [A](labs/a.py) [B](labs/b.py) [Repeat](labs/a.py#test)\n",
		"notes/labs/a.py": "print('A')", "notes/labs/b.py": "print('B')", "notes/labs/private.py": "private",
	})
	run := func(operation, body string) ([]byte, error) {
		var output bytes.Buffer
		err := runDesktopPublish(context.Background(), dir, operation, strings.NewReader(body), &output)
		return output.Bytes(), err
	}
	preview := func() desktopAttachmentPreview {
		data, err := run("preview-attachments", "")
		if err != nil {
			t.Fatal(err)
		}
		var result desktopAttachmentPreview
		if err := json.Unmarshal(data, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	result := preview()
	if len(result.Files) != 2 || result.Files[0] != (desktopAttachmentCopy{"notes/labs/a.py", "notes/static/labs/a.py"}) ||
		result.Files[1] != (desktopAttachmentCopy{"notes/labs/b.py", "notes/static/labs/b.py"}) {
		t.Fatal(result)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes/static")); !os.IsNotExist(err) {
		t.Fatalf("preview wrote files: %v", err)
	}
	apply := func(digest string) error {
		_, err := run("apply-attachments", fmt.Sprintf(`{"digest":%q}`, digest))
		return err
	}
	writeTestFile(t, filepath.Join(dir, "notes/labs/b.py"), "updated")
	if err := apply(result.Digest); err == nil {
		t.Fatal("applied stale bytes")
	}
	result = preview()
	writeProject(t, dir, map[string]string{"notes/static/labs/b.py": "existing"})
	if err := apply(result.Digest); err == nil {
		t.Fatal("accepted destination created after review")
	}
	if existing, err := os.ReadFile(filepath.Join(dir, "notes/static/labs/b.py")); err != nil || string(existing) != "existing" {
		t.Fatal("existing download overwritten")
	}
	result = preview()
	if err := apply(result.Digest); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "notes/static/labs/a.py")); err != nil || string(data) != "print('A')" {
		t.Fatalf("%s: %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes/static/labs/private.py")); !os.IsNotExist(err) {
		t.Fatal("published unreferenced script")
	}
	if remaining := preview().Files; len(remaining) != 0 {
		t.Fatal(remaining)
	}
	data, err := run("check", "")
	if err != nil || !bytes.Contains(data, []byte("absent.pdf")) || bytes.Contains(data, []byte("unpackaged-site-attachment")) {
		t.Fatalf("unexpected recheck: %s, %v", data, err)
	}
}

func TestDesktopPublishAttachmentsRefusesEscapesAndCollisions(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeProject(t, dir, map[string]string{"labs/a.py": "a", "labs/b.py": "b", "static/labs/b.py": "existing"})
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	names := []string{"labs/a.py", "labs/b.py"}
	sums := []string{fmt.Sprintf("%x", sha256.Sum256([]byte("a"))), fmt.Sprintf("%x", sha256.Sum256([]byte("b")))}
	if err := publishReviewedAttachments(context.Background(), root, names, sums); err == nil {
		t.Fatal("overwrote existing file")
	}
	entries, err := os.ReadDir(filepath.Join(dir, "static/labs"))
	if err != nil || len(entries) != 1 || entries[0].Name() != "b.py" {
		t.Fatalf("partial publication: %v, %v", entries, err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "static/escaped")); err != nil {
		t.Skip(err)
	}
	writeProject(t, dir, map[string]string{"escaped/a.py": "a"})
	if err := publishReviewedAttachments(context.Background(), root, []string{"escaped/a.py"}, sums[:1]); err == nil {
		t.Fatal("followed destination symlink")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("wrote outside the book: %v, %v", entries, err)
	}
}

func TestPublishAttachmentsRefusesSourceSymlink(t *testing.T) {
	dir := t.TempDir()
	writeProject(t, dir, map[string]string{"labs/private.py": "private"})
	if err := os.Symlink("private.py", filepath.Join(dir, "labs/alias.py")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink("labs", filepath.Join(dir, "alias")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, ref := range []string{"labs/alias.py", "alias/private.py"} {
		var dst bytes.Buffer
		if _, err := copyAndHashAttachment(root, ref, &dst); err == nil || dst.Len() != 0 {
			t.Fatalf("read linked source %q", ref)
		}
	}
}
