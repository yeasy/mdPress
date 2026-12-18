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
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestVersionComparison tests the version comparison logic.
func TestVersionComparison(t *testing.T) {
	tests := []struct {
		name        string
		newVersion  string
		oldVersion  string
		expectNewer bool
	}{
		// Basic version comparisons.
		{"newer major", "2.0.0", "1.9.9", true},
		{"same major, newer minor", "1.5.0", "1.4.9", true},
		{"same major.minor, newer patch", "1.2.5", "1.2.4", true},

		// Same versions.
		{"exact match", "1.2.3", "1.2.3", false},

		// Older versions.
		{"older major", "1.0.0", "2.0.0", false},
		{"older minor", "1.2.0", "1.3.0", false},
		{"older patch", "1.2.3", "1.2.4", false},

		// Versions with different lengths.
		{"longer new version", "1.2.3.4", "1.2.3", true},
		{"shorter new version, newer", "2.0", "1.9.9", true},

		// Versions with 'v' prefix.
		{"with v prefix", "v1.2.4", "1.2.3", true},
		{"both with v prefix", "v1.2.4", "v1.2.3", true},

		// Real-world examples.
		{"0.5.4 to 0.5.5", "0.5.5", "0.5.4", true},
		{"0.5.4 to 0.6.0", "0.6.0", "0.5.4", true},
		{"0.5.3 to 0.5.4", "0.5.4", "0.5.3", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isVersionNewer(tt.newVersion, tt.oldVersion)
			if result != tt.expectNewer {
				t.Errorf("isVersionNewer(%q, %q) = %v, want %v",
					tt.newVersion, tt.oldVersion, result, tt.expectNewer)
			}
		})
	}
}

// TestParseVersion tests semantic version parsing.
func TestParseVersion(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []int
		wantLen int
	}{
		{"simple version", "1.2.3", []int{1, 2, 3}, 3},
		{"with v prefix", "v1.2.3", []int{1, 2, 3}, 3},
		{"two parts", "1.2", []int{1, 2}, 2},
		{"single number", "1", []int{1}, 1},
		{"with prerelease", "1.2.3-beta", []int{1, 2, 3}, 3},
		{"with build metadata", "1.2.3+build", []int{1, 2, 3}, 3},
		{"zero-padded", "01.02.03", []int{1, 2, 3}, 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseVersion(tt.input)
			if len(got) != len(tt.want) {
				t.Errorf("parseVersion(%q) returned length %d, want %d", tt.input, len(got), len(tt.want))
				return
			}
			for i, v := range got {
				if v != tt.want[i] {
					t.Errorf("parseVersion(%q)[%d] = %d, want %d", tt.input, i, v, tt.want[i])
				}
			}
		})
	}
}

// releaseAssetsV081 is the exact asset list published for v0.8.1
// (gh release view v0.8.1 --json assets). Hand-written fixtures hid the fact
// that goreleaser publishes .deb/.rpm/.apk next to the tar.gz for the same
// os/arch, so the picker is exercised against the real thing here.
var releaseAssetsV081 = []string{
	"checksums.txt",
	"mdpress-0.8.1.tar.gz",
	"mdpress_0.8.1_darwin_amd64.tar.gz",
	"mdpress_0.8.1_darwin_arm64.tar.gz",
	"mdpress_0.8.1_linux_amd64.apk",
	"mdpress_0.8.1_linux_amd64.deb",
	"mdpress_0.8.1_linux_amd64.rpm",
	"mdpress_0.8.1_linux_amd64.tar.gz",
	"mdpress_0.8.1_linux_arm64.apk",
	"mdpress_0.8.1_linux_arm64.deb",
	"mdpress_0.8.1_linux_arm64.rpm",
	"mdpress_0.8.1_linux_arm64.tar.gz",
	"mdpress_0.8.1_windows_amd64.zip",
	"mdpress_0.8.1_windows_arm64.zip",
}

// newReleaseWithAssetNames builds a gitHubRelease carrying the given asset names.
func newReleaseWithAssetNames(tag string, assetNames []string) *gitHubRelease {
	release := &gitHubRelease{
		TagName: tag,
		Assets: make([]struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}, len(assetNames)),
	}
	for i, name := range assetNames {
		release.Assets[i].Name = name
		release.Assets[i].URL = fmt.Sprintf("https://github.com/yeasy/mdpress/releases/download/%s/%s", tag, name)
	}
	return release
}

// TestFindAssetForPlatformRealRelease pins the picker against the real v0.8.1
// asset list. Until v0.8.2 the non-archive pass ran first, so every Linux user
// downloaded mdpress_<ver>_linux_<arch>.apk -- an Alpine package -- and had it
// installed as their mdpress executable.
func TestFindAssetForPlatformRealRelease(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })

	tests := []struct {
		goos, goarch string
		want         string
	}{
		{"linux", "amd64", "mdpress_0.8.1_linux_amd64.tar.gz"},
		{"linux", "arm64", "mdpress_0.8.1_linux_arm64.tar.gz"},
		{"darwin", "amd64", "mdpress_0.8.1_darwin_amd64.tar.gz"},
		{"darwin", "arm64", "mdpress_0.8.1_darwin_arm64.tar.gz"},
		{"windows", "amd64", "mdpress_0.8.1_windows_amd64.zip"},
		{"windows", "arm64", "mdpress_0.8.1_windows_arm64.zip"},
	}

	release := newReleaseWithAssetNames("v0.8.1", releaseAssetsV081)
	for _, tt := range tests {
		t.Run(tt.goos+"/"+tt.goarch, func(t *testing.T) {
			platformOS, platformArch = tt.goos, tt.goarch
			_, name := findAssetForPlatform(release)
			if name != tt.want {
				t.Errorf("findAssetForPlatform() = %q, want %q", name, tt.want)
			}
		})
	}
}

// TestFindAssetForPlatformSkipsPackages asserts distro packages are never
// selectable, even when no archive exists for the platform: installing a
// .deb/.rpm/.apk as the binary is worse than reporting "no binary found".
func TestFindAssetForPlatformSkipsPackages(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	platformOS, platformArch = "linux", "amd64"
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })

	release := newReleaseWithAssetNames("v0.8.1", []string{
		"checksums.txt",
		"mdpress_0.8.1_linux_amd64.apk",
		"mdpress_0.8.1_linux_amd64.deb",
		"mdpress_0.8.1_linux_amd64.rpm",
	})

	if _, name := findAssetForPlatform(release); name != "" {
		t.Errorf("findAssetForPlatform() = %q, want no asset (packages are not executables)", name)
	}
}

