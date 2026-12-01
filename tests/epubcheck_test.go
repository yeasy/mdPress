package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// epubcheckCommand returns the command that runs the W3C reference validator
// on path: `java -jar $EPUBCHECK_JAR` (how CI pins it) or an `epubcheck` on
// PATH (Homebrew and most Linux distributions). The test is skipped when
// neither is available.
func epubcheckCommand(t *testing.T, ctx context.Context, path string) *exec.Cmd {
	t.Helper()
	if jar := os.Getenv("EPUBCHECK_JAR"); jar != "" {
		java, err := exec.LookPath("java")
		if err != nil {
			t.Fatalf("EPUBCHECK_JAR is set but java is not on PATH: %v", err)
		}
		return exec.CommandContext(ctx, java, "-jar", jar, path)
	}
	bin, err := exec.LookPath("epubcheck")
	if err != nil {
		t.Skip("epubcheck not installed (set EPUBCHECK_JAR or put epubcheck on PATH)")
	}
	return exec.CommandContext(ctx, bin, path)
}

var epubcheckSummary = regexp.MustCompile(`Messages: (\d+) fatals? / (\d+) errors? / (\d+) warnings?`)

// TestEpubcheckConformance builds real books with the CLI and holds every
// ePub to the reference validator bookstores run on upload. The fixture book
// collects what authors actually write and what used to fail epubcheck:
// obsolete presentational HTML (<center>, <font>, align, valign, bgcolor,
// <a name>), remote images that cannot be downloaded, remote <iframe> and
// non-core remote media, links to a chapter's own (replaced) title heading,
// footnotes repeated across chapters, CJK file names, math, inline SVG,
// callouts, a cover image and a glossary.
func TestEpubcheckConformance(t *testing.T) {
	if testing.Short() {
		t.Skip("builds books and runs a JVM")
	}
	books := []struct{ name, dir string }{
		{"fixture", filepath.Join("testdata", "epubcheck-book")},
		{"manual-en", filepath.Join("..", "docs", "manual", "en")},
		{"manual-zh", filepath.Join("..", "docs", "manual", "zh")},
		{"examples", filepath.Join("..", "examples")},
	}
	bin, err := mdpressBinary()
	if err != nil {
		t.Fatal(err)
	}
	for _, book := range books {
		t.Run(book.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			src, err := filepath.Abs(book.dir)
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), book.name)
			build := exec.CommandContext(ctx, bin, "build", "--format", "epub", "--no-cache", "--output", out, src)
			if report, err := build.CombinedOutput(); err != nil {
				t.Fatalf("build failed: %v\n%s", err, report)
			}
			check := epubcheckCommand(t, ctx, out+".epub")
			report, _ := check.CombinedOutput()
			m := epubcheckSummary.FindStringSubmatch(string(report))
			if m == nil {
				t.Fatalf("no epubcheck summary in output:\n%s", report)
			}
			if m[1] != "0" || m[2] != "0" || m[3] != "0" {
				var problems []string
				for _, line := range strings.Split(string(report), "\n") {
					if strings.HasPrefix(line, "FATAL") || strings.HasPrefix(line, "ERROR") || strings.HasPrefix(line, "WARNING") {
						problems = append(problems, line)
					}
				}
				t.Errorf("epubcheck: %s\n%s", m[0], strings.Join(problems, "\n"))
			}
		})
	}
}
