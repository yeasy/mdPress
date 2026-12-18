// upgrade.go implements the upgrade subcommand.
// It checks for newer versions of mdpress from GitHub releases and optionally installs them.
package cmd

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/yeasy/mdpress/pkg/utils"
)

var (
	errChecksumMismatch = errors.New("checksum mismatch")
	errNoChecksumEntry  = errors.New("no matching checksum entry")
	errUnverifiedSource = errors.New("checksums not confirmed by a second source")

	// mdpressUserAgent is the User-Agent header sent with upgrade HTTP requests.
	mdpressUserAgent = "mdpress/" + Version
)

// upgradeHTTPClient is a shared HTTP client with sensible timeouts for upgrade operations.
// Using http.DefaultClient has no timeout and could hang indefinitely.
// CheckRedirect validates redirect targets to prevent SSRF via DNS poisoning.
var upgradeHTTPClient = &http.Client{
	Timeout:   upgradeClientTimeout,
	Transport: utils.SSRFSafeTransport(),
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= utils.MaxHTTPRedirects {
			return errors.New("too many redirects")
		}
		// A downgrade to http would let anyone on the path swap the binary
		// (or the checksums that vouch for it).
		if req.URL.Scheme != "https" {
			return fmt.Errorf("redirect to non-https URL: %s", req.URL.Redacted())
		}
		host := req.URL.Hostname()
		if !strings.HasSuffix(host, ".github.com") &&
			!strings.HasSuffix(host, ".githubusercontent.com") &&
			!strings.HasSuffix(host, ".githubassets.com") &&
			host != "github.com" {
			return fmt.Errorf("redirect to unexpected host: %s", host)
		}
		return nil
	},
}

const (
	maxBinarySize        = 500 << 20 // 500 MB
	upgradeClientTimeout = 5 * time.Minute
	// binaryVerifyTimeout is the timeout for verifying the new binary after upgrade.
	binaryVerifyTimeout = 10 * time.Second
)

// maxTarStreamSize caps how much a release .tar.gz may decompress to: the
// binary plus room for the README, license and tar headers beside it. A gzip
// bomb would otherwise be inflated in full while looking for mdpress. A
// variable so tests can lower it.
var maxTarStreamSize int64 = maxBinarySize + 64<<20

var upgradeCheckOnly bool

// upgradeForce bypasses the package-manager install-method guard and forces the
// binary-replacement path even for package-manager or container managed installs.
var upgradeForce bool

// upgradeSkipChecksum bypasses checksum and signature verification. Verification fails hard by
// default (including when the checksum asset is missing or its download fails);
// this flag exists only as an explicit escape hatch.
var upgradeSkipChecksum bool

// upgradeAllowUnverified installs a download that matches the release's own
// checksums.txt when nothing independent of that release can confirm them:
// cosign is not installed and the Homebrew tap does not list this build.
var upgradeAllowUnverified bool

var upgradeCmd = &cobra.Command{
	Use:   "upgrade",
	Short: "Check for and install a newer version of mdpress",
	Long: `Check for newer versions of mdpress from GitHub releases and optionally install them.

By default, checks for a newer version and installs if found:
  mdpress upgrade

To only check without installing:
  mdpress upgrade --check

The upgrade command:
  - Fetches the latest release from the GitHub API
  - Compares with the current version
  - Detects managed installs (Homebrew, go install, .deb/.rpm/.apk packages,
    the container image) and prints the command that upgrades them instead
  - Downloads the appropriate binary for your OS/arch
  - Verifies the download against the published checksums, and the checksums
    against a second source: the release workflow's cosign signature when
    cosign is installed, otherwise the SHA-256 that the Homebrew tap's
    mdpress-cli cask publishes for the same build (macOS and Linux only).
    When neither can confirm them the upgrade stops; install cosign, or pass
    --allow-unverified to trust the release's checksums.txt alone
  - Replaces the current mdpress binary
  - Shows progress during the download`,
	RunE: func(cmd *cobra.Command, args []string) error {
		return executeUpgrade(cmd.Context(), upgradeCheckOnly)
	},
}

func init() {
	upgradeCmd.Flags().BoolVar(&upgradeCheckOnly, "check", false, "Only check for updates, do not install")
	upgradeCmd.Flags().BoolVar(&upgradeForce, "force", false, "Replace the binary even when a package manager or container image owns it")
	upgradeCmd.Flags().BoolVar(&upgradeSkipChecksum, "skip-checksum", false, "Skip checksum and signature verification of the download (not recommended)")
	upgradeCmd.Flags().BoolVar(&upgradeAllowUnverified, "allow-unverified", false, "Install when neither cosign nor the Homebrew tap can confirm the release's checksums (not recommended)")
}

// gitHubRelease represents a GitHub release from the API.
type gitHubRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func executeUpgrade(ctx context.Context, checkOnly bool) error {
	utils.Header("mdpress Upgrade Check")
	fmt.Println()

	slog.Info("checking for newer version", slog.String("current_version", Version))
	utils.Success("Current version: %s", Version)

	// On Windows the previous upgrade could not delete the binary it replaced
	// (it was running); now it is not, so finish the job.
	if target, err := resolveUpgradeTarget(); err == nil {
		cleanupStaleUpgradeFiles(target)
	}

	// Fetch the latest release from GitHub.
	latestRelease, err := fetchLatestRelease(ctx)
	if err != nil {
		return fmt.Errorf("failed to check for updates: %w", err)
	}

	latestVersion := strings.TrimPrefix(latestRelease.TagName, "v")

	utils.Success("Latest version: %s", latestVersion)

	// Compare versions.
	isNewer := isVersionNewer(latestVersion, Version)
	if !isNewer {
		fmt.Println()
		utils.Success("You are already running the latest version")
		return nil
	}

	fmt.Println()
	utils.Warning("Newer version available: %s -> %s", Version, latestVersion)

	if checkOnly {
		fmt.Println()
		fmt.Println("Run 'mdpress upgrade' to install the latest version")
		return nil
	}

	// Download and install the new version.
	fmt.Println()
	if err := installNewVersion(ctx, latestRelease, latestVersion); err != nil {
		return fmt.Errorf("failed to install upgrade: %w", err)
	}

	return nil
}