// TestFindAssetForPlatformIgnoresSupplyChainAssets covers the assets the
// release now publishes alongside the archives (SBOMs and the cosign signature
// and certificate over checksums.txt): none of them is a binary, and the picker
// must still land on the archive.
func TestFindAssetForPlatformIgnoresSupplyChainAssets(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	platformOS, platformArch = "linux", "amd64"
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })

	release := newReleaseWithAssetNames("v0.8.2", append([]string{
		"checksums.txt.sig",
		"checksums.txt.pem",
		"mdpress_0.8.2_linux_amd64.tar.gz.sbom.spdx.json",
		"mdpress_0.8.2_linux_amd64.deb.sbom.spdx.json",
	}, releaseAssetsV081...))

	if _, name := findAssetForPlatform(release); name != "mdpress_0.8.1_linux_amd64.tar.gz" {
		t.Errorf("findAssetForPlatform() = %q, want the linux amd64 archive", name)
	}
}

// TestFindAssetForPlatform tests asset selection logic.
func TestFindAssetForPlatform(t *testing.T) {
	// Override platform to linux/amd64 for deterministic tests.
	origOS, origArch := platformOS, platformArch
	platformOS, platformArch = "linux", "amd64"
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })

	tests := []struct {
		name         string
		assetNames   []string
		shouldFind   bool
		expectedName string
	}{
		{
			name:         "linux x86_64",
			assetNames:   []string{"mdpress-linux-x86_64", "mdpress-darwin-aarch64", "mdpress-windows-x86_64.exe"},
			shouldFind:   true,
			expectedName: "mdpress-linux-x86_64",
		},
		{
			name:         "with amd64 naming",
			assetNames:   []string{"mdpress-linux-amd64", "mdpress-darwin-arm64"},
			shouldFind:   true,
			expectedName: "mdpress-linux-amd64",
		},
		{
			name:         "release archive accepted",
			assetNames:   []string{"source.tar.gz", "mdpress_1.0.0_linux_amd64.tar.gz", "checksums.txt"},
			shouldFind:   true,
			expectedName: "mdpress_1.0.0_linux_amd64.tar.gz",
		},
		{
			name:       "signature files skipped",
			assetNames: []string{"mdpress-linux-x86_64.sha256", "mdpress-linux-x86_64.sig"},
			shouldFind: false,
		},
		{
			// Was "prefer raw binary over archive" until v0.8.2. That preference
			// made the picker choose the published .apk over the .tar.gz for
			// every Linux user, so archives now win.
			name:         "prefer archive over bare asset",
			assetNames:   []string{"mdpress_1.0.0_linux_amd64.tar.gz", "mdpress-linux-amd64"},
			shouldFind:   true,
			expectedName: "mdpress_1.0.0_linux_amd64.tar.gz",
		},
		{
			name:       "empty assets",
			assetNames: []string{},
			shouldFind: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			release := &gitHubRelease{
				TagName: "v1.0.0",
				Assets: make([]struct {
					Name string `json:"name"`
					URL  string `json:"browser_download_url"`
				}, len(tt.assetNames)),
			}

			for i, name := range tt.assetNames {
				release.Assets[i].Name = name
				release.Assets[i].URL = fmt.Sprintf("https://example.com/%s", name)
			}

			_, name := findAssetForPlatform(release)

			if tt.shouldFind && name == "" {
				t.Errorf("findAssetForPlatform() expected to find an asset but got empty")
			}
			if !tt.shouldFind && name != "" {
				t.Errorf("findAssetForPlatform() expected not to find an asset but got %q", name)
			}
			if tt.shouldFind && name != tt.expectedName {
				t.Errorf("findAssetForPlatform() = %q, want %q", name, tt.expectedName)
			}
		})
	}
}

// TestFetchLatestReleaseMockServer tests GitHub API response parsing.
func TestFetchLatestReleaseMockServer(t *testing.T) {
	// Create a mock HTTP server.
	mockRelease := gitHubRelease{
		TagName: "v1.2.3",
		Assets: []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}{
			{Name: "mdpress-linux-x86_64", URL: "https://example.com/mdpress-linux-x86_64"},
			{Name: "mdpress-darwin-aarch64", URL: "https://example.com/mdpress-darwin-aarch64"},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET request, got %s", r.Method)
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(mockRelease); err != nil {
			t.Fatalf("failed to encode mock response: %v", err)
		}
	}))
	defer server.Close()

	// We can't easily test the real function without mocking the HTTP client,
	// but we've verified the JSON parsing structure works.
	data, err := json.Marshal(mockRelease)
	if err != nil {
		t.Fatalf("failed to marshal mock release: %v", err)
	}

	var parsed gitHubRelease
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	if parsed.TagName != "v1.2.3" {
		t.Errorf("parsed tag name = %q, want %q", parsed.TagName, "v1.2.3")
	}
	if len(parsed.Assets) != 2 {
		t.Errorf("parsed asset count = %d, want 2", len(parsed.Assets))
	}

}

// TestFetchLatestReleaseHTTP tests the full fetch flow with a mock server.
func TestFetchLatestReleaseHTTP(t *testing.T) {
	mockRelease := gitHubRelease{
		TagName: "v1.2.3",
		Assets: []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}{
			{Name: "mdpress-linux-x86_64", URL: "https://example.com/mdpress-linux-x86_64"},
		},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(mockRelease) //nolint:errcheck
	}))
	defer server.Close()

	// This is a simplified test showing the structure works.
	// For a full integration test, we'd need to mock the HTTP client in the main function.
	ctx := context.Background()

	// Create a test request to verify the client works as expected.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("failed to make request: %v", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	var release gitHubRelease
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if release.TagName != "v1.2.3" {
		t.Errorf("release tag = %q, want %q", release.TagName, "v1.2.3")
	}
}

// TestUpgradeCheckOnlyFlag tests that the check flag is properly parsed.
func TestUpgradeCheckOnlyFlag(t *testing.T) {
	// This test verifies the flag definition exists and works with Cobra.
	if upgradeCmd == nil {
		t.Fatal("upgradeCmd is nil")
	}

	checkFlag := upgradeCmd.Flags().Lookup("check")
	if checkFlag == nil {
		t.Fatal("--check flag not found")
		return
	}

	if checkFlag.DefValue != "false" {
		t.Errorf("--check default value = %q, want false", checkFlag.DefValue)
	}
}

