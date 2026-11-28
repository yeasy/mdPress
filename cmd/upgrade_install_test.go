package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// upgradeFixture is a fake GitHub release served from an httptest server, plus
// hooks that keep installNewVersion away from the real mdpress binary: the
// "running executable" is a scratch file and the post-install smoke test is
// stubbed out.
type upgradeFixture struct {
	assets   map[string][]byte
	payload  []byte
	verified []string // paths passed to upgradeVerifyBinary
}

const upgradeFixtureTag = "v9.9.9"

func newUpgradeFixture(t *testing.T) *upgradeFixture {
	t.Helper()

	origOS, origArch := platformOS, platformArch
	origClient, origExe, origVerify := upgradeHTTPClient, upgradeExecutable, upgradeVerifyBinary
	origForce, origSkip := upgradeForce, upgradeSkipChecksum
	t.Cleanup(func() {
		platformOS, platformArch = origOS, origArch
		upgradeHTTPClient, upgradeExecutable, upgradeVerifyBinary = origClient, origExe, origVerify
		upgradeForce, upgradeSkipChecksum = origForce, origSkip
	})
	platformOS, platformArch = "linux", "amd64"
	upgradeForce, upgradeSkipChecksum = false, false
	upgradeExecutable = func() (string, error) {
		t.Fatal("test must set upgradeExecutable before installing")
		return "", nil
	}

	f := &upgradeFixture{
		assets:  map[string][]byte{},
		payload: append([]byte{0x7F, 'E', 'L', 'F'}, []byte("new mdpress")...),
	}
	archiveName := "mdpress_9.9.9_linux_amd64.tar.gz"
	archive := mustCreateTarGzArchive(t, map[string][]byte{"mdpress": f.payload})
	sum := sha256.Sum256(archive)
	f.assets[archiveName] = archive
	f.assets["checksums.txt"] = []byte(fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), archiveName))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := f.assets[path.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)
	upgradeHTTPClient = &http.Client{Timeout: 5 * time.Second, Transport: &redirectTransport{targetURL: server.URL}}

	upgradeVerifyBinary = func(_ context.Context, p string) error {
		f.verified = append(f.verified, p)
		return nil
	}
	withoutCosign(t)
	return f
}

// withoutCosign makes the upgrade behave as if cosign were not installed, so
// tests do not depend on (or run) a cosign on the developer's PATH.
func withoutCosign(t *testing.T) {
	t.Helper()
	origLook, origRun := upgradeLookPath, upgradeRunCosign
	t.Cleanup(func() { upgradeLookPath, upgradeRunCosign = origLook, origRun })
	upgradeLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	upgradeRunCosign = func(context.Context, string, []string) ([]byte, error) {
		t.Error("cosign must not run when it is not installed")
		return nil, exec.ErrNotFound
	}
}

// buildRelease lists every served asset in the release.
func (f *upgradeFixture) buildRelease() *gitHubRelease {
	release := &gitHubRelease{TagName: upgradeFixtureTag}
	for name := range f.assets {
		release.Assets = append(release.Assets, struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}{name, "https://github.com/yeasy/mdpress/releases/download/" + upgradeFixtureTag + "/" + name})
	}
	return release
}

func (f *upgradeFixture) install(t *testing.T) error {
	t.Helper()
	var installErr error
	_, _ = captureThemesStdout(t, func() error {
		installErr = installNewVersion(context.Background(), f.buildRelease(), "9.9.9")
		return nil
	})
	return installErr
}

func readFileString(t *testing.T, p string) string {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(data)
}

// TestUpgradeReplacesSymlinkTarget: os.Executable returns the symlink the
// binary was started through, and the upgrade renamed over it, turning the
// link into a plain file and leaving the real binary stale. The link must
// survive and the file it points to must be the one upgraded.
func TestUpgradeReplacesSymlinkTarget(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("creating symlinks needs extra privileges on Windows")
	}
	f := newUpgradeFixture(t)

	dir := t.TempDir()
	real := filepath.Join(dir, "opt", "mdpress-1.0.0", "mdpress")
	link := filepath.Join(dir, "bin", "mdpress")
	writeCacheFixtureFile(t, real, "old mdpress")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	upgradeExecutable = func() (string, error) { return link, nil }

	if err := f.install(t); err != nil {
		t.Fatalf("install: %v", err)
	}

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("lstat link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s should still be a symlink after the upgrade, mode %v", link, info.Mode())
	}
	if got := readFileString(t, real); got != string(f.payload) {
		t.Errorf("the symlink's target should hold the new binary, got %q", got)
	}
	realResolved, _ := filepath.EvalSymlinks(real)
	if len(f.verified) != 1 || f.verified[0] != realResolved {
		t.Errorf("the smoke test should run the replaced file %s, ran %v", realResolved, f.verified)
	}
}

// TestUpgradeReplacesPlainBinary is the baseline: a standalone binary is
// replaced in place and nothing is left beside it.
func TestUpgradeReplacesPlainBinary(t *testing.T) {
	f := newUpgradeFixture(t)

	dir := t.TempDir()
	exe := filepath.Join(dir, "mdpress")
	writeCacheFixtureFile(t, exe, "old mdpress")
	upgradeExecutable = func() (string, error) { return exe, nil }

	if err := f.install(t); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got := readFileString(t, exe); got != string(f.payload) {
		t.Errorf("binary not replaced, got %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("only the new binary should remain, found %v", names)
	}
}

// TestUpgradeRestoresOnFailedSmokeTest keeps the old binary when the new one
// does not run.
func TestUpgradeRestoresOnFailedSmokeTest(t *testing.T) {
	f := newUpgradeFixture(t)

	dir := t.TempDir()
	exe := filepath.Join(dir, "mdpress")
	writeCacheFixtureFile(t, exe, "old mdpress")
	upgradeExecutable = func() (string, error) { return exe, nil }
	upgradeVerifyBinary = func(context.Context, string) error { return fmt.Errorf("exec format error") }

	if err := f.install(t); err == nil {
		t.Fatal("a binary that fails its smoke test must not be installed")
	}
	if got := readFileString(t, exe); got != "old mdpress" {
		t.Errorf("the old binary should be restored, got %q", got)
	}
}