// fetchLatestRelease fetches the latest release from GitHub.
func fetchLatestRelease(ctx context.Context) (*gitHubRelease, error) {
	url := "https://api.github.com/repos/yeasy/mdpress/releases/latest"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("User-Agent", mdpressUserAgent)

	resp, err := upgradeHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch latest release: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1 MB max for error body
		if err != nil {
			return nil, fmt.Errorf("github API returned %d and failed to read error body: %w", resp.StatusCode, err)
		}
		return nil, fmt.Errorf("github API returned %d: %s", resp.StatusCode, string(body))
	}

	var release gitHubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 10<<20)).Decode(&release); err != nil { // 10 MB max
		return nil, fmt.Errorf("failed to parse release JSON: %w", err)
	}

	if release.TagName == "" {
		return nil, errors.New("invalid release: missing tag_name")
	}

	if len(release.Assets) == 0 {
		return nil, errors.New("release has no assets")
	}

	return &release, nil
}

// isVersionNewer compares two semantic versions.
// Returns true if newVersion > currentVersion.
func isVersionNewer(newVersion, currentVersion string) bool {
	newParts := parseVersion(newVersion)
	currentParts := parseVersion(currentVersion)

	// Pad with zeros to have equal length.
	for len(newParts) < len(currentParts) {
		newParts = append(newParts, 0)
	}
	for len(currentParts) < len(newParts) {
		currentParts = append(currentParts, 0)
	}

	for i := 0; i < len(newParts); i++ {
		if newParts[i] > currentParts[i] {
			return true
		}
		if newParts[i] < currentParts[i] {
			return false
		}
	}

	return false
}

// parseVersion extracts numeric parts from a semantic version string.
// For example: "1.2.3" -> [1, 2, 3]
func parseVersion(version string) []int {
	// Remove 'v' prefix if present.
	version = strings.TrimPrefix(version, "v")

	// Split on '.' and parse each part.
	parts := []int{}
	for _, part := range strings.Split(version, ".") {
		// Extract leading digits using strings.Builder.
		var sb strings.Builder
		for _, ch := range part {
			if ch >= '0' && ch <= '9' {
				sb.WriteRune(ch)
			} else {
				break
			}
		}
		numStr := sb.String()
		if numStr != "" {
			num, err := strconv.Atoi(numStr)
			if err != nil {
				continue
			}
			parts = append(parts, num)
		}
	}

	return parts
}

// installNewVersion downloads and installs the new binary.
// Uses atomic file replacement to prevent corruption if the process crashes mid-write.
func installNewVersion(ctx context.Context, release *gitHubRelease, newVersion string) error {
	// Classify how mdpress was installed. Overwriting a binary that a package
	// manager (Homebrew, dpkg/rpm/apk, go install) or a container image owns
	// desyncs it from its owner, so defer to it unless the user explicitly
	// forces a binary replacement with --force.
	if !upgradeForce {
		if method, advice := upgradeDetectInstallMethod(release.TagName); method != upgradeInstallBinary {
			fmt.Println()
			utils.Warning("%s", advice)
			fmt.Println()
			fmt.Println("Use 'mdpress upgrade --force' to overwrite the binary in place anyway (not recommended).")
			// Abort cleanly: this is not an error, the user just needs a different command.
			return nil
		}
	}

	// Find the appropriate asset for this OS/arch.
	assetURL, assetName := findAssetForPlatform(release)
	if assetURL == "" {
		return fmt.Errorf("no binary found for %s/%s in release assets", platformOS, platformArch)
	}

	slog.Info("found asset", slog.String("asset", assetName))
	utils.Success("Downloading %s", assetName)

	// Validate the download URL points to a known GitHub domain.
	if !isGitHubDownloadURL(assetURL) {
		return errors.New("asset URL has unexpected host (expected github.com or *.githubusercontent.com)")
	}

	// Download the binary.
	assetData, err := downloadBinary(ctx, assetURL)
	if err != nil {
		return fmt.Errorf("failed to download binary: %w", err)
	}

	utils.Success("Downloaded %d bytes", len(assetData))

	// Verify the download against the published checksums. The release always
	// ships a checksums.txt (see .goreleaser.yml), so any verification error --
	// mismatch, missing entry, missing checksum asset, or a failed checksum
	// download -- is treated as a hard failure to avoid installing an unverified
	// binary. The only bypass is the explicit --skip-checksum flag.
	if upgradeSkipChecksum {
		slog.Warn("skipping checksum verification (--skip-checksum)")
		utils.Warning("Skipping checksum verification (--skip-checksum)")
	} else if err := verifyChecksum(ctx, release, assetName, assetData); err != nil {
		return fmt.Errorf("checksum verification failed: %w", err)
	}

	binaryData, err := extractBinaryData(assetName, assetData)
	if err != nil {
		return fmt.Errorf("failed to unpack %s: %w", assetName, err)
	}

	// Checksums prove the download is intact, not that it is a program. Refuse
	// to install anything that is not a native executable rather than leave the
	// user with an unrunnable mdpress.
	if err := verifyExecutablePayload(assetName, binaryData); err != nil {
		return fmt.Errorf("refusing to install: %w", err)
	}

	// Replace the file the running mdpress actually is, not the path it was
	// started through (see resolveUpgradeTarget).
	currentPath, err := resolveUpgradeTarget()
	if err != nil {
		return err
	}
	if err := replaceExecutable(ctx, currentPath, binaryData); err != nil {
		return err
	}
	utils.Success("Installed to %s", currentPath)

	fmt.Println()
	utils.Success("Upgrade complete! Version: %s", newVersion)
	fmt.Println()
	fmt.Println("Verify the upgrade with: mdpress --version")

	return nil
}

// upgradeExecutable reports the running executable's path. A variable so tests
// can point the upgrade at a scratch binary instead of the real mdpress.
var upgradeExecutable = os.Executable

// upgradeVerifyBinary smoke-tests a freshly installed binary before the
// previous one is discarded. A variable so tests need not execute a real
// mdpress.
var upgradeVerifyBinary = func(ctx context.Context, path string) error {
	verifyCtx, cancel := context.WithTimeout(ctx, binaryVerifyTimeout)
	defer cancel()
	out, err := exec.CommandContext(verifyCtx, path, "version").CombinedOutput()
	if err != nil {
		slog.Error("new binary verification failed", slog.String("output", string(out)), slog.Any("error", err))
	}
	return err
}

