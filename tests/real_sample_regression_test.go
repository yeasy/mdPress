package tests

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const realBooksDirEnv = "MDPRESS_REAL_BOOKS_DIR"

func TestRealSample_DockerPracticeHTMLBuild(t *testing.T) {
	workDir := copyRealBook(t, "docker_practice")
	output := filepath.Join(t.TempDir(), "docker.html")
	buildFormatIn(t, workDir, "html", "--output", output, "--no-plugins")
	// Recent editions publish Chinese at the root and English under en/.
	// A file-shaped --output then names a tree, with one book per language.
	if _, err := os.Stat(filepath.Join(workDir, "LANGS.md")); err == nil {
		root := strings.TrimSuffix(output, ".html")
		output = filepath.Join(root, "Docker-从入门到实践.html")
		english := readTextFile(t, filepath.Join(root, "en", "Docker-Practice.html"))
		if !strings.Contains(english, "Docker Practice") || strings.Contains(english, "Docker 简介") {
			t.Fatal("expected the English edition in its own directory")
		}
	}
	html := readTextFile(t, output)

	if !strings.Contains(html, "Docker 简介") {
		t.Fatalf("output HTML missing expected book title content: %s", output)
	}

	for _, disallowed := range []string{
		`href="../02_basic_concept/README.md"`,
		`href="../04_image/4.5_build.md"`,
		`href="1.1_quickstart.md"`,
		`href="../12_implementation/README.md"`,
	} {
		if strings.Contains(html, disallowed) {
			t.Fatalf("output HTML still contains unrewritten internal markdown link %q", disallowed)
		}
	}
}

func TestRealSample_LearningPickleballLangsIndependentOutputs(t *testing.T) {
	workDir := copyRealBook(t, "learning_pickleball")
	// The book normally publishes both languages together. Exercise the
	// separate-language layout without changing the author's project.
	if err := os.WriteFile(filepath.Join(workDir, "LANGS.md"), []byte("* [中文](cn/)\n* [English](en/)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(t.TempDir(), "learning")
	buildFormatIn(t, workDir, "html", "--output", root+".html", "--no-plugins")
	landing, err := url.PathUnescape(readTextFile(t, filepath.Join(root, "index.html")))
	if err != nil || !strings.Contains(landing, "mdpress-language") {
		t.Fatalf("invalid language landing page in %s (URL decoding error: %v)", root, err)
	}

	const zh, en = "第 1 章 背景知识", "Chapter 1 Background Knowledge"
	for _, lang := range []struct{ dir, want, other string }{{"cn", zh, en}, {"en", en, zh}} {
		files, err := filepath.Glob(filepath.Join(root, lang.dir, "*.html"))
		if err != nil || len(files) != 1 {
			t.Fatalf("expected one %s book, found %v (glob error: %v)", lang.dir, files, err)
		}
		html := readTextFile(t, files[0])
		if !strings.Contains(html, lang.want) || strings.Contains(html, lang.other) {
			t.Errorf("%s must contain %q and exclude %q", files[0], lang.want, lang.other)
		}
		if !strings.Contains(landing, `href="`+lang.dir+"/"+filepath.Base(files[0])+`"`) {
			t.Errorf("landing page does not link to %s", files[0])
		}
	}
}

func copyRealBook(t *testing.T, name string) string {
	t.Helper()
	base := os.Getenv(realBooksDirEnv)
	if base == "" {
		t.Skipf("skipping real sample regression: set %s to the books directory containing %s", realBooksDirEnv, name)
	}

	baseAbs, err := filepath.Abs(base)
	if err != nil {
		t.Skipf("skipping real sample regression: cannot resolve %s: %v", base, err)
	}

	sampleDir := filepath.Join(baseAbs, name)
	info, err := os.Stat(sampleDir)
	if err != nil || !info.IsDir() {
		t.Skipf("skipping real sample regression: sample directory not found: %s", sampleDir)
	}

	// Symlinks to the original chapters would escape the temporary book root.
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(sampleDir)); err != nil {
		t.Fatalf("copy %s: %v", name, err)
	}
	return dst
}

func readTextFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read file failed (%s): %v", path, err)
	}

	return string(data)
}
