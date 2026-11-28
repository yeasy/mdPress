package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeCosign stands in for a cosign binary on PATH and records each call.
type fakeCosign struct {
	calls [][]string
	files map[string]string // staged file contents seen at call time, by base name
	fail  bool
}

func installFakeCosign(t *testing.T) *fakeCosign {
	t.Helper()
	fc := &fakeCosign{}
	origLook, origRun := upgradeLookPath, upgradeRunCosign
	t.Cleanup(func() { upgradeLookPath, upgradeRunCosign = origLook, origRun })
	upgradeLookPath = func(name string) (string, error) { return "/fake/bin/" + name, nil }
	upgradeRunCosign = func(_ context.Context, cosign string, args []string) ([]byte, error) {
		if cosign != "/fake/bin/cosign" {
			t.Errorf("ran %q, want the cosign found on PATH", cosign)
		}
		fc.calls = append(fc.calls, args)
		fc.files = map[string]string{}
		for _, a := range args {
			if data, err := os.ReadFile(a); err == nil {
				fc.files[filepath.Base(a)] = string(data)
			}
		}
		if fc.fail {
			return []byte("Error: none of the expected identities matched what was in the certificate"), errors.New("exit status 1")
		}
		return []byte("Verified OK"), nil
	}
	return fc
}

func (f *upgradeFixture) addSignature() {
	f.assets["checksums.txt.sig"] = []byte("MEUCIQ-signature")
	f.assets["checksums.txt.pem"] = []byte("LS0tLS1CRUdJTi-certificate")
}

func upgradeFixtureExe(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "mdpress")
	writeCacheFixtureFile(t, exe, "old mdpress")
	upgradeExecutable = func() (string, error) { return exe, nil }
	return exe
}

// TestUpgradeVerifiesChecksumsSignatureWithCosign: checksums.txt was the only
// trust anchor, and anyone able to replace a release asset could replace it
// too. With cosign installed, its keyless signature must be checked against
// the release workflow's identity before the checksums are believed.
func TestUpgradeVerifiesChecksumsSignatureWithCosign(t *testing.T) {
	f := newUpgradeFixture(t)
	f.addSignature()
	exe := upgradeFixtureExe(t)
	fc := installFakeCosign(t)

	if err := f.install(t); err != nil {
		t.Fatalf("install: %v", err)
	}
	if len(fc.calls) != 1 {
		t.Fatalf("cosign should run once, ran %d times", len(fc.calls))
	}
	args := fc.calls[0]
	if args[0] != "verify-blob" {
		t.Errorf("expected cosign verify-blob, got %v", args)
	}
	wantPairs := map[string]string{
		"--certificate-identity":    "https://github.com/yeasy/mdpress/.github/workflows/release.yml@refs/tags/" + upgradeFixtureTag,
		"--certificate-oidc-issuer": "https://token.actions.githubusercontent.com",
	}
	for flag, want := range wantPairs {
		i := slices.Index(args, flag)
		if i < 0 || i+1 >= len(args) || args[i+1] != want {
			t.Errorf("cosign %s should be %q, args %v", flag, want, args)
		}
	}
	if fc.files["checksums.txt"] != string(f.assets["checksums.txt"]) ||
		fc.files["checksums.txt.sig"] != string(f.assets["checksums.txt.sig"]) ||
		fc.files["checksums.txt.pem"] != string(f.assets["checksums.txt.pem"]) {
		t.Errorf("cosign should see the downloaded checksums, signature and certificate, saw %v", fc.files)
	}
	if got := readFileString(t, exe); got != string(f.payload) {
		t.Errorf("a verified release should be installed, got %q", got)
	}
}

// TestUpgradeRefusesBadChecksumsSignature: a checksums.txt whose signature
// does not verify must not be trusted, even though the binary matches it.
func TestUpgradeRefusesBadChecksumsSignature(t *testing.T) {
	f := newUpgradeFixture(t)
	f.addSignature()
	exe := upgradeFixtureExe(t)
	fc := installFakeCosign(t)
	fc.fail = true

	err := f.install(t)
	if err == nil {
		t.Fatal("an unverifiable checksums.txt must stop the upgrade")
	}
	if !strings.Contains(err.Error(), "signature") || !strings.Contains(err.Error(), "none of the expected identities") {
		t.Errorf("the error should explain the signature failure with cosign's output, got: %v", err)
	}
	if got := readFileString(t, exe); got != "old mdpress" {
		t.Errorf("the binary must not be replaced, got %q", got)
	}
}

// TestUpgradeRefusesMissingSignatureWhenCosignAvailable: deleting the .sig is
// as easy as replacing checksums.txt, so with cosign available a release
// without one is refused rather than silently downgraded.
func TestUpgradeRefusesMissingSignatureWhenCosignAvailable(t *testing.T) {
	f := newUpgradeFixture(t)
	exe := upgradeFixtureExe(t)
	fc := installFakeCosign(t)

	err := f.install(t)
	if err == nil || !strings.Contains(err.Error(), "publishes no signature") {
		t.Fatalf("a release without a checksums signature should be refused, got: %v", err)
	}
	if len(fc.calls) != 0 {
		t.Errorf("cosign has nothing to verify, yet ran %d times", len(fc.calls))
	}
	if got := readFileString(t, exe); got != "old mdpress" {
		t.Errorf("the binary must not be replaced, got %q", got)
	}
}

// TestUpgradeWithoutCosignExplainsManualVerification: without cosign the
// checksum check still gates the install, and the user is told exactly how to
// verify the signature by hand.
func TestUpgradeWithoutCosignExplainsManualVerification(t *testing.T) {
	f := newUpgradeFixture(t) // no cosign on PATH
	f.addSignature()
	exe := upgradeFixtureExe(t)

	var installErr error
	out, _ := captureThemesStdout(t, func() error {
		installErr = installNewVersion(context.Background(), f.buildRelease(), "9.9.9")
		return nil
	})
	if installErr != nil {
		t.Fatalf("install: %v", installErr)
	}
	for _, want := range []string{
		"cosign not found",
		"cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig",
		"--certificate-identity https://github.com/yeasy/mdpress/.github/workflows/release.yml@refs/tags/v9.9.9",
		"--certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output should contain %q, got:\n%s", want, out)
		}
	}
	if got := readFileString(t, exe); got != string(f.payload) {
		t.Errorf("binary not replaced, got %q", got)
	}
}

func TestVerifyChecksumsSignatureRejectsOddTag(t *testing.T) {
	installFakeCosign(t)
	release := &gitHubRelease{TagName: "v1.0.0 --insecure-ignore-tlog"}
	if _, err := verifyChecksumsSignature(context.Background(), release, "checksums.txt", nil); err == nil {
		t.Error("a tag that is not a version must not be spliced into the identity")
	}
}
