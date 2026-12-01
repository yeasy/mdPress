package typst

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// installFakeTypst puts a shell script named "typst" first on PATH. The
// script answers --version and runs body for "compile"; $out is the output
// path typst was asked to write.
func installFakeTypst(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake typst is a POSIX shell script")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"--version\" ]; then echo 'typst 0.0.0'; exit 0; fi\n" +
		"for a in \"$@\"; do out=\"$a\"; done\n" +
		body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "typst"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// leftovers lists files in dir other than the named ones.
func leftovers(t *testing.T, dir string, keep ...string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var extra []string
	for _, e := range entries {
		name := e.Name()
		kept := false
		for _, k := range keep {
			kept = kept || name == k
		}
		if !kept {
			extra = append(extra, name)
		}
	}
	return extra
}

// A failed compile used to delete the output path, destroying the previous
// good PDF; typst also wrote straight into it, so a crash mid-write left a
// truncated file.
func TestGenerateFailureKeepsPreviousPDF(t *testing.T) {
	installFakeTypst(t, `printf 'partial' > "$out"; echo 'error: boom' >&2; exit 1`)
	dir := t.TempDir()
	out := filepath.Join(dir, "book-typst.pdf")
	if err := os.WriteFile(out, []byte("%PDF previous good build"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := NewGenerator().Generate(context.Background(), "# Hi", out)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Generate error = %v, want the typst failure", err)
	}
	got, readErr := os.ReadFile(out)
	if readErr != nil {
		t.Fatalf("previous PDF was removed: %v", readErr)
	}
	if string(got) != "%PDF previous good build" {
		t.Errorf("previous PDF was overwritten with %q", got)
	}
	if extra := leftovers(t, dir, "book-typst.pdf"); len(extra) != 0 {
		t.Errorf("temporary files left behind: %v", extra)
	}
}

func TestGenerateSuccessReplacesPDFAtomically(t *testing.T) {
	installFakeTypst(t, `printf '%%PDF new build' > "$out"`)
	dir := t.TempDir()
	out := filepath.Join(dir, "book-typst.pdf")
	if err := os.WriteFile(out, []byte("%PDF old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := NewGenerator().Generate(context.Background(), "# Hi", out); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "%PDF new build" {
		t.Errorf("output = %q, want the new build", got)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("output mode = %o, want 644", perm)
	}
	if extra := leftovers(t, dir, "book-typst.pdf"); len(extra) != 0 {
		t.Errorf("temporary files left behind: %v", extra)
	}
}

func TestGenerateRejectsEmptyPDF(t *testing.T) {
	installFakeTypst(t, `exit 0`)
	out := filepath.Join(t.TempDir(), "book-typst.pdf")
	if err := NewGenerator().Generate(context.Background(), "# Hi", out); err == nil {
		t.Fatal("Generate succeeded although typst wrote nothing")
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("an empty PDF was published at %s", out)
	}
}

// A timeout used to surface as "signal: killed", which says neither what
// happened nor which setting to change.
func TestGenerateTimeoutNamesTheSetting(t *testing.T) {
	installFakeTypst(t, `exec sleep 10`)
	out := filepath.Join(t.TempDir(), "book-typst.pdf")
	start := time.Now()
	err := NewGenerator(WithTimeout(200*time.Millisecond)).Generate(context.Background(), "# Hi", out)
	if !errors.Is(err, ErrCompileTimeout) {
		t.Fatalf("Generate error = %v, want ErrCompileTimeout", err)
	}
	if !strings.Contains(err.Error(), "output.pdf_timeout") {
		t.Errorf("timeout error %q does not name the setting", err)
	}
	if strings.Contains(err.Error(), "signal: killed") {
		t.Errorf("timeout error still reports the raw signal: %q", err)
	}
	if elapsed := time.Since(start); elapsed > 8*time.Second {
		t.Errorf("Generate waited %s for the killed process", elapsed)
	}
}

// Cancellation is reported as itself, not as a timeout.
func TestGenerateCanceledIsNotATimeout(t *testing.T) {
	installFakeTypst(t, `exec sleep 10`)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	out := filepath.Join(t.TempDir(), "book-typst.pdf")
	err := NewGenerator().Generate(ctx, "# Hi", out)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Generate error = %v, want context.Canceled", err)
	}
}