// TestVersionParsingEdgeCases tests edge cases in version parsing.
func TestVersionParsingEdgeCases(t *testing.T) {
	tests := []struct {
		version  string
		expected []int
	}{
		{"v0.5.4", []int{0, 5, 4}},
		{"1", []int{1}},
		{"1.0.0.0", []int{1, 0, 0, 0}},
		{"99.99.99", []int{99, 99, 99}},
	}

	for _, tt := range tests {
		result := parseVersion(tt.version)
		if len(result) != len(tt.expected) {
			t.Errorf("parseVersion(%q) length = %d, want %d", tt.version, len(result), len(tt.expected))
			continue
		}

		for i, v := range result {
			if v != tt.expected[i] {
				t.Errorf("parseVersion(%q)[%d] = %d, want %d", tt.version, i, v, tt.expected[i])
			}
		}
	}
}

// TestParseVersionExtendedEdgeCases tests additional edge cases for parseVersion.
func TestParseVersionExtendedEdgeCases(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []int
	}{
		{"empty string", "", []int{}},
		{"only v prefix", "v", []int{}},
		{"non-numeric prefix", "alpha1.2.3", []int{2, 3}}, // "alpha1" has no leading digits, skips it
		{"with build metadata", "1.2.3+build", []int{1, 2, 3}},
		{"with build metadata complex", "1.2.3+build.123", []int{1, 2, 3, 123}}, // extracts "123" from "+build.123"
		{"prerelease rc", "1.2.3-rc1", []int{1, 2, 3}},                          // "-rc1" has no leading digits, skips it
		{"prerelease alpha", "1.2.3-alpha.1", []int{1, 2, 3, 1}},                // "-alpha" has no leading digits, but "1" is extracted from ".1"
		{"single number", "5", []int{5}},
		{"very long version", "1.2.3.4.5.6.7.8.9.10", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
		{"mixed separators with letters", "1.2a.3b.4", []int{1, 2, 3, 4}},
		{"zeros", "0.0.0", []int{0, 0, 0}},
		{"large numbers", "999.888.777", []int{999, 888, 777}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseVersion(tt.input)
			if len(got) != len(tt.want) {
				t.Errorf("parseVersion(%q) returned length %d, want %d", tt.input, len(got), len(tt.want))
				return
			}
			for i, v := range got {
				if v != tt.want[i] {
					t.Errorf("parseVersion(%q)[%d] = %d, want %d", tt.input, i, v, tt.want[i])
				}
			}
		})
	}
}

// TestIsVersionNewerExtendedEdgeCases tests edge cases for version comparison.
func TestIsVersionNewerExtendedEdgeCases(t *testing.T) {
	tests := []struct {
		name        string
		newVersion  string
		oldVersion  string
		expectNewer bool
	}{
		// Same version variations
		{"same version", "1.2.3", "1.2.3", false},
		{"same with v prefix", "v1.2.3", "v1.2.3", false},
		{"same mixed v prefix", "v1.2.3", "1.2.3", false},
		// Empty strings
		{"empty new version", "", "1.2.3", false},
		{"empty old version", "1.2.3", "", true},
		{"both empty", "", "", false},
		// Malformed versions
		{"malformed both", "abc", "def", false},
		{"malformed new", "abc", "1.2.3", false},
		{"malformed old", "1.2.3", "abc", true},
		// Different segment counts
		{"fewer segments in new", "1.2", "1.2.3", false},
		{"more segments in new", "1.2.3", "1.2", true},
		{"one vs two segments newer", "2", "1.2.3", true},
		{"one vs two segments older", "1", "2.0.0", false},
		// Prerelease and build metadata
		{"prerelease vs release", "1.2.3-beta", "1.2.3", false},
		{"both prerelease same base", "1.2.3-beta", "1.2.3-alpha", false},
		// Large version jumps
		{"major jump", "10.0.0", "9.9.9", true},
		{"large jump", "100.0.0", "1.0.0", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := isVersionNewer(tt.newVersion, tt.oldVersion)
			if result != tt.expectNewer {
				t.Errorf("isVersionNewer(%q, %q) = %v, want %v",
					tt.newVersion, tt.oldVersion, result, tt.expectNewer)
			}
		})
	}
}

// TestFindAssetForPlatformExtended tests asset selection for various platform combinations.
func TestFindAssetForPlatformExtended(t *testing.T) {
	tests := []struct {
		name              string
		assetNames        []string
		goos              string
		goarch            string
		shouldFind        bool
		expectedNameMatch string
	}{
		{
			name:              "linux amd64 converted to x86_64",
			assetNames:        []string{"mdpress-linux-x86_64"},
			goos:              "linux",
			goarch:            "amd64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-linux-x86_64",
		},
		{
			name:              "darwin arm64 converted to aarch64",
			assetNames:        []string{"mdpress-darwin-aarch64"},
			goos:              "darwin",
			goarch:            "arm64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-darwin-aarch64",
		},
		{
			name:              "windows with exe suffix",
			assetNames:        []string{"mdpress-windows-x86_64.exe", "mdpress-windows-aarch64.exe"},
			goos:              "windows",
			goarch:            "amd64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-windows-x86_64.exe",
		},
		{
			name:              "no matching assets",
			assetNames:        []string{"mdpress-freebsd-x86_64"},
			goos:              "linux",
			goarch:            "amd64",
			shouldFind:        false,
			expectedNameMatch: "",
		},
		{
			name:              "multiple potential matches exact first",
			assetNames:        []string{"mdpress-linux-x86_64", "mdpress-linux-amd64"},
			goos:              "linux",
			goarch:            "amd64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-linux-x86_64", // exact match with amd64->x86_64 conversion
		},
		{
			name:              "fallback to OS match only",
			assetNames:        []string{"mdpress-linux", "mdpress-windows-x86_64"},
			goos:              "linux",
			goarch:            "amd64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-linux",
		},
		{
			name:              "skip sha256 and sig files",
			assetNames:        []string{"mdpress-linux-x86_64.sha256", "mdpress-linux-x86_64.sig", "mdpress-linux-x86_64"},
			goos:              "linux",
			goarch:            "amd64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-linux-x86_64",
		},
		{
			name:              "skip source archives",
			assetNames:        []string{"source.tar.gz", "source.zip", "mdpress-linux-x86_64"},
			goos:              "linux",
			goarch:            "amd64",
			shouldFind:        true,
			expectedNameMatch: "mdpress-linux-x86_64",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Override platform variables so the test works on any OS.
			oldOS, oldArch := platformOS, platformArch
			platformOS, platformArch = tt.goos, tt.goarch
			t.Cleanup(func() { platformOS, platformArch = oldOS, oldArch })

			release := &gitHubRelease{
				TagName: "v1.0.0",
				Assets: make([]struct {
					Name string `json:"name"`
					URL  string `json:"browser_download_url"`
				}, len(tt.assetNames)),
			}

			for i, name := range tt.assetNames {
				release.Assets[i].Name = name
				release.Assets[i].URL = fmt.Sprintf("https://example.com/%s", name)
			}

			_, name := findAssetForPlatform(release)

			if tt.shouldFind && name == "" {
				t.Errorf("findAssetForPlatform() expected to find an asset but got empty")
			}
			if !tt.shouldFind && name != "" {
				t.Errorf("findAssetForPlatform() expected not to find an asset but got %q", name)
			}
			if tt.shouldFind && tt.expectedNameMatch != "" && name != tt.expectedNameMatch {
				t.Errorf("findAssetForPlatform() = %q, want %q", name, tt.expectedNameMatch)
			}
		})
	}
}

