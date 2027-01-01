# CLI Commands Reference

This page summarizes the commands and flags exposed by the current CLI.

## Global Flags

| Flag | Default | Purpose |
| --- | --- | --- |
| `--config <path>` | `book.yaml` | Project configuration file. |
| `--cache-dir <path>` | OS default | Override the cache directory. |
| `--no-cache` | off | Disable runtime caches. |
| `-v, --verbose` | off | Show verbose logs. |
| `-q, --quiet` | off | Suppress progress and warnings. Commands such as `build` still print their results. |
| `--version` | - | Print the version number. |

For a whole book, an explicit `--config` takes precedence. mdPress looks for a relative path in the current directory first, then in the selected source directory. A missing explicit config is an error.

## Core Commands

### `build`

```bash
mdpress build [source] [flags]
```

Build a book from the current directory, another local directory, or a GitHub repository. To publish a single Markdown file, run `mdpress build notes.md --format html`.

Key flags:

- `-f, --format` accepts comma-separated formats. `--format all` builds `pdf,html,site,epub`. To generate a PDF with Typst, install the Typst CLI and request `--format typst` explicitly. Without `--format`, the command uses `output.formats` if set, otherwise `pdf`.
- `--file` selects a manuscript within a local source directory, for example `mdpress build ./my-book --file chapters/notes.md --format html`. The directory can include shared assets. Single-file builds do not accept `--config` or `--summary`.
- `--branch` selects the branch of a GitHub source; it is rejected without one.
- `--subdir` names the book's directory inside the source (the current directory when no source is given). It must exist and stay inside the source.
- `--as` tells whether a folder is one `book` or a `library` of books. By default mdPress finds out. In a [folder of books](../guide/live-preview.md#a-folder-of-books), each book is built in its own folder, and `--output` and `--summary` are refused.
- `-o, --output` sets the output target: an existing directory (or a path with a trailing slash) receives the files, and site pages are written into it directly; any other path acts as a filename base (`manual.pdf`, `manual.html`, `manual_site/`). When `site` is the only requested format, the path is used as the site directory as-is (`--format site -o ./dist` writes `dist/index.html`). Without `--output`, the site format goes to `_book/` under the project directory.
- A site is never written over the book: the build stops before writing anything if the output folder is, contains or lies among the folders of the manuscript, or if it holds Markdown files or pictures that mdPress did not put there. Use a folder of its own, such as `_book`.
- `--plan` lists the resolved artifact paths and exits. For example, `mdpress build --format html,epub,site --output release/manual --plan` shows the filenames and site entry point before export.
- `--plan --json` shows the byline, included and excluded chapters, linked downloads, issues and a digest for the selected inputs. Multilingual books list each language. Pass `--expect-digest=<digest>` to the build with the same formats and options to stop if the reviewed inputs changed.
- Repeat `--chapter intro.md --chapter usage.md` in reading order to select from a local folder without a configuration file or explicit outline. This is separate from `--file`.
- Use `--author="Author Name"` for a one-off byline or `--author=` for an anonymous edition. The project files stay unchanged.
- `--attachments references` keeps only the labels of supported local downloads. `--attachments include` packages originals, including cited documents. By default, ordinary downloads travel with the book and citations retain only their labels. PDF and Typst PDF keep local download labels and do not require originals when exported alone.
- `--strict` stops before writing if content checks find errors or a heading link is broken. It allows anonymous editions and reports excluded manuscripts.
- `--overlay` names a YAML file of `book` and `output` settings that win over the book's own, for a website that hosts a book without changing it. See [Hosting a book](../guide/output-formats.md#hosting-a-book).
- `--summary` selects exactly one outline even when the project has a `LANGS.md`. An alternate configuration with its own chapter list also produces one book.
- `--language` selects a source directory listed in `LANGS.md`. Use `--language=.` for the edition beside that file or `--language=en` for the edition in `en/`. Choose a separate output location. Use this option without `--summary`, `--chapter` or `--file`.
- A multilingual website replaces the previous site after all editions build successfully. Old downloads can remain in a shared directory. `--quiet` suppresses the warning. Use `--strict` or a separate empty directory for publication. If both installation and recovery fail, the error identifies the retained backup.
- `--allow-plugins` allows plugins from a remote book to run. `--no-plugins` skips all book plugins, and the book's own `plantuml.jar` and any PlantUML server on this machine.
- `--allow-html` renders raw HTML from a remote book's Markdown. Without it, a remote book's raw HTML is omitted.

Interrupting a build (Ctrl+C) stops it at the next stage boundary and exits with status 130. Formats that had already finished are kept and listed; a file the interrupted build had only partly written is removed.

### `serve`

```bash
mdpress serve [source] [flags]
```

Start the live preview server.

It accepts the current directory, a local directory, or a GitHub URL.

Key flags:

- `--host` sets the listen address (default `127.0.0.1`). `--allowed-host` adds a host name, for example for a reverse proxy.
- `--port` selects a port. By default, mdPress tries `9000` and then the next available port.
- `-o, --output` sets the preview output directory (default `_book/`).
- `--open` opens the browser. Add `--edit` to edit a local book in the browser. Click its text to edit in place or choose **Markdown source** to edit the whole chapter. Editing requires a loopback address and cannot be combined with `--allowed-host`. Press Ctrl+C to stop the server.
- `--as` tells whether a folder is one `book` or a `library` of books. By default mdPress finds out. A [folder of books](../guide/live-preview.md#a-folder-of-books) opens as a shelf.
- `--summary` loads chapters from a specific `SUMMARY.md`.
- `--branch` selects the branch of a GitHub source; it is rejected without one.
- `--subdir` names the book's directory inside the source (the current directory when no source is given). It must exist and stay inside the source.
- `--no-plugins` disables book plugins for both the preview and its single HTML download.
- `--allow-plugins` executes plugins declared by a remote project's `book.yaml`.
- `--allow-html` renders raw HTML from a remote project's Markdown.

### `init`

```bash
mdpress init [directory] [-i]
```

Generate `book.yaml` for existing Markdown files. The book's language comes from the README, or from the chapters when there is none. In an empty directory, `init` also creates starter chapters. Use `-i, --interactive` to choose a title, author, language, and theme.

### `quickstart`

```bash
mdpress quickstart [directory] [--lang en-US|zh-CN] [--blank] [--force]
```

Create a sample book in `my-book` or the directory you specify. Use `--lang zh-CN` for Chinese content (the default is English). Add `--blank` to start with one chapter named `chapter.md`. `--force` permits a non-empty directory and stops on conflicting book files.

### `validate`

```bash
mdpress validate [directory] [flags]
```

Validate config, referenced files, images, chapter links and in-page anchors. It also
reports Markdown files no chapter list includes, and a file listed as more than one
chapter.

| Flag | Default | Purpose |
| --- | --- | --- |
| `--report <path>` | — | Write a validation report to a `.json` or `.md` file |
| `--strict` | off | Exit non-zero when any warning is reported, not just an error |

Without `--strict` only errors fail the run, so warnings — a duplicate chapter entry, an
unknown config key — exit 0. Use `--strict` when validate is a CI gate:

```bash
mdpress validate --strict
```

### `config show`

```bash
mdpress config show [directory] [flags]
```

Print the configuration a build of this project would use: the `book.yaml` settings after
defaults have been applied (or what auto-discovery inferred when there is no `book.yaml`),
plus a `resolved` section naming the config file that was loaded, where the theme came
from, the typography renderers receive after style overrides, and the file each requested
format would be written to.

This is the command for "I set it and nothing happened".

In a multilingual project, `resolved.languages` lists each edition’s name, source directory, chapter count and output paths.

| Flag | Default | Purpose |
| --- | --- | --- |
| `-f, --format <yaml\|json>` | `yaml` | Output encoding |

```bash
mdpress config show
mdpress config show ./my-book
mdpress config show --config release.yaml

# Scripting
mdpress config show --format json | jq -r .style.theme
mdpress config show --format json | jq -r .resolved.artifacts.pdf
```

### `cache info` / `cache clear`

```bash
mdpress cache info
mdpress cache clear
```

mdPress caches parsed chapters, typeset formulas and other build intermediates so unchanged chapters are not
re-rendered. `cache info` prints the location, entry count and size without creating or
changing anything; `cache clear` deletes the cached entries. Entries unused for two weeks
are pruned automatically, so this is for reclaiming space now or forcing a fully cold
rebuild.

The location is `--cache-dir` or `MDPRESS_CACHE_DIR`; `--no-cache` bypasses the cache for a
single command without deleting anything.

`cache clear` only deletes what mdPress created: its own subdirectories (`parsed-chapters/`,
`images/`, `chrome-runtime/`, rendered `plantuml/` and `mermaid/` diagrams, `pdf-toc-pages/`,
`knowledge-index/`, the Mac app's `reader-previews/`), then the cache directory itself once it is empty. If the
directory is not tagged as an mdPress cache (a `CACHEDIR.TAG` file naming mdPress) and holds
anything else (for example `--cache-dir .` inside a book project, or a shared directory such
as `~/.cache`), nothing is deleted and the command exits with an error. Point the cache at a
directory of its own.

## doctor

Check environment and system readiness.

```bash
mdpress doctor [directory] [flags]
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `-r, --report <path>` | — | Write diagnostic report to a `.json` or `.md` file |
| `--strict` | off | Exit non-zero when any error-level check fails (useful as a CI gate) |

```bash
# Check environment
mdpress doctor

# Generate a JSON report
mdpress doctor --report report.json

# Fail the CI job on error-level findings
mdpress doctor --strict

# Check a specific project
mdpress doctor ./docs
```

Checks: platform/OS, Go installation, Chrome/Chromium and Typst availability, CJK fonts, git, network, disk space, cache directory, declared plugins, config validity, chapter and image references.

See [doctor.md](../troubleshooting/doctor.md) for details.

## upgrade

Check for and install a new version of mdpress.

```bash
mdpress upgrade [flags]
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `--check` | off | Only check for updates, do not install |
| `--force` | off | Replace the binary even when a package manager or container image owns it |
| `--skip-checksum` | off | Skip checksum and signature verification of the download (not recommended) |
| `--allow-unverified` | off | Install when neither cosign nor the Homebrew tap can confirm the release's checksums (not recommended) |
| `-v, --verbose` | off | Enable verbose output |
| `-q, --quiet` | off | Print errors only |

```bash
# Check for updates without installing
mdpress upgrade --check

# Install the latest version
mdpress upgrade

# Verify the upgrade
mdpress --version
```

Features: automatic platform detection, backup and restore, semantic version comparison, progress feedback. Supports Linux, macOS, and Windows on x86_64 and ARM64.

**Managed installs.** When mdpress belongs to a package manager, `upgrade` leaves it alone and
prints the command that upgrades it instead: `brew upgrade --cask yeasy/tap/mdpress-cli` for Homebrew,
`go install github.com/yeasy/mdpress@latest` for `go install`, the `apt`/`rpm`/`apk` command
for the release's `.deb`/`.rpm`/`.apk` packages (anything in `/usr/bin` on Linux), and
`docker pull` inside the mdpress container image. `--force` replaces the binary anyway.
A symlinked install (such as `~/bin/mdpress` pointing into a versioned directory) keeps its
link; the file it points to is the one replaced.

**Verification.** The download is checked against the release's `checksums.txt`, and
`checksums.txt` against a second source, because anyone able to replace a release file could
replace both. If [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) is on
`PATH`, the signature on `checksums.txt` is verified, and the upgrade is refused if it is
missing or was not made by the mdpress release workflow. Without cosign, the download's
SHA-256 must match the one the Homebrew tap's `mdpress-cli` cask lists for the same release;
a different hash there stops the upgrade. The cask covers macOS and Linux only and can lag a
few minutes behind a release, so on Windows, or while the tap has not caught up, the upgrade
stops unless cosign is installed or you pass `--allow-unverified` to trust `checksums.txt`
alone. In that case `upgrade` prints the command to verify the signature yourself:

```bash
cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/vX.Y.Z \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt
```

**Windows.** A running program cannot be deleted on Windows, so the previous binary is kept
as `mdpress.exe.old` and removed the next time `mdpress upgrade` runs.

## migrate

Convert a GitBook or HonKit project to mdPress.

```bash
mdpress migrate [directory]
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `--dry-run` | off | Preview changes without writing files |
| `--force` | off | Overwrite existing `book.yaml` instead of skipping |

```bash
# Migrate a GitBook project
mdpress migrate ./gitbook-project
```

Git Sync projects retain their `.gitbook.yaml` content root and navigation. Legacy projects can convert `book.json` to `book.yaml`. The command rewrites supported GitBook tags in Markdown and backs up modified files as `.bak`, or `.bak.1`, `.bak.2` and so on if there is one already. Use `--dry-run` to preview changes.

## import

Turn web pages and local HTML, PDF, or EPUB files into an editable Markdown book. Sources appear in the order you give them. Each web page or HTML file becomes one chapter. When you combine sources, each PDF or EPUB gets its own chapter folder.

```bash
mdpress import <source>...
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `-o`, `--output` | named after the title | Folder to create; it must not exist or must be empty |
| `--title` | page title, EPUB title, or PDF filename | Book title |
| `--author` | page or EPUB author | Book author |
| `--no-images` | off | Link to images on the web instead of saving them |
| `--json` | off | Print the result as JSON |

```bash
# Import a local PDF and edit its text in the browser
mdpress import report.pdf -o report
mdpress serve report --edit --open
```

Web pages keep their article text and images, without navigation or comments. When importing local HTML, mdPress copies local images only from the page’s folder and its subfolders. It skips hidden paths and symbolic links. An EPUB keeps its chapters, parts, cover, and internal links. Imported books set `markdown.allow_html: false`.

A PDF yields one Markdown chapter per readable page. Page numbers stay intact, and the command lists skipped pages. For scanned pages, install [Tesseract](https://tesseract-ocr.github.io/tessdoc/Installation.html) with the language data you need. Set `MDPRESS_OCR_LANG` to change the default (`eng+chi_sim`). Check the text against the original, especially tables and formulas. Embedded PDF images are not copied.

## themes

Manage themes and view theme information.

```bash
mdpress themes <subcommand>
```

### `themes list`

List available themes.

```bash
mdpress themes list
```

### `themes show`

Show theme details and configuration options.

```bash
mdpress themes show <theme-name>
```

### `themes preview`

Generate a preview of all built-in themes.

```bash
mdpress themes preview
# Output: themes-preview.html
```

Use `-o, --output <path>` to write the preview to a custom location:

```bash
mdpress themes preview --output custom-preview.html
```

## completion

Generate shell completion scripts.

```bash
mdpress completion <shell>
```

Supported shells: `bash`, `zsh`, `fish`, `powershell`.

```bash
# Bash (add to ~/.bashrc to make it permanent)
source <(mdpress completion bash)

# Zsh (add to ~/.zshrc to make it permanent)
source <(mdpress completion zsh)

# Fish
mdpress completion fish > ~/.config/fish/completions/mdpress.fish

# PowerShell
mdpress completion powershell >> $PROFILE
```

## kb

Open a terminal in your document folder and run `mdpress kb index --open`. The search page runs on this computer only. Press Ctrl+C to stop the server. You can also work entirely in the terminal.

```bash
mdpress kb index
mdpress kb search "attention mechanism" --limit 5
mdpress kb sources . --type pdf
mdpress kb status . --json
```

The index contains extracted text in your local mdPress cache. Run `mdpress kb index` again after adding, removing or editing files. Supported formats include Markdown, plain text, PDF, EPUB, HTML, DOCX and RTF. For scanned PDF pages, install Tesseract and the language data you need. Check the index report for skipped pages and files.

| Subcommand | Purpose | Key flags |
| --- | --- | --- |
| `kb index [folder]` | Create or refresh the index. Defaults to the current folder. | `--open` opens the browser and cannot be combined with `--json` |
| `kb search <folder> <query>` | Search indexed passages and any Mac source cards and concept pages | `--limit N` (default 8), `--full` (also search text extracted by the Mac app) |
| `kb ask <folder> <question>` | Answer from locally indexed passages | `--model NAME` (required) |
| `kb sources <folder>` | List indexed files and source cards | `--tag`, `--type`, `--since YYYY-MM-DD`, `--until YYYY-MM-DD`, `--limit N` |
| `kb status <folder>` | Show the index location, document and passage counts, and Mac card extraction status | `--json` |
| `kb concept <folder> <name>` | Read a Mac concept page and its citations | `--json` |
| `kb path <folder> <from> <to>` | Find the shortest path between two concepts in the Mac knowledge graph | `--json` |

All subcommands support `--json`. The CLI and the Mac app can use the same folder. The CLI reads Mac artifacts in `.mdpress/knowledge/` without changing them. Browser search and answers use only the local index. See the [folder knowledge base guide](../guide/knowledge-base.md).

Only `ask` calls a model. Replace `NAME` with a local text model from `ollama list`. mdPress checks each quote against its cited passage. Verify the answer yourself, especially for scanned documents.

```bash
mdpress kb ask "How does attention work?" --model NAME
```

## version

Display mdPress version and build information.

```bash
mdpress version
mdpress --version
```

| Flag | Default | Purpose |
| --- | --- | --- |
| `--json` | off | Print build information as JSON |

```bash
mdpress version --json | jq -r .version
```

The JSON object carries `version`, `commit`, `built_at`, `go_version`, `os` and `arch`.

## Environment Variables

### MDPRESS_CHROME_PATH

Path to the Chrome or Chromium binary:

```bash
export MDPRESS_CHROME_PATH=/usr/bin/chromium
mdpress build --format pdf
```

### MDPRESS_PDF_ENGINE

How the engine inside the Mac app prints PDFs. Unset, it uses Chrome or Chromium when one is
installed, and the WebKit built into macOS when there is none or it fails to print. `webkit`
always prints with WebKit;
`chrome` never does. The command-line tool on its own always prints with Chrome or Chromium.

```bash
MDPRESS_PDF_ENGINE=webkit /Applications/mdPress.app/Contents/Helpers/mdpress build --format pdf
```

### MDPRESS_CACHE_DIR

Directory for the build cache; equivalent to `--cache-dir`. Useful in CI, where the cache
has to live somewhere the job can restore:

```bash
export MDPRESS_CACHE_DIR=.mdpress-cache
mdpress build --format site
```
