# Installation

**You can use mdPress without installing Go.** Download the version for your computer, then open a terminal in the extracted folder to run it.

## Download and build your first book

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

```bash
brew tap yeasy/tap
brew install --cask mdpress
```

The current mdPress cask installs the command-line tool. Its install hook handles the downloaded binary’s quarantine attribute, so users do not have to sign it themselves. The publisher signs and notarizes a desktop app for public distribution. [View the cask definition](https://github.com/yeasy/homebrew-tap/blob/master/Casks/mdpress.rb)

## macOS desktop preview

The desktop preview requires macOS 13 or later. If a maintainer sends you `mdPress-macOS-preview.zip`, save it to **Downloads** and run `shasum -a 256 "$HOME/Downloads/mdPress-macOS-preview.zip"` in Terminal and compare the result with the maintainer’s SHA-256. If they match, extract the ZIP and double-click `mdPress.app`.

Choose **Try Sample Book**, then **Export**, and pick where to save the result.

### Handle download quarantine

After trying to open a trusted preview on your own Mac, open **System Settings → Privacy & Security** and choose **Open Anyway** if it appears. If the checksum differs or macOS reports that the file is damaged, get a fresh copy from the maintainer. [Apple’s first-open guidance](https://support.apple.com/en-us/102445)

Once you have verified the preview’s source and integrity, you can also use Terminal to remove quarantine from this app alone. This example assumes you extracted the app into **Downloads**:

```bash
xattr -dr com.apple.quarantine "$HOME/Downloads/mdPress.app"
open "$HOME/Downloads/mdPress.app"
```

For another location, type `xattr -dr com.apple.quarantine` followed by a space, drag `mdPress.app` from Finder into Terminal, press Return, and double-click the app. This changes the local copy. A browser can add the quarantine attribute when someone downloads the app on another Mac. [Apple’s explanation of download quarantine](https://developer.apple.com/forums/thread/813858)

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

If you have Go 1.26 or newer, install from source with this command.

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
command to run instead, such as `brew upgrade --cask mdpress`.