// resolveUpgradeTarget returns the file to replace: the running executable
// with every symlink resolved.
//
// os.Executable may return the symlink the binary was started through
// (/opt/homebrew/bin/mdpress -> ../Caskroom/mdpress/X/mdpress, or a
// ~/bin/mdpress link into a versioned directory). Renaming over that path
// replaced the symlink with a plain file: the package manager's link was gone
// and the real binary it pointed to was left stale.
func resolveUpgradeTarget() (string, error) {
	exe, err := upgradeExecutable()
	if err != nil {
		return "", fmt.Errorf("cannot determine current executable path: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", fmt.Errorf("cannot resolve current executable %s: %w", exe, err)
	}
	return resolved, nil
}

// upgradeOldSuffix names the previous binary while it is being replaced.
//
// The running executable cannot be deleted on Windows, but it can be renamed.
// So the old binary is moved aside to <name>.old, the new one takes its name,
// and the .old file is deleted right away where the OS allows it (Unix) or by
// the next 'mdpress upgrade' (Windows), once it is no longer running.
const upgradeOldSuffix = ".old"

// upgradeLegacyBackupSuffix is what releases up to v0.8.5 called the moved-aside
// binary. On Windows it could never be deleted and was left behind for good.
const upgradeLegacyBackupSuffix = ".backup"

// upgradeRemoveFile deletes a moved-aside binary. A variable so tests can
// reproduce Windows refusing to delete the image of a running process.
var upgradeRemoveFile = os.Remove

// cleanupStaleUpgradeFiles deletes the previous binary an earlier upgrade left
// beside target because it was still running at the time. Best-effort.
func cleanupStaleUpgradeFiles(target string) {
	for _, suffix := range []string{upgradeOldSuffix, upgradeLegacyBackupSuffix} {
		stale := target + suffix
		info, err := os.Lstat(stale)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if err := upgradeRemoveFile(stale); err != nil {
			slog.Debug("failed to remove previous binary", slog.String("path", stale), slog.Any("error", err))
			continue
		}
		slog.Debug("removed previous binary", slog.String("path", stale))
	}
}

// replaceExecutable atomically swaps the binary at target for data.
//
// The new binary is written to a temp file beside target, the old one is
// renamed to target.old, and the temp file is renamed into place, so target is
// never a half-written file. If the new binary fails its smoke test the old
// one is put back.
func replaceExecutable(ctx context.Context, target string, data []byte) error {
	// A .old left by an earlier upgrade would make the rename below fail on
	// Windows.
	cleanupStaleUpgradeFiles(target)

	tempFile, err := os.CreateTemp(filepath.Dir(target), "mdpress-upgrade-*.tmp")
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	tempPath := tempFile.Name()
	tempFile.Close() //nolint:errcheck

	if err := writeBinaryFile(tempPath, data); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("failed to write temporary binary: %w", err)
	}
	slog.Info("wrote temporary binary", slog.String("path", tempPath))

	oldPath := target + upgradeOldSuffix
	if err := os.Rename(target, oldPath); err != nil {
		_ = os.Remove(tempPath)
		return fmt.Errorf("failed to move the current binary aside: %w", err)
	}
	slog.Info("moved current binary aside", slog.String("path", oldPath))

	if err := os.Rename(tempPath, target); err != nil {
		_ = os.Remove(tempPath)
		if restoreErr := os.Rename(oldPath, target); restoreErr != nil {
			return fmt.Errorf("failed to install binary (%w), and restore failed (%w); previous binary at %s", err, restoreErr, oldPath)
		}
		return fmt.Errorf("failed to install binary (previous binary restored): %w", err)
	}

	if err := upgradeVerifyBinary(ctx, target); err != nil {
		if restoreErr := os.Rename(oldPath, target); restoreErr != nil {
			return fmt.Errorf("new binary verification failed (%w), and restore failed (%w); previous binary at %s", err, restoreErr, oldPath)
		}
		return fmt.Errorf("new binary verification failed (previous binary restored): %w", err)
	}
	slog.Info("new binary verified successfully")

	if err := upgradeRemoveFile(oldPath); err != nil {
		// Expected on Windows: oldPath is this very process's image.
		slog.Debug("previous binary is still in use; the next 'mdpress upgrade' removes it",
			slog.String("path", oldPath), slog.Any("error", err))
	}
	return nil
}

// upgradeInstallMethod identifies how the running mdpress binary was installed,
// which determines whether the self-updater may replace the binary in place.
type upgradeInstallMethod int

const (
	// upgradeInstallBinary means mdpress was installed as a standalone binary
	// (curl/download, manual copy); the self-updater may replace it in place.
	upgradeInstallBinary upgradeInstallMethod = iota
	// upgradeInstallBrew means mdpress lives inside a Homebrew keg; brew owns it.
	upgradeInstallBrew
	// upgradeInstallGoInstall means mdpress was placed by `go install`; the Go
	// tooling and module cache own it.
	upgradeInstallGoInstall
	// upgradeInstallSystemPackage means mdpress lives in a directory the Linux
	// distribution's package manager owns (/usr/bin), normally because it was
	// installed from the release's .deb/.rpm/.apk; dpkg/rpm/apk own it.
	upgradeInstallSystemPackage
	// upgradeInstallContainer means mdpress is the binary baked into the
	// mdpress container image; replacing it dies with the container.
	upgradeInstallContainer
	// upgradeInstallDesktopApp means the helper is part of a signed app bundle.
	upgradeInstallDesktopApp
)

// upgradeReadBuildInfo is a hook allowing tests to inject build info. It returns
// the main module version, main module path, and whether build info was present.
var upgradeReadBuildInfo = func() (version string, mainPath string, ok bool) {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return "", "", false
	}
	return bi.Main.Version, bi.Main.Path, true
}

// upgradeDetectInstallMethod classifies the current executable's install method
// and returns human-readable advice when it is package-manager managed. tag is
// the release being installed, used to name the exact package to fetch.
func upgradeDetectInstallMethod(tag string) (method upgradeInstallMethod, advice string) {
	exePath, err := upgradeExecutable()
	if err != nil {
		// Cannot determine the executable path; fall through to binary replacement.
		return upgradeInstallBinary, ""
	}

	// Resolve symlinks so Homebrew's bin/ shims (which point into the Cellar)
	// are classified by their real location.
	resolvedPath := exePath
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		resolvedPath = resolved
	}

	goBinDirs := upgradeGoBinDirs()
	version, mainPath, hasBuildInfo := upgradeReadBuildInfo()

	if method, advice := upgradeClassifyInstallPath(exePath, resolvedPath, upgradeHomebrewPrefixes(), goBinDirs, version, mainPath, hasBuildInfo); method != upgradeInstallBinary {
		return method, advice
	}
	return upgradeClassifySystemInstall(resolvedPath, upgradeSystemRoot, tag)
}

