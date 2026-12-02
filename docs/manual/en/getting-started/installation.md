# Installation

**You can use the prebuilt command-line tool without installing Go.** Download the version for your computer, then open a terminal in the extracted folder to run it.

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
# Desktop app
brew install --formula yeasy/tap/mdpress
mdpress-desktop

# Command-line tool
brew install --cask yeasy/tap/mdpress-cli
mdpress-cli --version
```

The desktop app requires macOS 13 or later and the Xcode Command Line Tools. Homebrew verifies the release source archive, installs Go for the build, and compiles the app on your Mac. Run `mdpress-desktop` to open a window, or `open -R "$(brew --prefix yeasy/tap/mdpress)/mdPress.app"` to reveal the app in Finder. Both packages can be installed together. The CLI also provides the `mdpress` command for existing scripts.

If you installed the CLI under its previous Homebrew name, run `brew update` followed by `brew upgrade --cask yeasy/tap/mdpress-cli`.

### Update the desktop app

Choose **mdPress → Check for Updates…** to check for a new version at any time. By default, mdPress checks once a day while the app is open and shows an in-app notice when a new version is available. You can turn off **Automatically Check for Updates** under **mdPress → Settings… → General**.

Copy the Homebrew command from the update notice. Save your work, quit mdPress, and run the command in Terminal.

```sh
brew update && brew upgrade --formula yeasy/tap/mdpress
```

Reopen mdPress once Homebrew finishes.

## Read a book on macOS

**Open or create a manuscript.** Choose **Open…** (⌘O) to select a folder or a Markdown file. You can also use **Open With → mdPress** on a Markdown file in Finder or drag the folder onto the app. After saving edits elsewhere, choose **File → Reload Manuscript** (⌘R). **New Blank Manuscript…** (⌘N) creates a project with one chapter. **Create from Sample…** opens an editable copy of the example. Choose **Try Sample Book** to read the example first. An ordinary folder opens with a searchable file tree. Markdown, text and PDF open in mdPress. Other files can open in their default apps. mdPress builds the text index in the background. A book with a valid outline opens in its authored chapter order. Use **Reading** and **Project Files** in the toolbar to switch between the outline and the file tree. **File → Open Recent** switches projects. The app restores the last file or chapter and position when it launches. You can change this in **mdPress → Settings…**.

Open a Markdown file in **Project Files** for Live Preview, or choose **Open in Live Preview** above a chapter in **Reading**. Click text to edit in place. Markdown syntax appears at the caret and formatting returns when you move away. ⌘click a link or press ⌘Return with the caret on it to follow it. Use **Source** and **Live Preview** (⌘E) to switch how the same draft is shown. In the sample book, use **Create Editable Copy** first. Use **New Markdown File** above the file tree to start a draft. **Save** (⌘S) writes the current chapter and updates the search index. Switch between open chapter tabs to keep each draft and its caret. **File → Save All Chapters** writes every open draft. mdPress keeps local recovery copies for unfinished edits. If a file has changed on disk, compare the versions or save the draft as a new Markdown file.

Choose **Quick Open** (⌘P) and select **All**, **Files**, **Chapters**, or **Text** to narrow your search. Use the arrow keys to select a result, **Return** to open it, or **⌘Return** to open a Markdown file in source mode. Drag the divider next to the file tree to resize it. In a Markdown editor, ⌘F opens Find and Replace. Use ⌘G and ⇧⌘G for the next or previous match. To polish a passage, select it in the editor and choose **Polish Selection with AI**. Confirm the provider and selected text, then compare the two versions before applying the suggestion. You can undo the change in the editor.

Each Markdown, text, and PDF file remembers its own reading position. Select a Markdown or text search result to jump to the matching passage. CSV and TSV results show the table’s source text with the match selected. Use **Open in Default App** for a spreadsheet view or for large tables. Project search matches PDF file names. Open a PDF and press ⌘F to search its text. Use ⌘G and ⇧⌘G to move between matches. GitBook projects that declare a content root, introduction, and table of contents in `.gitbook.yaml` open in that order. Project notes support Obsidian links such as `[[folder/note#Heading|Label]]`.

Click the **bookmark icon** in the toolbar or press **⌘D** to save your current location. Open the right sidebar to see this book’s bookmarks, jump back to a passage, or remove a bookmark. mdPress saves bookmarks on this Mac. You can try bookmarks in the sample book for the current session. Select a passage to highlight it or add a note from **Edit** or the **Reading Notes** sidebar. The sidebar can open the passage, edit the note, and export your notes as Markdown. Reading notes are stored on this Mac.

Choose **Graph** (⌥⌘G) in the toolbar. **Knowledge** shows concepts and supporting passages. **File Links** shows authored Markdown links between files. mdPress builds the graph locally. Hover over a node to highlight its connections. Select it to inspect links and passages, or use **Near Selection** to focus the canvas. Drag the background to pan, drag a node to explore its connections, or scroll to zoom. Select a source to open its file or section.

Choose **AI Relationships** to preview the exact passages that will be sent to the selected provider and model. Extracted relationships appear with quoted evidence that you can open at its source. The AI layer stays available while the graph is open for the current project and clears when you rebuild the graph.

Choose **File → Publish Check** to find broken references, missing assets, and outline issues in the saved project. **Organize Project** can preview adding an unlisted chapter to the outline. Review the change before applying it. From a Markdown file’s context menu, choose **Move or Rename**. Review the affected links and outline, then apply the move. **Organize Project** can undo the most recent move in the current project session. Review wiki and generated references separately.

To save a copy, choose **File → Export…** (⇧⌘E). Choose the whole book or the current manuscript in the export panel. The panel checks the selected material, flags files outside the outline for whole-book exports, and links to source problems. Fix the problems or explicitly save a draft export. mdPress remembers the last successful scope, formats, and location for each project. For assets shared above a chapter’s directory, open the folder containing both, then select the chapter. Choose a single web page for offline sharing, PDF for print, EPUB for e-readers, or a multi-page website for hosting. For a multi-page website, choose where to create the folder and use **Preview Website** to open its `index.html`. When exporting multiple formats, review each file path and the website entry page before confirming. Use **Change Location** to pick another folder. The export check shows whether Chrome or Chromium is available for PDF. In **mdPress → Settings…**, choose an interface language, a system, light, or dark appearance, an accent color, a reading zoom level, and a default export format. Reopen mdPress to apply a language change.

In **Settings → AI**, choose OpenAI, Anthropic, Google Gemini, or a custom OpenAI-compatible API and set the model ID. For a local Ollama server, use `http://localhost:11434/v1` and enter an installed model ID. Save an API key to macOS Keychain if the provider needs it. **Test Connection** checks the model list without sending manuscript text.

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
command to run instead, such as `brew upgrade --cask yeasy/tap/mdpress-cli`.
