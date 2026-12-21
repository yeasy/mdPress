# <img src="docs/assets/logo.png" alt="" width="40" /> mdPress

[简体中文](README_zh.md)

**Start with a note. Publish a book.**

mdPress is an open-source Markdown editor and publishing toolkit for **Windows, macOS, and Linux**.

Find a passage across a folder of notes and papers. Turn PDFs, web pages, and EPUBs into chapters, then write in the same window. Publish one manuscript as a searchable website, a single HTML file, a PDF, or an EPUB.

**[Download the desktop preview](https://github.com/yeasy/mdPress/actions/workflows/desktop.yml?query=branch%3Amain+is%3Asuccess)** · [Installation](docs/manual/en/getting-started/installation.md) · [Command line](#command-line-and-browser) · [Download the sample book](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip) · [User manual](docs/manual/en/SUMMARY.md)

![Editing The garden notebook in mdPress Desktop with an outline on the left and a live Markdown preview on the right](docs/assets/screenshots/desktop-en.png)

<a name="get-started-in-60-seconds"></a><a name="installation"></a>

## Write your first sentence

[Open the desktop downloads](https://github.com/yeasy/mdPress/actions/workflows/desktop.yml?query=branch%3Amain+is%3Asuccess), sign in to GitHub, open the latest successful build and choose your installer under **Artifacts**. The editor, publishing engine and PDF renderer are included.

| System | Installation |
| --- | --- |
| Windows x64 | Double-click the `.exe` installer |
| macOS | Pick `mac-arm64.dmg` for Apple silicon or `mac-x64.dmg` for Intel. Open it and drag **mdPress Desktop** to **Applications** |
| Linux x64 | Install the `.deb` on Debian or Ubuntu, or make the `.AppImage` executable and open it |

Previews are available for 30 days. The Mac build is not notarized and the Windows installer is unsigned. Your system may warn or block first launch. [Installation help](docs/manual/en/getting-started/installation.md)

Open **mdPress Desktop** and choose **Open a sample**. Edit a sentence, press Ctrl+S (⌘S on Mac) to save, then choose **Export → HTML**. Send that one file to a friend.

Already have material? Choose **Import documents** to turn a PDF into an editable draft or **Search a folder** to find a passage in your notes. [Desktop guide](docs/manual/en/guide/cross-platform-desktop.md)

<a name="try-the-command-line-tool"></a>

## Command line and browser

You can also edit a sample book in your browser. [See the editor](docs/assets/screenshots/writing.png) · [Windows](#windows) · [macOS](#macos) · [Linux](#linux)

### Windows

Under **Assets** on the [latest release](https://github.com/yeasy/mdPress/releases/latest), download the file ending in `windows_amd64.zip` (`windows_arm64.zip` for ARM). Right-click it and choose **Extract All**. Open the folder containing `mdpress.exe`, type `powershell` in the address bar, press Enter, and paste these two lines.

```powershell
.\mdpress.exe quickstart my-book
.\mdpress.exe serve --edit --open my-book
```

<a name="homebrew-macos"></a><a name="use-the-mac-app"></a>

### macOS

On macOS 13 or later, you can use the separate native Mac app. Download the ZIP starting with `mdPress-macOS-` from the [latest release](https://github.com/yeasy/mdPress/releases/latest). Unzip it, drag **mdPress** to **Applications**, and open it. Choose **File → Create from Sample…**, pick a location, and click **Create**. [System requirements and first launch](docs/manual/en/getting-started/installation.md#macos-desktop-app)

To write in your browser, install the CLI with Homebrew and open the sample.

```sh
brew install --cask yeasy/tap/mdpress-cli
mdpress quickstart my-book
mdpress serve --edit --open my-book
```

### Linux

Under **Assets** on the [latest release](https://github.com/yeasy/mdPress/releases/latest), download the file ending in `linux_amd64.tar.gz` (`linux_arm64.tar.gz` for ARM64). Extract it and open a terminal in the folder containing `mdpress`.

```sh
./mdpress quickstart my-book
./mdpress serve --edit --open my-book
```

### Change a line and share the book

In the browser, click a sentence in the preface and rewrite it. Pause briefly and mdPress saves your changes to `my-book/preface.md`. If the browser didn't open, follow the URL printed in your terminal.

Press Ctrl+C in the terminal to stop the preview. Run the command for your system, then open **`my-book/my-book.html`**. That one file is the whole book, ready to share.

| System | Export command |
| --- | --- |
| Windows PowerShell | `.\mdpress.exe build my-book --format html` |
| macOS with Homebrew | `mdpress build my-book --format html` |
| Linux | `./mdpress build my-book --format html` |

In the native Mac app, edit a line in the sample and choose **File → Export… → Single Web Page**. [More ways to install](docs/manual/en/getting-started/installation.md) · [Start with a blank page](docs/manual/en/getting-started/quickstart.md)

<a name="existing-projects"></a>

## Write with your own material

**Already have Markdown?** Replace `my-book` in the preview command with your manuscript folder. If you have a GitBook `SUMMARY.md` or MkDocs navigation, mdPress can follow your existing chapter order. [Migration guide](docs/MIGRATION_FROM_GITBOOK.md)

**Have a collection of articles?** [`mdpress import`](docs/manual/en/reference/cli-commands.md#import) turns web pages, HTML files, and EPUBs into editable Markdown. Here’s how to turn two saved pages into a two-chapter ebook. If running from the extracted folder, use `.\mdpress.exe` or `./mdpress` as above.

```sh
mdpress import spring.html summer.html -o seasons
mdpress build seasons --format epub
```

### Start with a PDF

> **Using the command line?** CLI PDF import and folder indexing are on `main` and aren't in v0.28.0. With Go 1.26 or later, run `go install github.com/yeasy/mdpress@main` and make sure Go’s `bin` directory is on your PATH.

Replace `report.pdf` with your file. The first command creates a Markdown draft organized by page. The second opens it in your browser for editing. Your PDF stays untouched.

```sh
mdpress import report.pdf -o draft
mdpress serve --edit --open draft
```

Text PDFs work out of the box. For scans, install Tesseract and the language data you need. Check images, tables, and formulas against the original. [PDF import guide](docs/commands/import.md)

<a name="folder-knowledge-base"></a><a name="turn-any-folder-into-a-knowledge-base"></a>

### Find the passage you remember

Remember a phrase but forget which paper it came from? In mdPress Desktop, choose **Search a folder**, select your papers and type a few words you remember.

With the [development build](#start-with-a-pdf), open a terminal in your research folder and run one command.

```sh
mdpress kb index --open
```

Type a few words in your browser to search PDFs, Markdown, plain text, DOCX, EPUB, HTML, and RTF together. Results include the file name and, when available, the PDF page or section heading. Search runs locally without an account or AI. Run the command again when your files change.

Prefer the terminal? Run `mdpress kb search . "keywords"` or use [`kb ask`](docs/commands/kb.md) with a local Ollama model to get answers with quotes you can check. The native Mac app also organizes sources into cards, concept pages, and a knowledge graph. [Knowledge base guide](docs/manual/en/guide/knowledge-base.md)

<a name="showcase"></a><a name="what-you-get"></a>

## One manuscript, four ways to read it

We built the [user manual](docs/manual/en/SUMMARY.md) with mdPress. **[Download all four editions](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip)** and open `manual/en/` after extracting the ZIP. No installation needed.

| To… | Open |
| --- | --- |
| Browse chapters and search the book | `index.html` (keep the folder together) |
| Send the whole book as one attachment | `mdPress-User-Manual.html` |
| Check page breaks or print a copy | `mdPress-User-Manual.pdf` |
| Read on an e-reader at your preferred font size | `mdPress-User-Manual.epub` |

Replace `--format html` with `--format all` in the sample export command to build all four formats. The CLI uses Chrome or Chromium for PDF by default. mdPress Desktop includes Chromium. The native Mac app can also use WebKit.

[Preview the website](docs/assets/screenshots/site-preview.png) · [Formats and reading tools](docs/manual/en/guide/output-formats.md)

## How mdPress fits alongside other tools

| Tool | A good fit for | Try mdPress when you want to… |
| --- | --- | --- |
| [Typora](https://typora.io/) | Writing with a live preview | Bring chapters together and check links and terminology across a book |
| [Obsidian](https://obsidian.md/) | Connecting notes with links and graphs | Search PDFs alongside notes and turn passages into drafts with source links |
| [Pandoc](https://pandoc.org/) | Converting between many document formats | Combine web pages and EPUBs into an editable Markdown manuscript |
| [mdBook](https://rust-lang.github.io/mdBook/) | Building searchable documentation sites | Also ship a single HTML file, a PDF, and an EPUB from the same chapters |
| [Quarto](https://quarto.org/docs/books/) | Publishing research with code and data | Open a folder of Markdown and edit chapters right in the preview |
| [Zettlr](https://www.zettlr.com/) | Academic writing, citations, and journal submissions | Go from searching and annotating local sources to sharing a site or ebook |

## Learn More

| Task | Guide |
| --- | --- |
| Annotate passages, check terminology, or read side by side | [Native Mac guide](docs/manual/en/guide/desktop.md) · [FAQ](docs/manual/en/troubleshooting/faq.md) |
| <a name="built-in-themes"></a>Choose a chapter order, theme, or page layout | [Configure a book](docs/manual/en/getting-started/configuration.md) · [Built-in themes](docs/manual/en/themes/builtin-themes.md) |
| Publish editions in multiple languages | [Multi-language books](docs/manual/en/guide/multi-language.md) |
| Build from a GitHub repository or automate publishing | [Build command](docs/commands/build.md) · [CI/CD](docs/manual/en/best-practices/ci-cd.md) |
| <a name="docker"></a><a name="build-from-source"></a>Install with Docker or Go | [Docker](docs/manual/en/getting-started/installation.md#docker) · [Build from source](docs/manual/en/getting-started/installation.md#build-from-a-local-checkout) |
| Fix a missing image, broken chapter link, or failed PDF build | [Troubleshooting](docs/manual/en/troubleshooting/common-issues.md) |
| <a name="requirements"></a><a name="all-commands"></a>Check your environment or look up a flag | [Environment check](docs/manual/en/troubleshooting/doctor.md) · [Command reference](docs/COMMANDS.md) |

<a name="contributing"></a><a name="license"></a>

[User manual](docs/manual/en/SUMMARY.md) · [Architecture](docs/ARCHITECTURE.md) · [Roadmap](docs/ROADMAP.md) · [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) · [MIT License](LICENSE)

<a name="verify-your-download-optional"></a>

<details>
<summary>Verify a CLI download with Cosign and SHA-256</summary>

This example downloads the latest Linux x86-64 archive. Start in an empty folder, confirm that Cosign verifies the signed manifest, then use the checksum command for your system.

```bash
RELEASES=https://github.com/yeasy/mdPress/releases
URL=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$RELEASES/latest")
TAG=${URL##*/}
BASE="$RELEASES/download/$TAG"

curl -fsSLO "${BASE}/mdpress_${TAG#v}_linux_amd64.tar.gz"
curl -fsSLO "${BASE}/checksums.txt"
curl -fsSLO "${BASE}/checksums.txt.pem"
curl -fsSLO "${BASE}/checksums.txt.sig"

cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity "https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/${TAG}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
# macOS
shasum -a 256 --ignore-missing -c checksums.txt
```

The command must print `OK` for the file you downloaded. `--ignore-missing` lets you verify a single asset against the full list.

</details>
