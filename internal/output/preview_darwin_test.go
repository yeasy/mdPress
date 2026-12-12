package output

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreviewCloneKeepsPreviousGenerationIndependent(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "old")
	dest := filepath.Join(dir, "new")
	data := []byte("same")
	if err := os.WriteFile(old, data, 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close() //nolint:errcheck
	if clonePreviewFile(root, "old", dest, []byte("edit")) {
		t.Fatal("reused different content of equal length")
	}
	if !clonePreviewFile(root, "old", dest, data) {
		t.Skip("volume does not support file cloning")
	}
	if err := os.WriteFile(dest, []byte("edit"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(old); err != nil || string(got) != string(data) {
		t.Fatal("clone mutated previous generation")
	}
}