// upgradeClassifyInstallPath is the path-based core of install-method detection,
// split out so it can be unit-tested without touching the real filesystem.
//   - rawPath/resolvedPath: the executable path before/after symlink resolution.
//   - brewPrefixes: Homebrew prefixes to check (e.g. /opt/homebrew, /usr/local).
//   - goBinDirs: directories that `go install` writes to (GOBIN, GOPATH/bin).
//   - biVersion/biMainPath/hasBuildInfo: runtime/debug build info about the binary.
func upgradeClassifyInstallPath(
	rawPath, resolvedPath string,
	brewPrefixes, goBinDirs []string,
	biVersion, biMainPath string,
	hasBuildInfo bool,
) (upgradeInstallMethod, string) {
	// Update the entire app bundle so the replacement retains its code signature.
	for _, p := range []string{resolvedPath, rawPath} {
		if strings.HasSuffix(filepath.ToSlash(p), "/mdPress.app/Contents/Helpers/mdpress") {
			return upgradeInstallDesktopApp, "update mdPress from its menu or replace the app with the new macOS ZIP"
		}
		if upgradeIsBrewManaged(p, brewPrefixes) {
			return upgradeInstallBrew,
				"mdpress was installed via Homebrew -- run: brew update && brew upgrade --cask yeasy/tap/mdpress-cli"
		}
	}

	// go install: build info reports a real module version/path AND the binary
	// lives under a Go bin directory (GOBIN or GOPATH/bin).
	if hasBuildInfo && biMainPath != "" && biVersion != "" && biVersion != "(devel)" {
		for _, p := range []string{rawPath, resolvedPath} {
			if upgradePathUnderAny(p, goBinDirs) {
				return upgradeInstallGoInstall,
					"mdpress was installed via go install -- run: go install github.com/yeasy/mdpress@latest"
			}
		}
	}

	return upgradeInstallBinary, ""
}

// upgradeIsBrewManaged reports whether path is Homebrew-managed: it contains a
// Caskroom/Cellar component or lives under one of the given Homebrew prefixes.
func upgradeIsBrewManaged(path string, brewPrefixes []string) bool {
	if path == "" {
		return false
	}
	normalized := filepath.ToSlash(path)
	if strings.Contains(normalized, "/Caskroom/") || strings.Contains(normalized, "/Cellar/") {
		return true
	}
	for _, prefix := range brewPrefixes {
		if prefix == "" {
			continue
		}
		if upgradePathUnderAny(path, []string{filepath.Join(prefix, "Caskroom"), filepath.Join(prefix, "Cellar")}) {
			return true
		}
	}
	return false
}

// upgradeSystemRoot is the filesystem root the system-install probes look
// under. Tests point it at a scratch tree that mimics /usr/bin, dpkg's
// database or a container marker.
var upgradeSystemRoot = string(filepath.Separator)

// upgradeContainerImageBinary is where the mdpress container image (see
// Dockerfile) installs the binary.
const upgradeContainerImageBinary = "usr/local/bin/mdpress"

// upgradeSystemBinDirs are the Linux directories that belong to the
// distribution's package manager under the FHS. The release's .deb/.rpm/.apk
// install into /usr/bin; nothing else should be writing there.
var upgradeSystemBinDirs = []string{"usr/bin", "bin", "usr/sbin", "sbin"}

// upgradeClassifySystemInstall recognizes Linux installs that a package
// manager or a container image owns. sysRoot is normally "/"; every probe is
// relative to it so the classification is testable on a fake tree.
func upgradeClassifySystemInstall(resolvedPath, sysRoot, tag string) (upgradeInstallMethod, string) {
	if !strings.EqualFold(platformOS, "linux") || resolvedPath == "" {
		return upgradeInstallBinary, ""
	}
	clean := filepath.Clean(resolvedPath)
	version := strings.TrimPrefix(tag, "v")

	if upgradeInContainer(sysRoot) && clean == filepath.Join(sysRoot, upgradeContainerImageBinary) {
		image := "ghcr.io/yeasy/mdpress:latest"
		if version != "" {
			image = "ghcr.io/yeasy/mdpress:" + version
		}
		return upgradeInstallContainer, fmt.Sprintf(
			"mdpress is running from the mdpress container image; a replaced binary would be lost with the container.\n"+
				"    Pull the new image instead: docker pull %s (append -full to the tag for the image with Chromium)", image)
	}

	dir := filepath.Dir(clean)
	for _, sysDir := range upgradeSystemBinDirs {
		if dir == filepath.Join(sysRoot, sysDir) {
			return upgradeInstallSystemPackage, upgradeSystemPackageAdvice(clean, upgradeLinuxPackageFormat(sysRoot), tag, version)
		}
	}
	return upgradeInstallBinary, ""
}

// upgradeSystemPackageAdvice names the package-manager command that upgrades
// mdpress, down to the release asset to install when the format is known.
func upgradeSystemPackageAdvice(exePath, format, tag, version string) string {
	var install string
	switch format {
	case "deb":
		install = "sudo apt install ./%s"
	case "rpm":
		install = "sudo rpm -U ./%s"
	case "apk":
		install = "sudo apk add --allow-untrusted ./%s"
	default:
		return fmt.Sprintf("mdpress is installed in %s, which belongs to the system package manager.\n"+
			"    Upgrade it with the package manager that installed it (the release publishes .deb, .rpm and .apk packages)", filepath.Dir(exePath))
	}
	if version == "" || tag == "" {
		return fmt.Sprintf("mdpress was installed from the .%s package -- upgrade it with the newer .%s from https://github.com/yeasy/mdpress/releases", format, format)
	}
	file := fmt.Sprintf("mdpress_%s_linux_%s.%s", version, platformArch, format)
	return fmt.Sprintf("mdpress was installed from the .%s package -- upgrade it with the package manager:\n"+
		"    curl -fLO https://github.com/yeasy/mdpress/releases/download/%s/%s\n"+
		"    "+install, format, tag, file, file)
}