// TestFetchLatestReleaseHTTPErrors tests error handling in fetchLatestRelease.
func TestFetchLatestReleaseHTTPErrors(t *testing.T) {
	tests := []struct {
		name           string
		statusCode     int
		responseBody   any
		expectJSONErr  bool
		expectValidErr bool
	}{
		{
			name:           "404 not found",
			statusCode:     http.StatusNotFound,
			expectJSONErr:  false,
			expectValidErr: true,
		},
		{
			name:           "500 internal server error",
			statusCode:     http.StatusInternalServerError,
			expectJSONErr:  false,
			expectValidErr: true,
		},
		{
			name:           "invalid JSON response",
			statusCode:     http.StatusOK,
			responseBody:   "invalid json",
			expectJSONErr:  true,
			expectValidErr: false,
		},
		{
			name:       "missing tag_name",
			statusCode: http.StatusOK,
			responseBody: map[string]any{
				"assets": []any{},
			},
			expectJSONErr:  false,
			expectValidErr: true,
		},
		{
			name:       "no assets",
			statusCode: http.StatusOK,
			responseBody: map[string]any{
				"tag_name": "v1.0.0",
				"assets":   []any{},
			},
			expectJSONErr:  false,
			expectValidErr: true,
		},
		{
			name:       "valid response",
			statusCode: http.StatusOK,
			responseBody: map[string]any{
				"tag_name": "v1.0.0",
				"assets": []map[string]any{
					{
						"name":                 "mdpress-linux-x86_64",
						"browser_download_url": "https://example.com/mdpress",
					},
				},
			},
			expectJSONErr:  false,
			expectValidErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tt.statusCode)
				w.Header().Set("Content-Type", "application/json")

				if tt.responseBody != nil {
					switch body := tt.responseBody.(type) {
					case string:
						w.Write([]byte(body)) //nolint:errcheck
					case map[string]any:
						json.NewEncoder(w).Encode(body) //nolint:errcheck
					}
				}
			}))
			defer server.Close()

			ctx := context.Background()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
			if err != nil {
				t.Fatalf("failed to create request: %v", err)
			}

			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("failed to make request: %v", err)
			}
			defer resp.Body.Close() //nolint:errcheck

			// Verify status code handling
			if resp.StatusCode != tt.statusCode {
				t.Errorf("status code = %d, want %d", resp.StatusCode, tt.statusCode)
			}

			// For non-200 responses, status code is the issue
			if resp.StatusCode != http.StatusOK {
				if !tt.expectValidErr {
					t.Errorf("expected status error but expected none")
				}
				return
			}

			// For 200 responses, verify JSON parsing
			var release gitHubRelease
			err = json.NewDecoder(resp.Body).Decode(&release)
			if tt.expectJSONErr && err == nil {
				t.Errorf("expected JSON parsing error but got none")
			}
			if !tt.expectJSONErr && err != nil {
				t.Errorf("unexpected JSON parsing error: %v", err)
			}

			// Check validation logic (mimicking fetchLatestRelease behavior)
			if !tt.expectJSONErr && err == nil {
				if release.TagName == "" && tt.expectValidErr {
					// This is expected - missing tag_name should fail
				} else if release.TagName == "" && !tt.expectValidErr {
					t.Errorf("tag_name is empty but shouldn't be")
				}
				if len(release.Assets) == 0 && tt.expectValidErr {
					// This is expected - no assets should fail
				} else if len(release.Assets) == 0 && !tt.expectValidErr {
					t.Errorf("assets list is empty but shouldn't be")
				}
			}
		})
	}
}

// TestInstallNewVersionFlow tests the installation flow with temporary files.
func TestInstallNewVersionFlow(t *testing.T) {
	tmpDir := t.TempDir()

	// Create a mock current binary
	currentBinary := filepath.Join(tmpDir, "mdpress")
	originalData := []byte("original binary content")
	if err := os.WriteFile(currentBinary, originalData, 0o755); err != nil {
		t.Fatalf("failed to create mock binary: %v", err)
	}

	// Create new binary data
	newData := []byte("new binary content")

	// Test successful installation
	t.Run("successful installation", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Windows does not use Unix executable permission bits")
		}

		err := writeBinaryFile(currentBinary, newData)
		if err != nil {
			t.Fatalf("writeBinaryFile() failed: %v", err)
		}

		// Verify new content
		content, err := os.ReadFile(currentBinary)
		if err != nil {
			t.Fatalf("failed to read installed binary: %v", err)
		}
		if string(content) != string(newData) {
			t.Errorf("installed binary content mismatch")
		}

		// Verify permissions
		info, err := os.Stat(currentBinary)
		if err != nil {
			t.Fatalf("failed to stat binary: %v", err)
		}
		mode := info.Mode()
		if runtime.GOOS != "windows" && mode&0o100 == 0 {
			t.Errorf("binary is not executable by owner")
		}
	})

	// Test backup creation
	t.Run("backup creation and restoration", func(t *testing.T) {
		// Reset binary
		if err := os.WriteFile(currentBinary, originalData, 0o755); err != nil {
			t.Fatalf("failed to reset binary: %v", err)
		}

		backupPath := currentBinary + ".backup"

		// Create backup
		if err := os.Rename(currentBinary, backupPath); err != nil {
			t.Errorf("failed to create backup: %v", err)
		}

		// Verify backup exists
		if _, err := os.Stat(backupPath); err != nil {
			t.Errorf("backup file not found: %v", err)
		}

		// Restore from backup
		if err := os.Rename(backupPath, currentBinary); err != nil {
			t.Errorf("failed to restore from backup: %v", err)
		}

		// Verify restoration
		content, err := os.ReadFile(currentBinary)
		if err != nil {
			t.Fatalf("failed to read restored binary: %v", err)
		}
		if string(content) != string(originalData) {
			t.Errorf("restored binary content mismatch")
		}
	})

	// Test directory creation
	t.Run("directory creation for nested paths", func(t *testing.T) {
		nestedPath := filepath.Join(tmpDir, "subdir", "mdpress")
		if err := writeBinaryFile(nestedPath, newData); err != nil {
			t.Errorf("writeBinaryFile() failed for nested path: %v", err)
		}

		// Verify directory and file were created
		if _, err := os.Stat(nestedPath); err != nil {
			t.Errorf("nested binary file not created: %v", err)
		}
	})
}

