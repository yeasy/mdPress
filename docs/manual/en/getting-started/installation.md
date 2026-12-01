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

The desktop preview requires macOS 13 or later. Get the preview from a project maintainer you trust.

1. **Open the app.** Double-click the ZIP in Finder to extract it, then find and double-click `mdPress.app`. If you see a `mdPress Preview` folder, it contains the app and the offline guide, `打开 mdPress.html`.
2. **Confirm the first launch if prompted.** If macOS blocks the app, verify the preview’s source and integrity, then go to **System Settings → Privacy & Security**. Choose **Open Anyway** if it appears and confirm that you want to open the app. [Apple’s first-open guidance](https://support.apple.com/en-us/102445)
3. **Open or create a manuscript.** Choose **Open…** (⌘O) to select a folder or a Markdown file. **Create Manuscript…** saves the sample in a new folder you name and opens its editable first chapter in your default Markdown app. If the file cannot open, mdPress shows it in Finder. Choose **Try Sample Book** to read the example first. An ordinary folder opens with a searchable file tree. Markdown, text and PDF open in mdPress. Other files can open in their default apps. mdPress builds the text index in the background. A book with a valid outline opens in its authored chapter order. Use **Project Files** to browse the same folder, or **Read as a Book** to return to its outline. **File → Open Recent** switches projects. The app restores the last file or chapter and position when it launches. You can change this in **mdPress → Settings…**.

Each Markdown, text, and PDF file remembers its own reading position. Select a Markdown or text search result to jump to the matching passage. CSV and TSV searches find text inside tables and show a matching passage. Open the table in its default app to continue. PDF search matches file names. GitBook projects that declare a content root, introduction, and table of contents in `.gitbook.yaml` open in that order. Project notes support Obsidian links such as `[[folder/note#Heading|Label]]`.

Click the **bookmark icon** in the toolbar or press **⌘D** to save your current location. Open the right sidebar to see this book’s bookmarks, jump back to a passage, or remove a bookmark. mdPress saves bookmarks on this Mac. You can try bookmarks in the sample book for the current session.

Open **View → Knowledge Map…** to explore concepts and where they occur together in the book. mdPress builds the map locally in the background after opening the manuscript. Select a source to open its chapter or section. The back arrow returns you to your previous reading location.

To save a copy, choose **File → Export…** (⇧⌘E). In the project file browser, select a Markdown file and choose **Export This File…** to include only its text and referenced assets. For assets shared above a chapter’s directory, open the folder containing both, then select the chapter. Choose a single web page for offline sharing, PDF for print, EPUB for e-readers, or a multi-page website for hosting. For a multi-page website, choose where to create the folder and use **Preview Website** to open its `index.html`. PDF export uses Chrome or Chromium. In **mdPress → Settings…**, choose an interface language, a system, light, or dark appearance, an accent color, a reading zoom level, and a default export format. Reopen mdPress to apply a language change.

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
