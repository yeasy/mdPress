package tests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// installRelease is a pretend release 9.8.7 that scripts/install.sh downloads
// through a stand-in for curl.
type installRelease struct {
	assets, bin, folder, installed string
}

func newInstallRelease(t *testing.T) installRelease {
	t.Helper()
	root := t.TempDir()
	r := installRelease{
		assets: filepath.Join(root, "assets"),
		bin:    filepath.Join(root, "bin"),
		folder: filepath.Join(root, "with space"),
	}
	for _, dir := range []string{r.assets, r.bin, r.folder} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var sums strings.Builder
	add := func(name string, data []byte) {
		writeInstallFile(t, filepath.Join(r.assets, name), data, 0o644)
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(data), name)
	}
	switch runtime.GOOS {
	case "darwin":
		r.installed = filepath.Join(r.folder, "mdPress.app", "Contents", "MacOS", "MDPress")
		archive := macAppArchive(t)
		add("mdPress-macOS-9.8.7-arm64.zip", archive)
		add("mdPress-macOS-9.8.7-x86_64.zip", archive)
	case "linux":
		r.installed = filepath.Join(r.folder, "mdpress")
		archive := linuxCommandArchive(t)
		add("mdpress_9.8.7_linux_amd64.tar.gz", archive)
		add("mdpress_9.8.7_linux_arm64.tar.gz", archive)
	default:
		t.Skip("install.sh is for macOS and Linux")
	}
	writeInstallFile(t, filepath.Join(r.assets, "checksums.txt"), []byte(sums.String()), 0o644)
	writeInstallFile(t, filepath.Join(r.bin, "curl"), []byte(`#!/bin/sh
out= url=
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift ;;
    -w | --retry | --connect-timeout) shift ;;
    https://*) url="$1" ;;
  esac
  shift
done
case "$url" in
  */releases/latest) printf '%s' "${url%latest}tag/v9.8.7" ;;
  */releases/download/v9.8.7/*) cp "$INSTALL_TEST_ASSETS/${url##*/}" "$out" ;;
  *) echo "unexpected address: $url" >&2; exit 22 ;;
esac
`), 0o755)
	return r
}

func writeInstallFile(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, data, mode); err != nil {
		t.Fatal(err)
	}
}

func macAppArchive(t *testing.T) []byte {
	t.Helper()
	root := t.TempDir()
	app := filepath.Join(root, "mdPress.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeInstallFile(t, filepath.Join(app, "Contents", "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleExecutable</key><string>MDPress</string>
<key>CFBundleIdentifier</key><string>test.mdpress.install</string></dict></plist>`), 0o644)
	writeInstallFile(t, filepath.Join(app, "Contents", "MacOS", "MDPress"), []byte("#!/bin/sh\necho new\n"), 0o755)
	archive := filepath.Join(root, "app.zip")
	for _, args := range [][]string{
		{"codesign", "--sign", "-", app},
		{"ditto", "-c", "-k", "--keepParent", app, archive},
	} {
		if out, err := exec.CommandContext(t.Context(), args[0], args[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func linuxCommandArchive(t *testing.T) []byte {
	t.Helper()
	command := []byte("#!/bin/sh\necho new\n")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{Name: "mdpress", Mode: 0o755, Size: int64(len(command))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(command); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// run pipes the script to sh, as the documented command does.
func (r installRelease) run(t *testing.T) (string, error) {
	t.Helper()
	script, err := os.Open(filepath.Join("..", "scripts", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	defer script.Close() //nolint:errcheck // read-only file
	cmd := exec.CommandContext(t.Context(), "sh")
	cmd.Stdin = script
	cmd.Env = append(os.Environ(),
		// As in a terminal: the bash of macOS reads names differently there.
		"LC_ALL=en_US.UTF-8",
		"PATH="+r.bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"INSTALL_TEST_ASSETS="+r.assets,
		"MDPRESS_INSTALL_DIR="+r.folder,
		"MDPRESS_NO_OPEN=1",
		"HOMEBREW_PREFIX="+filepath.Join(r.assets, "homebrew"),
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// requireOnlyInstalled fails when the script leaves its staging folder behind.
func (r installRelease) requireOnlyInstalled(t *testing.T, want string) {
	t.Helper()
	entries, err := os.ReadDir(r.folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the install folder holds %v, want only mdPress", entries)
	}
	got, err := exec.CommandContext(t.Context(), r.installed).Output()
	if err != nil || strings.TrimSpace(string(got)) != want {
		t.Errorf("installed mdPress says %q (%v), want %q", got, err, want)
	}
}

func (r installRelease) installOld(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(r.installed), 0o755); err != nil {
		t.Fatal(err)
	}
	writeInstallFile(t, r.installed, []byte("#!/bin/sh\necho old\n"), 0o755)
}

func TestInstallScriptInstallsAndReplaces(t *testing.T) {
	r := newInstallRelease(t)
	for _, step := range []string{"first install", "update"} {
		if out, err := r.run(t); err != nil {
			t.Fatalf("%s: %v\n%s", step, err, out)
		}
		r.requireOnlyInstalled(t, "new")
		r.installOld(t)
	}
}

func TestInstallScriptKeepsTheOldVersionWhenTheChecksumIsWrong(t *testing.T) {
	r := newInstallRelease(t)
	r.installOld(t)
	sums := filepath.Join(r.assets, "checksums.txt")
	data, err := os.ReadFile(sums)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	for i, line := range lines {
		lines[i] = strings.Repeat("0", 64) + line[64:]
	}
	writeInstallFile(t, sums, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	if out, err := r.run(t); err == nil {
		t.Errorf("a wrong checksum was accepted:\n%s", out)
	}
	r.requireOnlyInstalled(t, "old")
}

func TestInstallScriptLeavesHomebrewInstallsAlone(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the Mac app only")
	}
	r := newInstallRelease(t)
	r.installOld(t)
	if err := os.MkdirAll(filepath.Join(r.assets, "homebrew", "Caskroom", "mdpress-desktop"), 0o755); err != nil {
		t.Fatal(err)
	}
	out, err := r.run(t)
	if err == nil || !strings.Contains(out, "brew upgrade") {
		t.Errorf("want advice to use Homebrew, got %v:\n%s", err, out)
	}
	r.requireOnlyInstalled(t, "old")
}