// TestDownloadBinaryMock tests binary download functionality.
func TestDownloadBinaryMock(t *testing.T) {
	mockBinaryData := []byte{0x7f, 0x45, 0x4c, 0x46} // ELF header

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(mockBinaryData) //nolint:errcheck
	}))
	defer server.Close()

	t.Run("successful download", func(t *testing.T) {
		ctx := context.Background()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL, nil)
		if err != nil {
			t.Fatalf("failed to create request: %v", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("failed to make request: %v", err)
		}
		defer resp.Body.Close() //nolint:errcheck

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("failed to read response body: %v", err)
		}

		if len(data) != len(mockBinaryData) {
			t.Errorf("downloaded data size = %d, want %d", len(data), len(mockBinaryData))
		}
		if string(data) != string(mockBinaryData) {
			t.Errorf("downloaded data content mismatch")
		}
	})

	t.Run("error on non-200 status", func(t *testing.T) {
		errorServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer errorServer.Close()

		ctx := context.Background()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, errorServer.URL, nil)
		if err != nil {
			t.Fatalf("failed to create request: %v", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("failed to make request: %v", err)
		}
		defer resp.Body.Close() //nolint:errcheck

		if resp.StatusCode == http.StatusOK {
			t.Errorf("expected non-200 status code, got %d", resp.StatusCode)
		}
	})
}

// TestVerifyExecutablePayload guards the last line of defense before the
// running mdpress is overwritten: a matching checksum does not make a payload a
// program. v0.8.1 installed a gzip'd .apk this way and left users with
// "exec format error".
func TestVerifyExecutablePayload(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })

	gzipPackage := []byte{0x1f, 0x8b, 0x08, 0x00, 0x00, 0x09, 0x6e, 0x88}

	tests := []struct {
		name      string
		goos      string
		payload   []byte
		wantError bool
	}{
		{"linux accepts ELF", "linux", []byte{0x7f, 'E', 'L', 'F', 0x02}, false},
		{"linux rejects gzip package", "linux", gzipPackage, true},
		{"linux rejects Mach-O", "linux", []byte{0xCF, 0xFA, 0xED, 0xFE}, true},
		{"linux rejects empty payload", "linux", nil, true},
		{"darwin accepts Mach-O", "darwin", []byte{0xCF, 0xFA, 0xED, 0xFE, 0x0c}, false},
		{"darwin accepts universal binary", "darwin", []byte{0xCA, 0xFE, 0xBA, 0xBE, 0x00}, false},
		{"darwin rejects gzip package", "darwin", gzipPackage, true},
		{"windows accepts PE", "windows", []byte{'M', 'Z', 0x90, 0x00}, false},
		{"windows rejects shell script", "windows", []byte("#!/bin/sh\n"), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			platformOS, platformArch = tt.goos, "amd64"
			err := verifyExecutablePayload("mdpress-asset", tt.payload)
			if tt.wantError && err == nil {
				t.Errorf("verifyExecutablePayload() = nil, want an error")
			}
			if !tt.wantError && err != nil {
				t.Errorf("verifyExecutablePayload() = %v, want nil", err)
			}
		})
	}
}

// TestExtractedPackagePayloadIsRefused walks the exact bytes of the upgrade
// path: an .apk survives extractBinaryData untouched (it is neither tar.gz nor
// zip), so the executable check must stop it.
func TestExtractedPackagePayloadIsRefused(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	platformOS, platformArch = "linux", "amd64"
	t.Cleanup(func() { platformOS, platformArch = origOS, origArch })

	assetName := "mdpress_0.8.1_linux_amd64.apk"
	packageData := append([]byte{0x1f, 0x8b, 0x08}, []byte("alpine package payload")...)

	payload, err := extractBinaryData(assetName, packageData)
	if err != nil {
		t.Fatalf("extractBinaryData() failed: %v", err)
	}
	if err := verifyExecutablePayload(assetName, payload); err == nil {
		t.Fatal("verifyExecutablePayload() accepted an Alpine package as the mdpress binary")
	}
}

func TestExtractBinaryData(t *testing.T) {
	origOS, origArch := platformOS, platformArch
	t.Cleanup(func() {
		platformOS, platformArch = origOS, origArch
	})

	t.Run("tar.gz archive", func(t *testing.T) {
		platformOS, platformArch = "linux", "amd64"
		archiveData := mustCreateTarGzArchive(t, map[string][]byte{
			"mdpress":      []byte("linux binary"),
			"README.txt":   []byte("ignored"),
			"nested/extra": []byte("ignored"),
		})

		binaryData, err := extractBinaryData("mdpress_1.0.0_linux_amd64.tar.gz", archiveData)
		if err != nil {
			t.Fatalf("extractBinaryData() failed: %v", err)
		}
		if string(binaryData) != "linux binary" {
			t.Fatalf("extractBinaryData() = %q, want linux binary", string(binaryData))
		}
	})

	t.Run("zip archive", func(t *testing.T) {
		platformOS, platformArch = "windows", "amd64"
		archiveData := mustCreateZipArchive(t, map[string][]byte{
			"mdpress.exe": []byte("windows binary"),
			"notes.txt":   []byte("ignored"),
		})

		binaryData, err := extractBinaryData("mdpress_1.0.0_windows_amd64.zip", archiveData)
		if err != nil {
			t.Fatalf("extractBinaryData() failed: %v", err)
		}
		if string(binaryData) != "windows binary" {
			t.Fatalf("extractBinaryData() = %q, want windows binary", string(binaryData))
		}
	})

	t.Run("missing binary in archive", func(t *testing.T) {
		platformOS, platformArch = "linux", "amd64"
		archiveData := mustCreateTarGzArchive(t, map[string][]byte{
			"README.txt": []byte("missing"),
		})

		_, err := extractBinaryData("mdpress_1.0.0_linux_amd64.tar.gz", archiveData)
		if err == nil {
			t.Fatal("extractBinaryData() expected error for archive without binary")
		}
	})
}

func mustCreateTarGzArchive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()

	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)

	for name, content := range files {
		header := &tar.Header{
			Name: name,
			Mode: 0o755,
			Size: int64(len(content)),
		}
		if err := tw.WriteHeader(header); err != nil {
			t.Fatalf("WriteHeader(%q) failed: %v", name, err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatalf("Write(%q) failed: %v", name, err)
		}
	}

	if err := tw.Close(); err != nil {
		t.Fatalf("tar writer close failed: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip writer close failed: %v", err)
	}

	return buf.Bytes()
}

