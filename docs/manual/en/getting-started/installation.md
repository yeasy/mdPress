# Installation

[Mac app](#macos-desktop-app) · [Command line for Windows, macOS, and Linux](#command-line-tool) · [Homebrew](#homebrew-macos)

## macOS desktop app

mdPress needs macOS 13 or later. Paste this line into Terminal and press Return.

```sh
curl -fsSL https://github.com/yeasy/mdPress/releases/latest/download/install.sh | sh
```

It downloads the latest version for your Mac’s chip, checks it against the published checksum, puts **mdPress** in **Applications**, and opens it. Run it again to update. Quit mdPress first.

To install by hand, open the [disk image](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-macOS.dmg) and drag **mdPress** to **Applications**. It works on both kinds of Mac. The [latest release](https://github.com/yeasy/mdPress/releases/latest) also has ZIPs of half the size: `mdPress-macOS-<version>-arm64.zip` for an Apple chip and `mdPress-macOS-<version>-x86_64.zip` for an Intel chip.

The Mac app has an ad hoc signature and is distributed without Apple notarization. Installed with the command above or with Homebrew, it opens without a warning. If you downloaded it yourself and macOS cannot verify the developer when you first open the app, check the source and integrity of your download. If you trust it, go to **System Settings → Privacy & Security → Open Anyway** and confirm. The release includes signed SHA-256 checksums and [GitHub build provenance](https://github.com/yeasy/mdPress/attestations). [Apple’s first-open guidance](https://support.apple.com/en-us/102445)

### Read a book on macOS

Choose **File → Create from Sample…**, pick a location, and click **Create**. Edit a sentence and press ⌘S to save. Choose **File → Export…**, select **Whole Book**, check only **Single Web Page**, and choose a save location. Open the resulting HTML file in a browser. [Mac guide](../guide/desktop.md)

## Command-line tool

**You can use the prebuilt command-line tool without installing Go.** Download the version for your computer, then open a terminal in the extracted folder to run it.

On Linux, one line installs or updates the `mdpress` command in `~/.local/bin`.

```sh
curl -fsSL https://github.com/yeasy/mdPress/releases/latest/download/install.sh | sh
```

The steps below install it by hand.

### Download and build your first book

Open the [latest release](https://github.com/yeasy/mdpress/releases/latest). Under **Assets**, pick the file that ends with the name for your computer.

| Computer | File ending |
| --- | --- |
| Mac with an Apple chip | `darwin_arm64.tar.gz` |
| Mac with an Intel chip | `darwin_amd64.tar.gz` |
| Windows with an x64 processor | `windows_amd64.zip` |
| Windows with an ARM64 processor | `windows_arm64.zip` |
| Linux on x86-64 | `linux_amd64.tar.gz` |
| Linux on ARM64 | `linux_arm64.tar.gz` |

If you're unsure which to download, check **About This Mac** on macOS or **Settings → System → About → System type** on Windows.

### Windows

Right-click the ZIP file and select **Extract All**. Open the folder containing `mdpress.exe` in File Explorer. Type `powershell` in the address bar and press Enter. In the PowerShell window, run these commands to check the version and create a sample book.

```powershell
.\mdpress.exe --version
.\mdpress.exe quickstart my-book
.\mdpress.exe build .\my-book --format html
```

### macOS and Linux

Extract the archive and open a terminal in the folder containing `mdpress`. On macOS, you can open Terminal, type `cd ` with a trailing space, drag the folder from Finder into Terminal, then press Enter.

```bash
./mdpress --version
./mdpress quickstart my-book
./mdpress build ./my-book --format html
```

#### macOS first-open messages

- If macOS asks you to confirm an internet download, check that you downloaded it from the [official mdPress release page](https://github.com/yeasy/mdpress/releases/latest), then choose **Open**.
- If macOS cannot verify the developer, cannot check the app for malware, or reports that the file is damaged, download a fresh copy from the official release page. If the warning persists, contact the maintainers. Existing Homebrew users can also install the command-line version below.

See [Apple’s guide to opening apps safely](https://support.apple.com/en-us/102445) for the meaning of each message.

### Open your book

Open `my-book/my-book.html` in a browser. You can edit the Markdown files in `my-book`, run the build command again, and refresh the browser. To export EPUB, replace `--format html` with `--format epub`. For PDF, install [Chrome](https://www.google.com/chrome/) or Chromium first, then use `--format pdf`.

## Homebrew (macOS)

Install the desktop app, the command-line tool, or both. [Homebrew system requirements](https://docs.brew.sh/Installation#macos-requirements)

**Native Mac app**

```sh
brew install --cask yeasy/tap/mdpress-desktop
```

Homebrew 7 or later verifies and installs the desktop ZIP for your Mac’s chip. Open **mdPress** from **Applications** in Finder, or run `mdpress-desktop` in Terminal. If you already installed a copy from a ZIP, move that copy out of Applications before installing with Homebrew.

**Command-line tool**

```sh
brew install --cask yeasy/tap/mdpress-cli
mdpress-cli --version
```

The CLI also provides the `mdpress` command for existing scripts.

If you installed the CLI under its previous Homebrew name, run `brew update` followed by `brew upgrade --cask yeasy/tap/mdpress-cli`.

## Update the desktop app

Choose **mdPress → Check for Updates…** to check for a new version at any time. By default, mdPress checks once a day while the app is open and shows an in-app notice when a new version is available. You can turn off **Automatically Check for Updates** under **mdPress → Settings… → General**.

If you installed from the ZIP, click **Update and Restart** too. mdPress downloads the new release for your Mac’s chip from GitHub, checks it against the SHA-256 published in both the release and the Homebrew tap, puts it in place of the running app, and reopens. You don’t need Homebrew, and macOS doesn’t ask you to approve the new version. If mdPress can’t replace itself, for example because your account can’t write to the folder it is in, or because you opened it straight from **Downloads**, the notice offers **Download…** instead, which opens the release page: quit mdPress and replace the app in **Applications** with the new one.

If you installed with Homebrew, click **Update and Restart** when you see a new version. Homebrew installs the update in the background. mdPress then checks for unsaved changes and opens the new version automatically. If you cancel quitting, you can click **Restart** later.

You can also quit mdPress and update from Terminal.

```sh
brew update && brew upgrade --cask yeasy/tap/mdpress-desktop
```

Reopen mdPress once Homebrew finishes.

If your old desktop installation used the `mdpress` Formula, quit mdPress and run these commands once. They also work when the old Cask is already installed.

```sh
brew update
brew unlink --formula mdpress
brew install --cask yeasy/tap/mdpress-desktop
```

Once the new app opens, you can remove the old desktop Formula with `brew uninstall --formula mdpress`. If you installed from a ZIP, quit mdPress and replace it in Applications with the app from the new ZIP. Your projects and settings stay in place.

## mdPress Desktop preview

This experimental app runs on Windows, macOS, and Linux. On Mac, we recommend the [native Mac app](#macos-desktop-app) for everyday writing.

1. Download the installer for your computer. The links always give the latest release.
2. Install it as the table shows, then launch **mdPress Desktop**.
3. Choose **Open a sample**, change a sentence and save. [Write your first note](../guide/cross-platform-desktop.md)

| System | Download | Installation |
| --- | --- | --- |
| Windows x64 | [`mdPress-Preview-Windows.exe`](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-Preview-Windows.exe) | Double-click to install for your user account |
| Debian or Ubuntu x64 | [`mdPress-Preview-Linux.deb`](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-Preview-Linux.deb) | Open with the system package installer |
| Other Linux x64 | [`mdPress-Preview-Linux.AppImage`](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-Preview-Linux.AppImage) | Allow execution in file properties, then double-click |

Checksums are in `checksums.txt` on the release page. Builds for Mac are only on the [Actions page](https://github.com/yeasy/mdPress/actions/workflows/desktop.yml?query=branch%3Amain+is%3Asuccess), which needs a GitHub account.

The Windows installer is unsigned. If Windows says it protected your PC, choose **More info → Run anyway** once you have checked where the file came from. The Mac preview has an ad hoc signature and is not notarized. Your system may warn or block launch. Check the source and checksum and follow your device's security policy. If AppImage reports missing FUSE support on Debian or Ubuntu, use the DEB package above.

## macOS desktop preview

The desktop preview requires macOS 13 or later. Get the preview from a project maintainer you trust.

1. **Open the app.** Double-click the ZIP in Finder to extract it, then find and double-click `mdPress.app`. If you see a `mdPress Preview` folder, it contains the app and the offline guide, `打开 mdPress.html`.
2. **Confirm the first launch if prompted.** If macOS blocks the app, verify the preview’s source and integrity, then go to **System Settings → Privacy & Security**. Choose **Open Anyway** if it appears and confirm that you want to open the app. [Apple’s first-open guidance](https://support.apple.com/en-us/102445)

### Verify the download

To check the SHA-256, type `shasum -a 256` followed by a space in Terminal, drag the ZIP into the window, and press Return. Compare the result with the checksum supplied by the maintainer. If they differ or macOS reports that the app is damaged, get a fresh copy from the maintainer.

### Terminal fallback for download quarantine

If **Open Anyway** is unavailable, use this fallback only after confirming the source, checksum, and that download quarantine is blocking the app. Type `xattr -dr com.apple.quarantine` followed by a space in Terminal. Drag `mdPress.app` from Finder into the window, press Return, then double-click the app in Finder. This applies only to the copy you dragged in. [Apple’s explanation of download quarantine](https://developer.apple.com/forums/thread/813858)

## Docker

```bash
# Minimal image (~15 MB) — no Chromium, so pick a format that does not need it
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/book" \
  ghcr.io/yeasy/mdpress build --format site

# Full image (~300 MB) — bundles Chromium, so PDF works
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/book" \
  ghcr.io/yeasy/mdpress:full build --format pdf
```

`build` defaults to PDF, which the minimal image cannot produce. Use `site`, `html`, or `epub` there, or switch to the `:full` tag.

Both images run as an in-image `mdpress` user whose UID does not exist on your host, so without `--user` the container either cannot write into the mounted directory at all or leaves the generated files owned by an unrelated UID. `--user "$(id -u):$(id -g)"` makes the outputs yours. On Docker Desktop for macOS and Windows the mapping is handled for you and `--user` can be omitted.

## Install or build with Go (for developers)

If you have Go 1.26.0 or newer, install from source with this command.

```bash
go install github.com/yeasy/mdpress@latest
mdpress --version
```

`go install` places the binary in `$GOPATH/bin` unless `GOBIN` is set. If `mdpress` is not found, add that directory to your `PATH`.

### Build from a local checkout

```bash
git clone https://github.com/yeasy/mdpress.git
cd mdpress
go build -o mdpress .
./mdpress --version
```

## Environment Variables

- `GITHUB_TOKEN` for private GitHub sources and rate limits.
- `MDPRESS_CHROME_PATH` to point at a specific Chrome or Chromium binary.
- `MDPRESS_CACHE_DIR` to move the cache.
- `MDPRESS_DISABLE_CACHE` to disable caching.

## Check The Install

```bash
mdpress --help
mdpress doctor
```

## Upgrade

Update an existing install to the latest release in place:

```bash
mdpress upgrade
```

Installs owned by a package manager (Homebrew, `go install`, the `.deb`/`.rpm`/`.apk`
packages) or the container image are left to their owner: `mdpress upgrade` prints the
command to run instead, such as `brew upgrade --cask yeasy/tap/mdpress-cli`.
