package cmd

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yeasy/mdpress/internal/pdf"
)

// TestSIGINTStopsBuildAndRemovesOutput drives the real CLI: it interrupts a
// build once the output stage has started and checks that the process fails
// and leaves no PDF behind. Three Ctrl+C in a row used to do nothing at all —
// the build finished normally and exited 0, which is worse than having no
// signal handler installed.
func TestSIGINTStopsBuildAndRemovesOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI and renders with Chromium; skipped in -short mode")
	}
	// Windows has no SIGINT that one process can deliver to another:
	// os.Process.Signal(os.Interrupt) returns "not supported by windows", and a
	// real Ctrl+C there arrives via GenerateConsoleCtrlEvent to a shared console
	// group, an entirely different mechanism. The signal handling this test
	// exercises is Unix-only, so the test is too.
	if runtime.GOOS == "windows" {
		t.Skip("SIGINT cannot be delivered to another process on Windows")
	}
	if err := pdf.CheckChromiumAvailable(); err != nil {
		t.Skipf("Chromium is not available: %v", err)
	}

	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(t.TempDir(), "mdpress-cancel-test")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", binary, ".")
	build.Dir = repoRoot
	if out, buildErr := build.CombinedOutput(); buildErr != nil {
		t.Fatalf("go build: %v\n%s", buildErr, out)
	}

	dir := writeCancelTestBook(t, `"pdf"`)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, "build", "--format", "pdf")
	cmd.Dir = dir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start mdpress: %v", err)
	}

	// Interrupt once the output stage is under way, so the signal lands where
	// it used to be ignored outright rather than before the build got going.
	reader := bufio.NewReader(stdout)
	var progress strings.Builder
	for !strings.Contains(progress.String(), "[5/5]") {
		chunk, readErr := reader.ReadString(']')
		progress.WriteString(chunk)
		if readErr != nil {
			t.Fatalf("build finished before the output stage was reached:\n%s\n%s",
				progress.String(), stderr.String())
		}
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("send SIGINT: %v", err)
	}
	_, _ = io.Copy(io.Discard, reader)

	waitErr := cmd.Wait()
	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) {
		t.Fatalf("interrupted build exited with %v, want a non-zero status\n%s", waitErr, stderr.String())
	}
	if got := exitErr.ExitCode(); got != interruptExitCode {
		t.Errorf("interrupted build exited %d, want %d (128+SIGINT)", got, interruptExitCode)
	}
	if !strings.Contains(stderr.String(), "Interrupted.") {
		t.Errorf("interrupted build did not report the interruption:\n%s", stderr.String())
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".pdf") {
			t.Errorf("interrupted build left %s behind, which looks like a finished build", entry.Name())
		}
	}
}
