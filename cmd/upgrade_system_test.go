package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSystemRoot builds a scratch filesystem root with the given files and
// points the system-install probes at it.
func fakeSystemRoot(t *testing.T, files ...string) string {
	t.Helper()
	// Resolved, because the classifier sees symlink-resolved executable paths
	// (macOS's temp dir lives behind the /var -> /private/var link).
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		content := "x"
		if name, body, ok := strings.Cut(f, "="); ok {
			f, content = name, body
		}
		writeCacheFixtureFile(t, filepath.Join(root, filepath.FromSlash(f)), content)
	}
	orig := upgradeSystemRoot
	upgradeSystemRoot = root
	t.Cleanup(func() { upgradeSystemRoot = orig })
	return root
}

func TestUpgradeClassifySystemInstall(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })
	platformOS, platformArch = "linux", "arm64"

	tests := []struct {
		name       string
		files      []string
		exe        string
		goos       string
		wantMethod upgradeInstallMethod
		wantAdvice []string
	}{
		{
			name:       "deb package in /usr/bin",
			files:      []string{"usr/bin/mdpress", "var/lib/dpkg/info/mdpress.list"},
			exe:        "usr/bin/mdpress",
			wantMethod: upgradeInstallSystemPackage,
			wantAdvice: []string{
				"https://github.com/yeasy/mdpress/releases/download/v9.9.9/mdpress_9.9.9_linux_arm64.deb",
				"sudo apt install ./mdpress_9.9.9_linux_arm64.deb",
			},
		},
		{
			name:       "rpm package in /usr/bin",
			files:      []string{"usr/bin/mdpress", "var/lib/rpm/rpmdb.sqlite"},
			exe:        "usr/bin/mdpress",
			wantMethod: upgradeInstallSystemPackage,
			wantAdvice: []string{"sudo rpm -U ./mdpress_9.9.9_linux_arm64.rpm"},
		},
		{
			name:       "apk package in /usr/bin",
			files:      []string{"usr/bin/mdpress", "lib/apk/db/installed=C:Q1abc\nP:musl\n\nP:mdpress\nV:9.9.8\n"},
			exe:        "usr/bin/mdpress",
			wantMethod: upgradeInstallSystemPackage,
			wantAdvice: []string{"sudo apk add --allow-untrusted ./mdpress_9.9.9_linux_arm64.apk"},
		},
		{
			name:       "unknown package manager in /usr/bin",
			files:      []string{"usr/bin/mdpress"},
			exe:        "usr/bin/mdpress",
			wantMethod: upgradeInstallSystemPackage,
			wantAdvice: []string{"system package manager"},
		},
		{
			name:       "container image binary",
			files:      []string{"usr/local/bin/mdpress", ".dockerenv"},
			exe:        "usr/local/bin/mdpress",
			wantMethod: upgradeInstallContainer,
			wantAdvice: []string{"docker pull ghcr.io/yeasy/mdpress:9.9.9"},
		},
		{
			name:       "podman container image binary",
			files:      []string{"usr/local/bin/mdpress", "run/.containerenv"},
			exe:        "usr/local/bin/mdpress",
			wantMethod: upgradeInstallContainer,
			wantAdvice: []string{"docker pull"},
		},
		{
			name:       "usr/local/bin outside a container is a plain binary",
			files:      []string{"usr/local/bin/mdpress"},
			exe:        "usr/local/bin/mdpress",
			wantMethod: upgradeInstallBinary,
		},
		{
			name:       "user-installed binary inside a container is a plain binary",
			files:      []string{"home/me/bin/mdpress", ".dockerenv"},
			exe:        "home/me/bin/mdpress",
			wantMethod: upgradeInstallBinary,
		},
		{
			name:       "/usr/bin on macOS is not a Linux package",
			files:      []string{"usr/bin/mdpress", "var/lib/dpkg/info/mdpress.list"},
			exe:        "usr/bin/mdpress",
			goos:       "darwin",
			wantMethod: upgradeInstallBinary,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			platformOS = "linux"
			if tt.goos != "" {
				platformOS = tt.goos
			}
			root := fakeSystemRoot(t, tt.files...)
			method, advice := upgradeClassifySystemInstall(filepath.Join(root, filepath.FromSlash(tt.exe)), root, "v9.9.9")
			if method != tt.wantMethod {
				t.Fatalf("method = %d, want %d (advice %q)", method, tt.wantMethod, advice)
			}
			for _, want := range tt.wantAdvice {
				if !strings.Contains(advice, want) {
					t.Errorf("advice should contain %q, got:\n%s", want, advice)
				}
			}
			if tt.wantMethod == upgradeInstallBinary && advice != "" {
				t.Errorf("a plain binary needs no advice, got %q", advice)
			}
		})
	}
}

// TestUpgradeRefusesDebInstall: an mdpress installed from the release's .deb
// lives in /usr/bin, owned by dpkg. Self-upgrade used to overwrite it behind
// dpkg's back; it must leave the binary alone and print the apt command.
func TestUpgradeRefusesDebInstall(t *testing.T) {
	f := newUpgradeFixture(t)
	root := fakeSystemRoot(t, "usr/bin/mdpress=old mdpress", "var/lib/dpkg/info/mdpress.list")
	exe := filepath.Join(root, "usr", "bin", "mdpress")
	upgradeExecutable = func() (string, error) { return exe, nil }

	var installErr error
	out, _ := captureThemesStdout(t, func() error {
		installErr = installNewVersion(context.Background(), f.buildRelease(), "9.9.9")
		return nil
	})
	if installErr != nil {
		t.Fatalf("deferring to the package manager is not an error: %v", installErr)
	}
	if got := readFileString(t, exe); got != "old mdpress" {
		t.Errorf("a dpkg-owned binary must not be replaced, got %q", got)
	}
	if !strings.Contains(out, "sudo apt install ./mdpress_9.9.9_linux_amd64.deb") {
		t.Errorf("the apt command to run should be printed, got:\n%s", out)
	}

	// --force still replaces it.
	upgradeForce = true
	if err := f.install(t); err != nil {
		t.Fatalf("forced install: %v", err)
	}
	if got := readFileString(t, exe); got != string(f.payload) {
		t.Errorf("--force should replace the binary, got %q", got)
	}
}

func TestUpgradeLinuxPackageFormatIgnoresOtherPackages(t *testing.T) {
	root := fakeSystemRoot(t,
		"var/lib/dpkg/info/mdpress-extras.list",
		"lib/apk/db/installed=P:mdpress-docs\n",
	)
	if got := upgradeLinuxPackageFormat(root); got != "" {
		t.Errorf("packages merely prefixed with mdpress are not mdpress, got %q", got)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
}