// upgradeLinuxPackageFormat reports which package format installed mdpress:
// "deb" when dpkg has a file list for it, "apk" when apk's database lists it,
// "rpm" on an rpm-based system, or "" when none can be told.
func upgradeLinuxPackageFormat(sysRoot string) string {
	if matches, _ := filepath.Glob(filepath.Join(sysRoot, "var", "lib", "dpkg", "info", "mdpress*.list")); len(matches) > 0 {
		for _, m := range matches {
			if base := filepath.Base(m); base == "mdpress.list" || strings.HasPrefix(base, "mdpress:") {
				return "deb"
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(sysRoot, "lib", "apk", "db", "installed")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if strings.TrimSpace(line) == "P:mdpress" {
				return "apk"
			}
		}
	}
	for _, db := range []string{filepath.Join("var", "lib", "rpm"), filepath.Join("usr", "lib", "sysimage", "rpm")} {
		if info, err := os.Stat(filepath.Join(sysRoot, db)); err == nil && info.IsDir() {
			return "rpm"
		}
	}
	return ""
}

// upgradeInContainer reports whether mdpress runs inside a Docker or Podman
// container, by the marker files each runtime creates.
func upgradeInContainer(sysRoot string) bool {
	for _, marker := range []string{".dockerenv", filepath.Join("run", ".containerenv")} {
		if _, err := os.Stat(filepath.Join(sysRoot, marker)); err == nil {
			return true
		}
	}
	return false
}

// upgradeHomebrewPrefixes returns candidate Homebrew prefixes, honoring
// HOMEBREW_PREFIX and falling back to the common defaults.
func upgradeHomebrewPrefixes() []string {
	if prefix := strings.TrimSpace(os.Getenv("HOMEBREW_PREFIX")); prefix != "" {
		return []string{prefix}
	}
	return []string{"/opt/homebrew", "/usr/local"}
}

// upgradeGoBinDirs returns the directories `go install` may write binaries to:
// $GOBIN if set, otherwise $GOPATH/bin (or the default GOPATH's bin).
func upgradeGoBinDirs() []string {
	if gobin := strings.TrimSpace(os.Getenv("GOBIN")); gobin != "" {
		return []string{gobin}
	}
	var dirs []string
	if gopath := strings.TrimSpace(os.Getenv("GOPATH")); gopath != "" {
		for _, p := range filepath.SplitList(gopath) {
			if p != "" {
				dirs = append(dirs, filepath.Join(p, "bin"))
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "go", "bin"))
	}
	return dirs
}

// upgradePathUnderAny reports whether path is inside one of dirs (or equal to it),
// using cleaned, separator-boundary-aware comparison to avoid prefix false positives.
func upgradePathUnderAny(path string, dirs []string) bool {
	if path == "" {
		return false
	}
	cleanPath := filepath.Clean(path)
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if cleanPath == cleanDir {
			return true
		}
		if strings.HasPrefix(cleanPath, cleanDir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// platformOS and platformArch can be overridden in tests to simulate different platforms.
var platformOS = runtime.GOOS
var platformArch = runtime.GOARCH

// findAssetForPlatform finds the appropriate release asset for the current OS/arch.
// Returns empty strings if no suitable asset is found.
//
// Archives are preferred over bare assets. Releases ship distro packages next to
// the archive for the same os/arch (mdpress_X_linux_amd64.apk/.deb/.rpm beside
// mdpress_X_linux_amd64.tar.gz); the bare-asset pass used to run first, so every
// Linux upgrade downloaded the .apk and installed an Alpine package as the
// mdpress executable.
func findAssetForPlatform(release *gitHubRelease) (url string, name string) {
	goos := strings.ToLower(platformOS)
	archAliases := platformArchAliases(platformArch)

	for _, archivesOnly := range []bool{true, false} {
		for _, asset := range release.Assets {
			assetName := strings.ToLower(asset.Name)
			if shouldSkipReleaseAsset(assetName) || isArchiveAsset(assetName) != archivesOnly {
				continue
			}
			if strings.Contains(assetName, goos) && containsAny(assetName, archAliases) {
				return asset.URL, asset.Name
			}
		}
	}

	for _, archivesOnly := range []bool{true, false} {
		for _, asset := range release.Assets {
			assetName := strings.ToLower(asset.Name)
			if shouldSkipReleaseAsset(assetName) || isArchiveAsset(assetName) != archivesOnly {
				continue
			}
			if strings.Contains(assetName, goos) {
				return asset.URL, asset.Name
			}
		}
	}

	return "", ""
}

func platformArchAliases(goarch string) []string {
	switch strings.ToLower(goarch) {
	case "amd64":
		return []string{"amd64", "x86_64"}
	case "arm64":
		return []string{"arm64", "aarch64"}
	default:
		return []string{strings.ToLower(goarch)}
	}
}

// nonBinaryAssetSuffixes are release-asset extensions that never contain a
// directly runnable mdpress binary: distro/installer packages that only a
// package manager can unpack, plus signature and metadata files. A package has a
// published checksum like every other asset, so without this list the checksum
// gate happily waves it through and it lands on disk as the mdpress executable.
var nonBinaryAssetSuffixes = []string{
	".apk", ".deb", ".rpm", ".pkg", ".msi", ".dmg", ".snap",
	".sig", ".pem", ".asc", ".sbom", ".json", ".jsonl", ".txt", ".md", ".rb",
}

func shouldSkipReleaseAsset(assetName string) bool {
	for _, suffix := range nonBinaryAssetSuffixes {
		if strings.HasSuffix(assetName, suffix) {
			return true
		}
	}
	return strings.Contains(assetName, ".sha256") ||
		strings.Contains(assetName, ".sig") ||
		strings.Contains(assetName, "checksum") ||
		strings.Contains(assetName, "source")
}

func isArchiveAsset(assetName string) bool {
	return strings.HasSuffix(assetName, ".tar.gz") || strings.HasSuffix(assetName, ".zip")
}

func containsAny(assetName string, candidates []string) bool {
	for _, candidate := range candidates {
		if strings.Contains(assetName, candidate) {
			return true
		}
	}
	return false
}

// isGitHubDownloadURL returns true if rawURL points to a known GitHub domain.
func isGitHubDownloadURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	return u.Scheme == "https" &&
		(u.Host == "github.com" || strings.HasSuffix(u.Host, ".githubusercontent.com"))
}

func downloadBinary(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("User-Agent", mdpressUserAgent)

	resp, err := upgradeHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download returned status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBinarySize+1))
	if err != nil {
		return nil, fmt.Errorf("read download response: %w", err)
	}
	if int64(len(data)) > maxBinarySize {
		return nil, fmt.Errorf("binary exceeds maximum size of %d bytes", maxBinarySize)
	}
	return data, nil
}

func extractBinaryData(assetName string, data []byte) ([]byte, error) {
	assetName = strings.ToLower(assetName)
	switch {
	case strings.HasSuffix(assetName, ".tar.gz"):
		return extractBinaryFromTarGz(data)
	case strings.HasSuffix(assetName, ".zip"):
		return extractBinaryFromZip(data)
	default:
		return data, nil
	}
}

