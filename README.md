# mdPress <img src="docs/assets/logo.png" alt="" width="40" />

[简体中文](README_zh.md)

**Write in Markdown, publish anywhere, and turn any folder into a local-first Knowledge Base.**

Use the Mac app to read and edit books in place, turn mixed folders of PDFs and notes into a searchable, citable knowledge base, or build websites, printable PDFs, single-file HTML, and EPUBs with the CLI on macOS, Windows, or Linux.

[Get the Mac app](#use-the-mac-app) · [Folder Knowledge Base](#folder-knowledge-base) · [See the published formats](#showcase) · [Use the CLI](#try-the-command-line-tool)

![mdPress for Mac, with two books open as tabs and a chapter in the reading pane](docs/assets/screenshots/mac-reader.png)

<a name="homebrew-macos"></a>

## Use the Mac app

On macOS 13 or later, download the universal Mac ZIP from [Releases](https://github.com/yeasy/mdPress/releases/latest) or install the prebuilt app with Homebrew 7 or later.

```sh
brew install --cask yeasy/tap/mdpress-desktop
```

Open **mdPress** from **Applications** in Finder, or run `mdpress-desktop` in Terminal.
[First launch and upgrades from the older Homebrew package](docs/manual/en/getting-started/installation.md#macos-desktop-app)

1. **Open a book.** Choose **File → Create from Sample…** or press ⌘O to open a Markdown file or book folder. Other documents open as tabs in the same window.
2. **Read and edit in place.** Open the table of contents to jump to a section. Click text in your own Markdown to edit it. Changes are saved automatically by default.
3. **Publish when ready.** Choose **File → Export…** for a website, single HTML file, PDF, or EPUB.

[Mac app guide](docs/manual/en/guide/desktop.md) · [FAQ](docs/manual/en/troubleshooting/faq.md)

![Editing a Markdown paragraph in place in mdPress for Mac](docs/assets/screenshots/mac-inline-edit.png)

<a name="folder-knowledge-base"></a>

## Turn Any Folder into a Knowledge Base

Open any folder of PDFs, Markdown notes, DOCX, EPUB, HTML, or RTF files on your Mac and click **Set Up Knowledge Base…** in the sidebar. Your original files stay untouched—no importing, no manual tagging.

![mdPress Folder Knowledge Base local-first workflow](docs/assets/diagrams/kb-workflow.png)

1. **Pick your privacy & cost mode.** Choose **Search Only** (100% offline, 0 AI calls), **Ask Questions** (send only top matching passages when you ask), or **Auto-Organize** (build source cards, concepts, topics, and an interactive tiered graph under a daily token budget).
2. **Ask with verifiable citations.** Every answer cites numbered passages—click any citation to jump directly to the exact PDF page or Markdown heading. If a topic isn’t in your files, the assistant says so plainly instead of guessing.
3. **Sync across Macs & query from AI agents.** Plain Markdown artifacts in `.mdpress/knowledge/` (`_index.md`, `SKILL.md`, `sources/`, `concepts/`, `topics/`) sync cleanly over iCloud or Git, reuse compiled cards and OCR text across Macs, and work directly with Claude Code or the cross-platform CLI:

```sh
mdpress kb search ./research "attention mechanism" --limit 8 --json
mdpress kb path ./research "Transformer" "KV Cache" --json
```

[Folder Knowledge Base guide](docs/manual/en/guide/knowledge-base.md) · [`mdpress kb` reference](docs/COMMANDS.md#kb)

## Showcase

See what the same Markdown looks like in four formats. [Download the mdPress user manual](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip), extract it, and open `manual/en/`.

- Open `index.html` in a browser to explore the website. Press ⌘K on a Mac or Ctrl+K on Windows or Linux to search. Keep the site folder together.
- Open `mdPress-User-Manual.html` to read or share the book as a single file. Open the PDF to check the print layout or the EPUB in an e-reader to change the text size.

Compare the result with the [Markdown chapters](docs/manual/en/SUMMARY.md).

![A site built with mdPress, showing the chapter sidebar and reading pane](docs/assets/screenshots/site-preview.png)

## What You Get

| To give readers… | Choose | Result |
| --- | --- | --- |
| A searchable documentation site | `site` | One page per chapter with navigation, full-text search, and dark mode. Host the generated files on a static web server. |
| The whole book in one attachment | `html` | A single HTML file that readers can open in a browser. |
| A print edition | `pdf` | A paginated PDF with a cover and table of contents. The default PDF renderer uses Chrome or Chromium; the Mac app prints with the WebKit built into macOS when they are missing. |
| An ebook with adjustable text | `epub` | An EPUB file for ebook readers. |

Site readers can bookmark chapters, annotate passages, and optionally ask a local model questions with links back to the text. To share single-file HTML containing Mermaid diagrams offline, install Chrome or Chromium before building so mdPress can embed the diagrams; the Mac app embeds them without Chrome. [Formats and reading tools](docs/manual/en/guide/output-formats.md)

<a name="get-started-in-60-seconds"></a><a name="installation"></a><a name="existing-projects"></a>

## Try the command-line tool

Use the CLI for batch builds and automated publishing on macOS, Windows, or Linux. The manual covers installation, building a sample book, and running a local preview. [Install the CLI](docs/manual/en/getting-started/installation.md) · [CLI quickstart](docs/manual/en/getting-started/quickstart.md) · [Migrate an existing project](docs/MIGRATION_FROM_GITBOOK.md)

## Learn More

| Task | Guide |
| --- | --- |
| Turn a folder of PDFs & notes into a Knowledge Base | [Folder Knowledge Base](docs/manual/en/guide/knowledge-base.md) · [`mdpress kb` CLI](docs/COMMANDS.md#kb) |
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

Use Cosign to verify the release workflow’s signature on the checksum manifest, then check the SHA-256 of the downloaded file. Both checks must pass to verify the file.

```bash
VERSION=0.17.17
BASE=https://github.com/yeasy/mdPress/releases/download/v${VERSION}

curl -fsSLO "${BASE}/mdpress_${VERSION}_linux_amd64.tar.gz"
curl -fsSLO "${BASE}/checksums.txt"
curl -fsSLO "${BASE}/checksums.txt.pem"
curl -fsSLO "${BASE}/checksums.txt.sig"

cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity "https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
# macOS
shasum -a 256 --ignore-missing -c checksums.txt
```

The command must print `OK` for the file you downloaded. `--ignore-missing` lets you verify a single asset against the full list.

</details>
