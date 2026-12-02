# mdPress <img src="docs/assets/logo.png" alt="" width="40" />

[简体中文](README_zh.md)

**Publish your Markdown books and documentation as a searchable website, a printable PDF, a single HTML file, or an EPUB for e-readers.**

For example, a team can publish its handbook on an internal site and send new hires a PDF. When a policy changes, edit the Markdown and rebuild both editions. Use the command-line tool on macOS, Windows, or Linux, or edit and publish from the Mac app.

[See a finished book](#showcase) · [Try the command-line tool](#try-the-command-line-tool) · [Use the Mac app](#use-the-mac-app) · [FAQ](docs/manual/en/troubleshooting/faq.md)

## Showcase

See what the same Markdown looks like in four formats. [Download the mdPress user manual](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip), extract it, and open `manual/en/`.

- Open `index.html` in a browser to explore the website. Press ⌘K on a Mac or Ctrl+K on Windows or Linux to search. Keep the site folder together.
- Open `mdPress-User-Manual.html` to read or share the book as a single file. Open the PDF to check the print layout or the EPUB in an e-reader to change the text size.

Compare the result with the [Markdown chapters](docs/manual/en/SUMMARY.md).

![A site built with mdPress, showing the chapter sidebar and reading pane](docs/assets/screenshots/site-preview.png)

<a name="get-started-in-60-seconds"></a>

## Try the command-line tool

<a name="installation"></a>

Download the archive for your computer from the [latest release](https://github.com/yeasy/mdPress/releases/latest) and extract it. The prebuilt tool runs without Go. Mac users with Homebrew can also install it with `brew install --cask yeasy/tap/mdpress-cli`. [Choose the right download](docs/manual/en/getting-started/installation.md)

If you can already run `mdpress` in your terminal, use the commands below as written. If you just extracted it, open a terminal in the folder containing the executable. Use `./mdpress` in place of `mdpress` on macOS or Linux, or `.\mdpress.exe` in Windows PowerShell.

Create a sample book and export it as HTML.

```sh
mdpress quickstart my-book
mdpress build my-book --format html
```

Open `my-book/my-book.html` in a browser to read the finished book. To preview changes as you write, start the local server.

```sh
mdpress serve my-book --edit --open
```

Change a sentence in `my-book/preface.md` and save it. The preview refreshes in your browser. Press Ctrl+C in the terminal to stop the server. [Add a chapter and check the outline](docs/manual/en/guide/live-preview.md#check-before-publishing)

<a name="homebrew-macos"></a>

## Use the Mac app

On macOS 13 or later, install the desktop app with Homebrew and the Xcode Command Line Tools.

```sh
brew install --formula yeasy/tap/mdpress
mdpress-desktop
```

Choose **Create from Sample…** to try an editable book, or **File → Open…** to open your manuscript. Open a Markdown chapter in **Project Files**, edit a paragraph, press ⌘S to save, then choose **File → Export…** to publish the current file or the whole book. The app can also check links, search across chapters, and show how notes connect. [Mac app guide](docs/manual/en/guide/desktop.md)

## Existing Projects

You can start with one Markdown file or a folder of chapters.

```sh
mdpress build notes.md --format html
mdpress serve ./docs --open
```

For a book that already has a GitBook or HonKit `SUMMARY.md`, mdPress follows its chapter order. For MkDocs, use the directory containing `mkdocs.yml` to keep the names and order of local pages in its navigation. A folder of plain Markdown files also works. In a large repository, choose the folder that contains just the chapters you want to publish. [Project structure](docs/manual/en/getting-started/project-structure.md) · [GitBook migration](docs/MIGRATION_FROM_GITBOOK.md)

## What You Get

| To give readers… | Choose | Result |
| --- | --- | --- |
| A searchable documentation site | `site` | One page per chapter with navigation, full-text search, and dark mode. Host the generated files on a static web server. |
| The whole book in one attachment | `html` | A single HTML file that readers can open in a browser. |
| A print edition | `pdf` | A paginated PDF with a cover and table of contents. The default PDF renderer uses Chrome or Chromium. |
| An ebook with adjustable text | `epub` | An EPUB file for ebook readers. |

Request several formats in the same build. With Chrome or Chromium installed, this command publishes all four editions of the sample book.

```sh
mdpress build my-book --format site,pdf,html,epub
```

Site readers can bookmark chapters, annotate passages, and optionally ask a local model questions with links back to the text. To share single-file HTML containing Mermaid diagrams offline, install Chrome or Chromium before building so mdPress can embed the diagrams. [Formats and reading tools](docs/manual/en/guide/output-formats.md)

## Learn More

| Task | Guide |
| --- | --- |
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
VERSION=0.15.0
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