// executableMagics returns the byte prefixes a native executable for the target
// platform may start with.
func executableMagics() [][]byte {
	switch strings.ToLower(platformOS) {
	case "windows":
		return [][]byte{{'M', 'Z'}} // PE/COFF (also covers DOS stubs)
	case "darwin":
		return [][]byte{
			{0xFE, 0xED, 0xFA, 0xCE}, // Mach-O 32-bit
			{0xFE, 0xED, 0xFA, 0xCF}, // Mach-O 64-bit
			{0xCE, 0xFA, 0xED, 0xFE}, // Mach-O 32-bit, byte-swapped
			{0xCF, 0xFA, 0xED, 0xFE}, // Mach-O 64-bit, byte-swapped
			{0xCA, 0xFE, 0xBA, 0xBE}, // universal ("fat") binary
			{0xBE, 0xBA, 0xFE, 0xCA}, // universal binary, byte-swapped
		}
	default:
		return [][]byte{{0x7F, 'E', 'L', 'F'}}
	}
}

// verifyExecutablePayload rejects a payload that is not a native executable for
// the running platform, before it can replace the mdpress binary.
//
// A matching checksum only proves the download was not corrupted -- it says
// nothing about the bytes being a program. mdpress once picked the published
// mdpress_<ver>_linux_amd64.apk over the tar.gz; its checksum matched, "Checksum
// verified" was printed, and the gzip'd Alpine package was installed as the
// user's mdpress, which then failed with "exec format error".
func verifyExecutablePayload(assetName string, data []byte) error {
	for _, magic := range executableMagics() {
		if bytes.HasPrefix(data, magic) {
			return nil
		}
	}
	prefix := data
	if len(prefix) > 4 {
		prefix = prefix[:4]
	}
	return fmt.Errorf("%s does not contain an executable for %s/%s (payload starts with %x)",
		assetName, platformOS, platformArch, prefix)
}

func expectedBinaryNames() []string {
	if strings.EqualFold(platformOS, "windows") {
		return []string{"mdpress.exe", "mdpress"}
	}
	return []string{"mdpress"}
}

func extractBinaryFromTarGz(data []byte) ([]byte, error) {
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gzr.Close() //nolint:errcheck

	stream := &io.LimitedReader{R: gzr, N: maxTarStreamSize + 1}
	tooLarge := func() error {
		return fmt.Errorf("archive decompresses to more than %d bytes", maxTarStreamSize)
	}
	tr := tar.NewReader(stream)
	for {
		header, err := tr.Next()
		if stream.N <= 0 {
			return nil, tooLarge()
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid tar archive: %w", err)
		}
		if header.FileInfo().IsDir() {
			continue
		}
		// Defense-in-depth: skip entries with path traversal components.
		cleaned := filepath.Clean(header.Name)
		if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
			continue
		}
		if isExpectedBinaryEntry(header.Name) {
			data, err := io.ReadAll(io.LimitReader(tr, maxBinarySize+1))
			if stream.N <= 0 {
				return nil, tooLarge()
			}
			if err != nil {
				return nil, fmt.Errorf("failed to read tar entry: %w", err)
			}
			if int64(len(data)) > maxBinarySize {
				return nil, fmt.Errorf("binary in archive exceeds maximum size (%d bytes)", maxBinarySize)
			}
			return data, nil
		}
	}

	return nil, fmt.Errorf("archive does not contain %s", strings.Join(expectedBinaryNames(), " or "))
}

func extractBinaryFromZip(data []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("invalid zip archive: %w", err)
	}

	for _, file := range zr.File {
		if file.FileInfo().IsDir() || !isExpectedBinaryEntry(file.Name) {
			continue
		}
		// Defense-in-depth: skip entries with path traversal components.
		cleaned := filepath.Clean(file.Name)
		if strings.HasPrefix(cleaned, "..") || filepath.IsAbs(cleaned) {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			return nil, fmt.Errorf("failed to open zip entry: %w", err)
		}
		content, readErr := io.ReadAll(io.LimitReader(reader, maxBinarySize+1))
		closeErr := reader.Close()
		if readErr != nil {
			return nil, fmt.Errorf("failed to read zip entry: %w", readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("failed to close zip entry: %w", closeErr)
		}
		if int64(len(content)) > maxBinarySize {
			return nil, fmt.Errorf("binary in archive exceeds maximum size (%d bytes)", maxBinarySize)
		}
		return content, nil
	}

	return nil, fmt.Errorf("archive does not contain %s", strings.Join(expectedBinaryNames(), " or "))
}

func isExpectedBinaryEntry(name string) bool {
	base := strings.ToLower(path.Base(name))
	for _, candidate := range expectedBinaryNames() {
		if base == strings.ToLower(candidate) {
			return true
		}
	}
	return false
}

// verifyChecksum verifies the downloaded binary against a checksum file in the release assets.
// It looks for a file named "checksums.txt" or similar in the release.
// Returns nil only if verification passes. Any failure -- a missing checksum
// asset, a failed checksum download, a missing entry, or a hash mismatch -- is
// returned as a non-nil error so callers never install an unverified binary.
func verifyChecksum(ctx context.Context, release *gitHubRelease, assetName string, binaryData []byte) error {
	// Look for a checksum file in the release assets.
	var checksumURL string
	var checksumFileName string
	for _, asset := range release.Assets {
		assetNameLower := strings.ToLower(asset.Name)
		if strings.Contains(assetNameLower, "checksum") && (strings.HasSuffix(assetNameLower, ".txt") || strings.HasSuffix(assetNameLower, ".sha256")) {
			checksumURL = asset.URL
			checksumFileName = asset.Name
			break
		}
	}

	if checksumURL == "" {
		return errors.New("no checksum file found in release, skipping verification")
	}

	slog.Info("found checksum file", slog.String("file", checksumFileName))

	// Validate the checksum URL points to a known GitHub domain.
	if !isGitHubDownloadURL(checksumURL) {
		return errors.New("checksum URL has unexpected host (expected github.com or *.githubusercontent.com)")
	}

	// Download the checksum file.
	checksumData, err := downloadBinary(ctx, checksumURL)
	if err != nil {
		return fmt.Errorf("failed to download checksum file: %w", err)
	}

	expectedHash, err := checksumFor(checksumData, assetName)
	if err != nil {
		return err
	}
	// Compute SHA256 of the downloaded binary.
	actualHash := sha256.Sum256(binaryData)
	actualHashStr := hex.EncodeToString(actualHash[:])
	if !strings.EqualFold(actualHashStr, expectedHash) {
		return fmt.Errorf("expected %s, got %s: %w", expectedHash, actualHashStr, errChecksumMismatch)
	}
	slog.Info("checksum verified", slog.String("hash", actualHashStr))
	utils.Success("Checksum verified")

	// The checksum file is only as trustworthy as its origin: anyone able to
	// replace a release asset can replace checksums.txt too. Check its
	// signature before believing it.
	signatureVerified, err := verifyChecksumsSignature(ctx, release, checksumFileName, checksumData)
	if err != nil {
		return fmt.Errorf("signature verification failed: %w", err)
	}
	if signatureVerified {
		utils.Success("Signature verified: %s was signed by the mdpress release workflow", checksumFileName)
		return nil
	}

	// Without cosign, confirm the hash with a file published apart from the
	// release: the tap's cask is pushed with a token of its own, so replacing
	// the download means replacing both. The desktop app's updater relies on
	// the same pair (desktop/macos/ReleaseDesktopInstallation.swift).
	confirmed, reason, err := crossCheckHomebrewCask(ctx, release.TagName, assetName, actualHashStr)
	if err != nil {
		return err
	}
	if confirmed {
		utils.Success("Checksum confirmed by the Homebrew tap's %s cask", homebrewCaskName)
		return nil
	}
	printManualSignatureVerification(checksumFileName, release.TagName)
	if upgradeAllowUnverified {
		utils.Warning("Installing with only the release's own %s (--allow-unverified): %s", checksumFileName, reason)
		return nil
	}
	return fmt.Errorf("%w: cosign is not installed and %s. Install cosign to verify the release signature, "+
		"or pass --allow-unverified to trust %s alone (not recommended)", errUnverifiedSource, reason, checksumFileName)
}