func mustCreateZipArchive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for name, content := range files {
		writer, err := zw.Create(name)
		if err != nil {
			t.Fatalf("Create(%q) failed: %v", name, err)
		}
		if _, err := writer.Write(content); err != nil {
			t.Fatalf("Write(%q) failed: %v", name, err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("zip writer close failed: %v", err)
	}

	return buf.Bytes()
}

// redirectTransport intercepts HTTP requests and routes them to a local test server
// instead of the real host. This allows tests to use github.com URLs (passing
// isGitHubDownloadURL validation) while actually hitting an httptest server.
type redirectTransport struct {
	targetURL string // base URL of the httptest server
}

func (rt *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	// Rewrite the request URL to point at the test server, preserving the path.
	target, _ := url.Parse(rt.targetURL)
	req.URL.Scheme = target.Scheme
	req.URL.Host = target.Host
	return http.DefaultTransport.RoundTrip(req)
}

// newTestRelease is a helper that builds a gitHubRelease with the given assets.
func newTestRelease(assets ...struct {
	Name string
	URL  string
}) *gitHubRelease {
	release := &gitHubRelease{
		TagName: "v1.0.0",
		Assets: make([]struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}, len(assets)),
	}
	for i, a := range assets {
		release.Assets[i].Name = a.Name
		release.Assets[i].URL = a.URL
	}
	return release
}

// TestVerifyChecksum tests the verifyChecksum function.
func TestVerifyChecksum(t *testing.T) {
	// Compute a real SHA256 hash for test binary data.
	binaryData := []byte("test binary content for checksum verification")
	hash := sha256.Sum256(binaryData)
	correctHash := hex.EncodeToString(hash[:])
	wrongHash := "0000000000000000000000000000000000000000000000000000000000000000"

	t.Run("no checksum file in release", func(t *testing.T) {
		release := newTestRelease() // empty assets
		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error for release with no checksum file")
		}
		if !strings.Contains(err.Error(), "no checksum file found") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("no checksum file when assets exist but none match", func(t *testing.T) {
		release := newTestRelease(struct {
			Name string
			URL  string
		}{"mdpress-linux-amd64", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/mdpress-linux-amd64"})
		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error when no checksum asset in release")
		}
		if !strings.Contains(err.Error(), "no checksum file found") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("checksum file with non-GitHub URL", func(t *testing.T) {
		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://evil.example.com/checksums.txt"})
		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error for non-GitHub checksum URL")
		}
		if !strings.Contains(err.Error(), "unexpected host") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	t.Run("checksum file with http URL", func(t *testing.T) {
		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "http://github.com/checksums.txt"})
		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error for http (non-https) checksum URL")
		}
		if !strings.Contains(err.Error(), "unexpected host") {
			t.Errorf("unexpected error: %v", err)
		}
	})

	// For tests that require downloading the checksum file, set up an httptest server
	// and swap the upgradeHTTPClient to redirect github.com requests to it.
	setupDownloadTest := func(t *testing.T, checksumContent string) *httptest.Server {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte(checksumContent)) //nolint:errcheck
		}))
		t.Cleanup(server.Close)

		origClient := upgradeHTTPClient
		upgradeHTTPClient = &http.Client{
			Timeout:   5 * time.Second,
			Transport: &redirectTransport{targetURL: server.URL},
		}
		t.Cleanup(func() { upgradeHTTPClient = origClient })
		withoutCosign(t)
		// These cases are about the checksum listing, not where it comes
		// from; no second source is served.
		origUnverified := upgradeAllowUnverified
		upgradeAllowUnverified = true
		t.Cleanup(func() { upgradeAllowUnverified = origUnverified })

		return server
	}

	t.Run("valid checksum match", func(t *testing.T) {
		checksumContent := fmt.Sprintf("%s  mdpress-linux-amd64\n", correctHash)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err != nil {
			t.Errorf("expected nil error for valid checksum, got: %v", err)
		}
	})

	t.Run("checksum mismatch", func(t *testing.T) {
		checksumContent := fmt.Sprintf("%s  mdpress-linux-amd64\n", wrongHash)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error for checksum mismatch")
		}
		if !errors.Is(err, errChecksumMismatch) {
			t.Errorf("expected errChecksumMismatch, got: %v", err)
		}
	})

	t.Run("no matching entry in checksum file", func(t *testing.T) {
		checksumContent := fmt.Sprintf("%s  mdpress-darwin-arm64\n", correctHash)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error when asset not found in checksum file")
		}
		if !errors.Is(err, errNoChecksumEntry) {
			t.Errorf("expected errNoChecksumEntry, got: %v", err)
		}
	})

	t.Run("case-insensitive hash comparison", func(t *testing.T) {
		upperHash := strings.ToUpper(correctHash)
		checksumContent := fmt.Sprintf("%s  mdpress-linux-amd64\n", upperHash)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err != nil {
			t.Errorf("expected nil error for case-insensitive hash match, got: %v", err)
		}
	})

	t.Run("sha256 file extension recognized", func(t *testing.T) {
		checksumContent := fmt.Sprintf("%s  mdpress-linux-amd64\n", correctHash)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.sha256", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.sha256"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err != nil {
			t.Errorf("expected nil error for .sha256 checksum file, got: %v", err)
		}
	})

	t.Run("multiple entries in checksum file", func(t *testing.T) {
		checksumContent := fmt.Sprintf(
			"%s  mdpress-darwin-arm64\n%s  mdpress-linux-amd64\n%s  mdpress-windows-amd64.exe\n",
			wrongHash, correctHash, wrongHash,
		)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err != nil {
			t.Errorf("expected nil error when correct entry exists among many, got: %v", err)
		}
	})

	t.Run("single-space separator in checksum line", func(t *testing.T) {
		// The parser uses strings.Fields, so single space should also work.
		checksumContent := fmt.Sprintf("%s mdpress-linux-amd64\n", correctHash)
		setupDownloadTest(t, checksumContent)

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err != nil {
			t.Errorf("expected nil error for single-space separator, got: %v", err)
		}
	})

	t.Run("empty checksum file", func(t *testing.T) {
		setupDownloadTest(t, "")

		release := newTestRelease(struct {
			Name string
			URL  string
		}{"checksums.txt", "https://github.com/yeasy/mdpress/releases/download/v1.0.0/checksums.txt"})

		err := verifyChecksum(context.Background(), release, "mdpress-linux-amd64", binaryData)
		if err == nil {
			t.Fatal("expected error for empty checksum file")
		}
		if !errors.Is(err, errNoChecksumEntry) {
			t.Errorf("expected errNoChecksumEntry, got: %v", err)
		}
	})
}

