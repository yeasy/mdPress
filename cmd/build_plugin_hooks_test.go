package cmd

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// hookRecorderPlugin answers every phase it is asked about, logs the phase,
// format and path it was given, and replaces the content of the phases whose
// result the build uses.
const hookRecorderPlugin = `#!/bin/sh
case "$1" in
--mdpress-info) echo '{"version":"1.0.0"}'; exit 0;;
--mdpress-hooks) echo '["before_render","after_render","after_build"]'; exit 0;;
esac
req=$(cat)
field() { printf '%s' "$req" | sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p"; }
phase=$(printf '%s' "$req" | sed -n 's/^{"phase":"\([a-z_]*\)".*/\1/p')
echo "$phase $(field output_format) $(field output_path)" >> "$(dirname "$0")/hooks.log"
case "$phase" in
before_render) echo '{"content":"<section class=\"cover\">PLUGIN COVER</section>"}';;
after_render) echo '{"content":"<!DOCTYPE html><html><body>PLUGIN DOCUMENT</body></html>"}';;
*) echo '{}';;
esac
`

// The render and build hooks used to receive the cover and the TOC whatever
// their name promised, dropped what plugins returned, and told after_build
// nothing about what was built.
func TestBuildRunsRenderAndBuildHooksWithTheirPayloads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recorder plugin is a shell script")
	}
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: Hooks\nchapters:\n  - title: One\n    file: one.md\nplugins:\n  - name: recorder\n    path: plugins/recorder\n")
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\nText.\n")
	if err := os.Mkdir(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "plugins", "recorder"), hookRecorderPlugin)
	if err := os.Chmod(filepath.Join(dir, "plugins", "recorder"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quiet = true
	t.Cleanup(func() { quiet = false })
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	if err := executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"html"}, out, "", slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}

	html, err := os.ReadFile(filepath.Join(dir, "out", "hooks.html"))
	if err != nil {
		matches, _ := filepath.Glob(filepath.Join(dir, "out", "*.html"))
		if len(matches) != 1 {
			t.Fatalf("standalone HTML not found: %v", err)
		}
		html, _ = os.ReadFile(matches[0])
	}
	if !strings.Contains(string(html), "PLUGIN DOCUMENT") {
		t.Fatalf("after_render's document was not written:\n%.300s", html)
	}

	log, err := os.ReadFile(filepath.Join(dir, "plugins", "hooks.log"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	if len(lines) != 3 || lines[0] != "before_render  " || lines[1] != "after_render html " ||
		!strings.HasPrefix(lines[2], "after_build html ") || !strings.HasSuffix(lines[2], ".html") {
		t.Fatalf("hook calls:\n%s", log)
	}
}

// A declared plugin that cannot load used to take every other plugin down
// with it and still exit 0, publishing a book without what they add. Each
// failure is now warned about by name and the build fails, writing nothing.
func TestBuildFailsWhenADeclaredPluginDoesNotLoad(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the recorder plugin is a shell script")
	}
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "book.yaml"), "book:\n  title: Hooks\nchapters:\n  - title: One\n    file: one.md\nplugins:\n"+
		"  - name: recorder\n    path: plugins/recorder\n  - name: typo\n    path: plugins/no-such-plugin\n")
	writeTestFile(t, filepath.Join(dir, "one.md"), "# One\n\nText.\n")
	if err := os.Mkdir(filepath.Join(dir, "plugins"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "plugins", "recorder"), hookRecorderPlugin)
	if err := os.Chmod(filepath.Join(dir, "plugins", "recorder"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(filepath.Join(dir, "book.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	quiet = true
	t.Cleanup(func() { quiet = false })
	var log strings.Builder
	out := filepath.Join(dir, "out") + string(os.PathSeparator)
	err = executeBuildForConfig(context.Background(), cfg, localTrust(), []string{"html"}, out, "", slog.New(slog.NewTextHandler(&log, nil)))
	if err == nil || !strings.Contains(err.Error(), `plugin "typo" failed to load`) || !strings.Contains(err.Error(), "--no-plugins") {
		t.Fatalf("build error = %v, want a load failure naming the plugin and the way out", err)
	}
	if !strings.Contains(log.String(), "plugin=typo") || strings.Contains(log.String(), "plugin=recorder") {
		t.Errorf("want one warning, for typo only:\n%s", log.String())
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "out", "*.html")); len(matches) != 0 {
		t.Errorf("a failed build wrote %v", matches)
	}
}