// checksumFor returns the SHA-256 that a checksum listing gives for assetName.
func checksumFor(checksumData []byte, assetName string) (string, error) {
	for _, line := range strings.Split(string(checksumData), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// Parse checksum line (format: "hash  filename" or "hash filename").
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}

		// Match by exact basename to avoid substring false positives
		// (e.g., "mdpress-linux-amd64" matching "mdpress-linux-amd64-musl").
		if filepath.Base(parts[1]) == filepath.Base(assetName) {
			return parts[0], nil
		}
	}

	return "", fmt.Errorf("%s: %w", assetName, errNoChecksumEntry)
}

// The tap's cask for the CLI (.goreleaser.yml homebrew_casks) lists the
// SHA-256 of each macOS and Linux archive of the release it was generated
// for. Windows builds are not in it.
const (
	homebrewCaskName     = "mdpress-cli"
	homebrewCaskURL      = "https://raw.githubusercontent.com/yeasy/homebrew-tap/HEAD/Casks/" + homebrewCaskName + ".rb"
	maxHomebrewCaskSize  = 1 << 20
	homebrewCaskTimeout  = 30 * time.Second
	releaseDownloadsBase = "https://github.com/yeasy/mdpress/releases/download/"
)

var (
	caskVersionPattern = regexp.MustCompile(`^version\s+"([^"]+)"`)
	caskSHA256Pattern  = regexp.MustCompile(`^sha256\s+"([0-9a-fA-F]{64})"`)
	caskURLPattern     = regexp.MustCompile(`^url\s+"([^"]+)"`)
)

// crossCheckHomebrewCask compares digest, the download's SHA-256, with the one
// the tap's cask gives for assetName in release tag. It reports true when they
// agree, and false with the reason when the cask cannot say: it could not be
// fetched, lists another version, or has no such build (Windows). A cask that
// lists this very build with another hash is an error, whatever the flags:
// one of the two sources has been tampered with.
func crossCheckHomebrewCask(ctx context.Context, tag, assetName, digest string) (bool, string, error) {
	cask, err := fetchHomebrewCask(ctx)
	if err != nil {
		slog.Debug("Homebrew cask unavailable", slog.Any("error", err))
		return false, fmt.Sprintf("the Homebrew tap's %s cask could not be read (%v)", homebrewCaskName, err), nil
	}
	version, builds := parseHomebrewCask(cask)
	if want := strings.TrimPrefix(tag, "v"); version != want {
		return false, fmt.Sprintf("the Homebrew tap's %s cask lists version %q, not %s", homebrewCaskName, version, want), nil
	}
	wantURL := releaseDownloadsBase + tag + "/" + assetName
	caskHash, ok := builds[wantURL]
	if !ok {
		return false, fmt.Sprintf("the Homebrew tap's %s cask does not list %s", homebrewCaskName, assetName), nil
	}
	if !strings.EqualFold(caskHash, digest) {
		return false, "", fmt.Errorf("the Homebrew tap's %s cask gives %s for %s, but the download and the release's checksums are %s: %w",
			homebrewCaskName, caskHash, assetName, digest, errChecksumMismatch)
	}
	slog.Info("checksum confirmed by Homebrew cask", slog.String("cask", homebrewCaskURL))
	return true, "", nil
}

// fetchHomebrewCask downloads the tap's cask for the CLI.
func fetchHomebrewCask(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, homebrewCaskTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, homebrewCaskURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", mdpressUserAgent)
	resp, err := upgradeHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxHomebrewCaskSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxHomebrewCaskSize {
		return nil, errors.New("cask is too large")
	}
	return data, nil
}

// parseHomebrewCask reads the version a GoReleaser cask was generated for and
// the SHA-256 it gives each download URL, with #{version} expanded. Each
// on_arm / on_intel block holds one sha256 and one url.
func parseHomebrewCask(cask []byte) (version string, builds map[string]string) {
	builds = make(map[string]string)
	var sha, link string
	for _, line := range strings.Split(string(cask), "\n") {
		line = strings.TrimSpace(line)
		if m := caskVersionPattern.FindStringSubmatch(line); m != nil && version == "" {
			version = m[1]
		} else if m := caskSHA256Pattern.FindStringSubmatch(line); m != nil {
			sha = m[1]
		} else if m := caskURLPattern.FindStringSubmatch(line); m != nil {
			link = m[1]
		} else if line == "end" {
			sha, link = "", ""
		}
		if sha != "" && link != "" {
			builds[strings.ReplaceAll(link, "#{version}", version)] = sha
			sha, link = "", ""
		}
	}
	return version, builds
}

// The release workflow signs checksums.txt with cosign keyless signing
// (.goreleaser.yml signs:, .github/workflows/release.yml): Fulcio issues a
// short-lived certificate to the workflow's GitHub OIDC identity, published
// beside the signature as checksums.txt.pem. Verifying it proves the checksums
// came from mdpress's own release workflow for that tag, not merely from
// whoever could upload release assets.
const (
	releaseSigningWorkflow = "https://github.com/yeasy/mdPress/.github/workflows/release.yml"
	releaseSigningIssuer   = "https://token.actions.githubusercontent.com"
	cosignVerifyTimeout    = 2 * time.Minute
)