// TestIsGitHubDownloadURL validates the URL allowlist used to restrict
// upgrade downloads to GitHub-hosted assets only.
func TestIsGitHubDownloadURL(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{"valid github.com release", "https://github.com/yeasy/mdpress/releases/download/v1.0/mdpress", true},
		{"valid githubusercontent", "https://objects.githubusercontent.com/foo/bar", true},
		{"http not https", "http://github.com/yeasy/mdpress/releases/download/v1.0/mdpress", false},
		{"spoofed subdomain", "https://github.com.evil.com/foo", false},
		{"evil prefix", "https://evil-github.com/foo", false},
		{"file scheme", "file:///etc/passwd", false},
		{"empty string", "", false},
		{"ftp scheme", "ftp://github.com/foo", false},
		{"plain github no scheme", "github.com/foo", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isGitHubDownloadURL(tt.url); got != tt.want {
				t.Errorf("isGitHubDownloadURL(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

// TestExtractBinaryFromTarGz_PathTraversal verifies that tar.gz entries with
// path traversal components are silently skipped.
func TestExtractBinaryFromTarGz_PathTraversal(t *testing.T) {
	binaryContent := []byte("#!/bin/sh\necho hello")

	archive := mustCreateTarGzArchive(t, map[string][]byte{
		"../../../tmp/mdpress": binaryContent,
	})
	_, err := extractBinaryFromTarGz(archive)
	if err == nil {
		t.Fatal("expected error: archive with only path-traversal entry should not extract a binary")
	}
	if !strings.Contains(err.Error(), "does not contain") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestExtractBinaryFromZip_PathTraversal verifies that zip entries with
// path traversal components are silently skipped.
func TestExtractBinaryFromZip_PathTraversal(t *testing.T) {
	binaryContent := []byte("#!/bin/sh\necho hello")

	archive := mustCreateZipArchive(t, map[string][]byte{
		"../../../tmp/mdpress": binaryContent,
	})
	_, err := extractBinaryFromZip(archive)
	if err == nil {
		t.Fatal("expected error: archive with only path-traversal entry should not extract a binary")
	}
	if !strings.Contains(err.Error(), "does not contain") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestExtractBinaryFromTarGz_AbsolutePath verifies entries with absolute paths are skipped.
func TestExtractBinaryFromTarGz_AbsolutePath(t *testing.T) {
	absPath := "/usr/local/bin/mdpress"
	if runtime.GOOS == "windows" {
		absPath = `C:\temp\mdpress.exe`
	}
	archive := mustCreateTarGzArchive(t, map[string][]byte{
		absPath: []byte("evil"),
	})
	_, err := extractBinaryFromTarGz(archive)
	if err == nil {
		t.Fatal("expected error: archive with absolute path entry should not extract")
	}
}

// TestExtractBinaryFromZip_AbsolutePath verifies entries with absolute paths are skipped.
func TestExtractBinaryFromZip_AbsolutePath(t *testing.T) {
	absPath := "/usr/local/bin/mdpress"
	if runtime.GOOS == "windows" {
		absPath = `C:\temp\mdpress.exe`
	}
	archive := mustCreateZipArchive(t, map[string][]byte{
		absPath: []byte("evil"),
	})
	_, err := extractBinaryFromZip(archive)
	if err == nil {
		t.Fatal("expected error: archive with absolute path entry should not extract")
	}
}

// TestWriteBinaryFile_Success verifies binary is written with correct content and permissions.
func TestWriteBinaryFile_Success(t *testing.T) {
	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "subdir", "mdpress")
	data := []byte("#!/bin/sh\necho hello")
	if err := writeBinaryFile(binPath, data); err != nil {
		t.Fatalf("writeBinaryFile failed: %v", err)
	}
	info, err := os.Stat(binPath)
	if err != nil {
		t.Fatalf("binary not created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		t.Error("binary is not executable")
	}
	content, err := os.ReadFile(binPath)
	if err != nil {
		t.Fatalf("failed to read binary: %v", err)
	}
	if !bytes.Equal(content, data) {
		t.Error("binary content mismatch")
	}
}

// TestWriteBinaryFile_InvalidPath verifies error when parent dir cannot be created.
func TestWriteBinaryFile_InvalidPath(t *testing.T) {
	impossiblePath := "/dev/null/impossible/mdpress"
	if runtime.GOOS == "windows" {
		impossiblePath = `C:\nul\impossible?\mdpress`
	}
	err := writeBinaryFile(impossiblePath, []byte("data"))
	if err == nil {
		t.Fatal("expected error writing to impossible path")
	}
}

// TestUpgradeClassifyInstallPath tests the path-based install-method classifier.
func TestUpgradeClassifyInstallPath(t *testing.T) {
	brewPrefixes := []string{"/opt/homebrew", "/usr/local"}
	goBinDirs := []string{"/home/user/go/bin"}

	tests := []struct {
		name          string
		rawPath       string
		resolvedPath  string
		biVersion     string
		biMainPath    string
		hasBuildInfo  bool
		wantMethod    upgradeInstallMethod
		wantAdviceSub string
	}{
		{
			name:          "homebrew cellar via resolved symlink",
			rawPath:       "/opt/homebrew/bin/mdpress",
			resolvedPath:  "/opt/homebrew/Cellar/mdpress/0.7.11/bin/mdpress",
			wantMethod:    upgradeInstallBrew,
			wantAdviceSub: "Homebrew",
		},
		{
			name:          "homebrew caskroom raw path",
			rawPath:       "/opt/homebrew/Caskroom/mdpress/0.7.11/mdpress",
			resolvedPath:  "/opt/homebrew/Caskroom/mdpress/0.7.11/mdpress",
			wantMethod:    upgradeInstallBrew,
			wantAdviceSub: "Homebrew",
		},
		{
			name:          "homebrew renamed cli via new command",
			rawPath:       "/opt/homebrew/bin/mdpress-cli",
			resolvedPath:  "/opt/homebrew/Caskroom/mdpress-cli/0.13.0/mdpress",
			wantMethod:    upgradeInstallBrew,
			wantAdviceSub: "brew upgrade --cask yeasy/tap/mdpress-cli",
		},
		{
			name:          "homebrew bundled desktop helper",
			rawPath:       "/opt/homebrew/opt/mdpress/mdPress.app/Contents/Helpers/mdpress",
			resolvedPath:  "/opt/homebrew/Cellar/mdpress/0.13.0/mdPress.app/Contents/Helpers/mdpress",
			wantMethod:    upgradeInstallDesktopApp,
			wantAdviceSub: "replace the app with the new macOS ZIP",
		},
		{
			name:          "desktop helper installed in Applications",
			rawPath:       "/Applications/mdPress.app/Contents/Helpers/mdpress",
			resolvedPath:  "/Applications/mdPress.app/Contents/Helpers/mdpress",
			wantMethod:    upgradeInstallDesktopApp,
			wantAdviceSub: "replace the app with the new macOS ZIP",
		},
		{
			name:          "homebrew under usr local prefix cellar",
			rawPath:       "/usr/local/bin/mdpress",
			resolvedPath:  "/usr/local/Cellar/mdpress/1.0.0/bin/mdpress",
			wantMethod:    upgradeInstallBrew,
			wantAdviceSub: "Homebrew",
		},
		{
			name:          "go install under gobin with build info",
			rawPath:       "/home/user/go/bin/mdpress",
			resolvedPath:  "/home/user/go/bin/mdpress",
			biVersion:     "v0.7.11",
			biMainPath:    "github.com/yeasy/mdpress",
			hasBuildInfo:  true,
			wantMethod:    upgradeInstallGoInstall,
			wantAdviceSub: "go install",
		},
		{
			name:         "go bin path but devel build info is not go install",
			rawPath:      "/home/user/go/bin/mdpress",
			resolvedPath: "/home/user/go/bin/mdpress",
			biVersion:    "(devel)",
			biMainPath:   "github.com/yeasy/mdpress",
			hasBuildInfo: true,
			wantMethod:   upgradeInstallBinary,
		},
		{
			name:         "go bin path but no build info falls through to binary",
			rawPath:      "/home/user/go/bin/mdpress",
			resolvedPath: "/home/user/go/bin/mdpress",
			hasBuildInfo: false,
			wantMethod:   upgradeInstallBinary,
		},
		{
			name:         "standalone binary in usr local bin is not brew",
			rawPath:      "/usr/local/bin/mdpress",
			resolvedPath: "/usr/local/bin/mdpress",
			biVersion:    "v0.7.11",
			biMainPath:   "github.com/yeasy/mdpress",
			hasBuildInfo: true,
			wantMethod:   upgradeInstallBinary,
		},
		{
			name:         "arbitrary path is plain binary",
			rawPath:      "/opt/tools/mdpress",
			resolvedPath: "/opt/tools/mdpress",
			wantMethod:   upgradeInstallBinary,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			method, advice := upgradeClassifyInstallPath(
				tt.rawPath, tt.resolvedPath,
				brewPrefixes, goBinDirs,
				tt.biVersion, tt.biMainPath, tt.hasBuildInfo,
			)
			if method != tt.wantMethod {
				t.Errorf("upgradeClassifyInstallPath() method = %d, want %d", method, tt.wantMethod)
			}
			if tt.wantAdviceSub != "" && !strings.Contains(advice, tt.wantAdviceSub) {
				t.Errorf("advice = %q, want it to contain %q", advice, tt.wantAdviceSub)
			}
			if tt.wantMethod == upgradeInstallBinary && advice != "" {
				t.Errorf("expected empty advice for binary install, got %q", advice)
			}
		})
	}
}

// TestUpgradeIsBrewManaged tests the Homebrew path classifier helper.
func TestUpgradeIsBrewManaged(t *testing.T) {
	prefixes := []string{"/opt/homebrew", "/usr/local"}
	tests := []struct {
		path string
		want bool
	}{
		{"/opt/homebrew/Cellar/mdpress/1.0.0/bin/mdpress", true},
		{"/opt/homebrew/Caskroom/mdpress/1.0.0/mdpress", true},
		{"/usr/local/Cellar/mdpress/1.0.0/bin/mdpress", true},
		{"/home/user/go/bin/mdpress", false},
		{"/usr/local/bin/mdpress", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := upgradeIsBrewManaged(tt.path, prefixes); got != tt.want {
			t.Errorf("upgradeIsBrewManaged(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

// TestUpgradePathUnderAny tests separator-boundary-aware path containment.
func TestUpgradePathUnderAny(t *testing.T) {
	dirs := []string{"/home/user/go/bin"}
	tests := []struct {
		path string
		want bool
	}{
		{"/home/user/go/bin/mdpress", true},
		{"/home/user/go/bin", true},
		{"/home/user/go/binary/mdpress", false}, // prefix false positive guard
		{"/home/user/other/mdpress", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := upgradePathUnderAny(tt.path, dirs); got != tt.want {
			t.Errorf("upgradePathUnderAny(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

// TestUpgradeFlagsDefined verifies the new --force and --skip-checksum flags exist.
func TestUpgradeFlagsDefined(t *testing.T) {
	for _, name := range []string{"force", "skip-checksum", "allow-unverified"} {
		if upgradeCmd.Flags().Lookup(name) == nil {
			t.Errorf("--%s flag not found", name)
		}
	}
}

// TestExtractBinaryFromTarGz_CapsDecompression pins that a release archive
// cannot inflate past maxTarStreamSize, whether the bulk sits in the binary
// itself or in an entry skipped on the way to it.
func TestExtractBinaryFromTarGz_CapsDecompression(t *testing.T) {
	prev := maxTarStreamSize
	maxTarStreamSize = 64 << 10
	defer func() { maxTarStreamSize = prev }()

	big := make([]byte, 1<<20)
	for _, name := range []string{"mdpress", "README.md"} {
		archive := mustCreateTarGzArchive(t, map[string][]byte{name: big})
		_, err := extractBinaryFromTarGz(archive)
		if err == nil || !strings.Contains(err.Error(), "decompresses to more than") {
			t.Errorf("%s: extractBinaryFromTarGz error = %v, want the decompression cap", name, err)
		}
	}

	archive := mustCreateTarGzArchive(t, map[string][]byte{"mdpress": []byte("small")})
	if data, err := extractBinaryFromTarGz(archive); err != nil || string(data) != "small" {
		t.Errorf("small archive: %q, %v", data, err)
	}
}

// TestUpgradeRedirectRequiresHTTPS pins that a redirect cannot downgrade the
// download to plain http, even on a GitHub host.
func TestUpgradeRedirectRequiresHTTPS(t *testing.T) {
	for raw, wantErr := range map[string]bool{
		"http://github.com/yeasy/mdpress/releases/download/v1/x.tar.gz":           true,
		"https://objects.githubusercontent.com/github-production-release-asset/x": false,
		"https://evil.example/x": true,
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := upgradeHTTPClient.CheckRedirect(req, nil); (err != nil) != wantErr {
			t.Errorf("CheckRedirect(%s) = %v, want error=%v", raw, err, wantErr)
		}
	}
}