// releaseTagPattern bounds the tag spliced into the expected identity.
var releaseTagPattern = regexp.MustCompile(`^v?[0-9][0-9A-Za-z.+-]*$`)

// upgradeLookPath finds the cosign binary; upgradeRunCosign runs it. Variables
// so tests can stand in for cosign.
//
// Verification shells out to cosign rather than linking sigstore-go: that
// library brings in TUF, protobuf/gRPC and Rekor client trees several times
// larger than all of mdpress's current dependencies, for a check that people
// who care about it can run with the tool they already have.
var (
	upgradeLookPath  = exec.LookPath
	upgradeRunCosign = func(ctx context.Context, cosign string, args []string) ([]byte, error) {
		return exec.CommandContext(ctx, cosign, args...).CombinedOutput()
	}
)

// releaseSigningIdentity is the certificate identity (SAN) the release
// workflow signs with when run for tag.
func releaseSigningIdentity(tag string) string {
	return releaseSigningWorkflow + "@refs/tags/" + tag
}

// cosignVerifyBlobArgs builds the cosign command line that checks checksumFile
// was signed by the mdpress release workflow for tag.
func cosignVerifyBlobArgs(checksumFile, signatureFile, certificateFile, tag string) []string {
	return []string{
		"verify-blob",
		"--certificate", certificateFile,
		"--signature", signatureFile,
		"--certificate-identity", releaseSigningIdentity(tag),
		"--certificate-oidc-issuer", releaseSigningIssuer,
		checksumFile,
	}
}

// findReleaseAssetURL returns the download URL of the asset called name.
func findReleaseAssetURL(release *gitHubRelease, name string) string {
	for _, asset := range release.Assets {
		if asset.Name == name {
			return asset.URL
		}
	}
	return ""
}

// verifyChecksumsSignature checks checksumData against its cosign signature
// when cosign is installed. It reports false with no error when cosign is not
// available, so the caller can tell the user how to check by hand. With cosign
// present, a missing or invalid signature is an error: an attacker who can
// replace checksums.txt can also delete its signature.
func verifyChecksumsSignature(ctx context.Context, release *gitHubRelease, checksumName string, checksumData []byte) (bool, error) {
	cosign, err := upgradeLookPath("cosign")
	if err != nil {
		slog.Debug("cosign not found; skipping signature verification", slog.Any("error", err))
		return false, nil
	}
	if !releaseTagPattern.MatchString(release.TagName) {
		return false, fmt.Errorf("unexpected release tag %q", release.TagName)
	}

	sigName, certName := checksumName+".sig", checksumName+".pem"
	sigURL, certURL := findReleaseAssetURL(release, sigName), findReleaseAssetURL(release, certName)
	if sigURL == "" || certURL == "" {
		return false, fmt.Errorf("release %s publishes no signature for %s (expected %s and %s)", release.TagName, checksumName, sigName, certName)
	}
	if !isGitHubDownloadURL(sigURL) || !isGitHubDownloadURL(certURL) {
		return false, errors.New("signature URL has unexpected host (expected github.com or *.githubusercontent.com)")
	}
	sigData, err := downloadBinary(ctx, sigURL)
	if err != nil {
		return false, fmt.Errorf("failed to download %s: %w", sigName, err)
	}
	certData, err := downloadBinary(ctx, certURL)
	if err != nil {
		return false, fmt.Errorf("failed to download %s: %w", certName, err)
	}

	dir, err := os.MkdirTemp("", "mdpress-upgrade-verify-*")
	if err != nil {
		return false, fmt.Errorf("failed to create a directory for signature verification: %w", err)
	}
	defer os.RemoveAll(dir) //nolint:errcheck
	// Fixed local names: the asset names come from the network.
	checksumFile := filepath.Join(dir, "checksums.txt")
	sigFile := filepath.Join(dir, "checksums.txt.sig")
	certFile := filepath.Join(dir, "checksums.txt.pem")
	for file, data := range map[string][]byte{checksumFile: checksumData, sigFile: sigData, certFile: certData} {
		if err := os.WriteFile(file, data, 0o600); err != nil {
			return false, fmt.Errorf("failed to stage %s for verification: %w", filepath.Base(file), err)
		}
	}

	verifyCtx, cancel := context.WithTimeout(ctx, cosignVerifyTimeout)
	defer cancel()
	out, err := upgradeRunCosign(verifyCtx, cosign, cosignVerifyBlobArgs(checksumFile, sigFile, certFile, release.TagName))
	if err != nil {
		return false, fmt.Errorf("cosign could not verify that %s was signed by %s: %w\n%s",
			checksumName, releaseSigningIdentity(release.TagName), err, strings.TrimSpace(string(out)))
	}
	slog.Info("checksum file signature verified", slog.String("identity", releaseSigningIdentity(release.TagName)))
	return true, nil
}

// printManualSignatureVerification tells a user without cosign how to check
// the release signature themselves.
func printManualSignatureVerification(checksumName, tag string) {
	utils.Warning("cosign not found: the signature on %s was not verified", checksumName)
	fmt.Println("    To verify it yourself, install cosign (https://docs.sigstore.dev/cosign/system_config/installation/),")
	fmt.Printf("    download %[1]s, %[1]s.sig and %[1]s.pem from the %[2]s release, and run:\n", checksumName, tag)
	fmt.Printf("      cosign verify-blob --certificate %[1]s.pem --signature %[1]s.sig \\\n", checksumName)
	fmt.Printf("        --certificate-identity %s \\\n", releaseSigningIdentity(tag))
	fmt.Printf("        --certificate-oidc-issuer %s %s\n", releaseSigningIssuer, checksumName)
}

// writeBinaryFile writes binary data to a file with executable permissions.
func writeBinaryFile(path string, data []byte) error {
	// Ensure parent directory exists.
	if err := utils.EnsureDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("cannot create directory: %w", err)
	}

	// Write with executable permissions.
	if err := os.WriteFile(path, data, 0o755); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}

	// Explicitly set permissions: os.WriteFile only applies the mode when
	// creating a new file. If the file was pre-created (e.g. by os.CreateTemp
	// with 0o600), the execute bits would be missing.
	if err := os.Chmod(path, 0o755); err != nil { //nolint:gosec // G302: binary must be executable
		return fmt.Errorf("failed to set executable permissions: %w", err)
	}

	return nil
}
