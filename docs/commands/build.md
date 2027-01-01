# `mdpress build`

[中文说明](build_zh.md)

## Purpose

Publish a Markdown file or an entire book as a website, PDF, single HTML file, or EPUB. You can request several formats in one build.

## Syntax

```bash
mdpress build [source] [flags]
```

## Positional Arguments

| Argument | Required | Description |
| --- | --- | --- |
| `[source]` | No | A local Markdown file, book directory, or GitHub repository URL. Defaults to the current directory. |

## Flags

| Flag | Default | Description |
| --- | --- | --- |
| `-f, --format <list>` | `output.formats` or `pdf` | Comma-separated formats. `all` builds `pdf,html,site,epub`. |
| `--branch <name>` | repository default branch | GitHub branch name. Only applies to remote repository inputs. |
| `--subdir <path>` | source root | Subdirectory of the source (a local folder or a remote repository) that holds the book. Must stay inside the source. |
| `-o, --output <path>` | `output.filename` / `_book/` for site | Output file path, output directory, or filename base. |
| `--as <kind>` | `auto` | How to build a folder: `book`, `library` or `auto`, which finds out. See [A folder of books](#a-folder-of-books). |
| `--summary <path>` | auto-detect | Explicit path to a `SUMMARY.md` file. Overrides chapters from `book.yaml` or auto-discovery. |
| `--file <path>` | — | Publish one Markdown file. The path is relative to the local source directory, which can also contain shared assets. |
| `--plan` | off | List the output paths without rendering or writing files. |
| `--allow-plugins` | off | Allow the build to run plugins from a remote book. |
| `--no-plugins` | off | Skip all book plugins for this build, along with the book's own `plantuml.jar` and any PlantUML server on this machine. |
| `--allow-html` | off | Render raw HTML from a remote (GitHub) book's Markdown. Without it a remote book renders with `markdown.allow_html` off, whatever its `book.yaml` says, because its scripts would run in the PDF renderer. Local sources follow their own `book.yaml`. |
| `--config <path>` | `book.yaml` | Configuration file for a whole-book build. |
| `--overlay <path>` | — | YAML file of `book` and `output` settings that win over the book's own. See [Hosting a book](../manual/en/guide/output-formats.md#hosting-a-book). |
| `-v, --verbose` | off | Print detailed logs and warning-by-warning output. |
| `-q, --quiet` | off | Suppress progress and warnings. A successful build still prints the output paths. |
| `--cache-dir <path>` | system default | Custom cache directory for build artifacts. |
| `--no-cache` | off | Disable all build caching. |

## Behavior

### Input Resolution

For a single local file, use `mdpress build notes.md --format html`. If the file uses assets outside its own directory, pass the enclosing directory and select the file with `--file`. Single-file builds use a separate chapter list and do not accept `--config` or `--summary`.

For a whole book, an explicit `--config` takes precedence. mdPress looks for a relative path in the current directory first, then in the selected source directory. A missing explicit config is an error.

With no explicit config, mdPress checks `book.yaml`, GitBook metadata and navigation (`book.json` or `.gitbook.yaml`), a root `SUMMARY.md`, and then MkDocs navigation (`mkdocs.yml` or `mkdocs.yaml`). Without a recognized project or outline, it scans the directory for Markdown files.

In a repository with several documentation sets, point the command at the one you want to publish.

```bash
mdpress build ./docs --format html
mdpress build ./my-book --file chapters/notes.md --format html
```

### A folder of books

When the subfolders of a folder are books (see [serve](serve.md#a-folder-of-books)), `build` builds each of them in its own folder with its own settings, as if you had named them one by one:

```bash
mdpress build ~/books --format site
```

A book that fails does not stop the others. The command lists the failures at the end and exits with an error. `--output` and `--summary` are refused, since they describe a single book. `--as book` merges the folder into one book instead, as `build` did before, and accepts them.

### `--format`

- When `--format` is provided, the CLI value overrides `output.formats` in config.
- When `--format` is omitted, `output.formats` is used first.
- If neither is set, the default output is `pdf`.
- `--format all` builds `pdf,html,site,epub`. To generate a PDF with Typst, install the Typst CLI and request `--format typst` explicitly.

### `--output`

For a single-language book, files are written to the project directory using `output.filename` or the book title. The site goes to `_book/`. For a multilingual book, all formats go under `_book/<language>/` and `_book/index.html` links to each edition.

With `--output`, there are two patterns:

1. Pass a directory — an existing directory, or any path with a trailing slash

```bash
mdpress build --format html --output ./dist/
```

File formats are written into that directory (e.g. `./dist/<Title>.pdf`, `./dist/<Title>.html`). If you also request `site`, its pages go into the same directory and existing files are not pruned.

2. Pass a file path or filename base

```bash
mdpress build --format pdf,html,site --output ./release/manual.pdf
```

A path that does not resolve to a directory is treated as a base path:

- `pdf` becomes `./release/manual.pdf`
- `html` becomes `./release/manual.html`
- `site` becomes `./release/manual_site/`

### `--format site` on its own

When `site` is the only requested format, `--output` **is** the site directory:

```bash
mdpress build --format site --output ./dist    # writes ./dist/index.html
```

This does not depend on whether `./dist` already exists. Earlier versions
appended `_site` to a path that did not exist yet, so a clean CI checkout
produced `dist_site/` while a second local run produced `dist/`.

The site reserves `index.html` for the first chapter, `404.html` for missing pages, and `standalone.html` for the preview download. Chapters that would share a filename get a separate numbered page. Link to the Markdown source in your book so mdPress can update the link when it builds the site.

### Site output safety

Keep original attachments outside the output directory. For example, if a chapter links to `downloads/chart.csv`, mdPress refuses to build the site in `downloads/` to protect the original. Choose a separate directory such as `--output ./website`.

- **Dedicated site directory.** By default mdPress builds the site in a temporary directory and replaces `_book/` when the build succeeds. This removes pages for renamed or deleted chapters. The same applies to a separate site directory specified with `--output`. A nonempty directory must be recognizable as a dedicated mdPress site. An `index.html` or `search-index.json` filename alone is insufficient.
- **Shared output directory.** When you put the site and other formats in the same directory, mdPress writes the pages in place and keeps older files. To publish just the site later, use a separate directory such as `--output ./website`. This keeps obsolete pages out of the new site. If a new chapter or a static file would replace an existing book download, choose a separate directory or change the conflicting name.

If a legacy `<name>_site/` directory from an older mdPress version sits next to a default `_book/` build, a hint is logged.

### Result summary

After every successful build, the CLI prints one line per format with the absolute path of the artifact, for example:

```
  ✓ Generated pdf   → /home/you/my-book/my-book.pdf
  ✓ Generated site  → /home/you/my-book/_book/index.html
```

The `site` line points at the generated `index.html` rather than the directory.

These lines are a build result rather than progress output, so they are printed even with `--quiet`.

## Examples

```bash
mdpress build
mdpress build --format html
mdpress build --format pdf,html,epub
mdpress build --format all --output ./dist/
mdpress build --format site --output ./dist/book
mdpress build /path/to/book --format html
mdpress build https://github.com/yeasy/agentic_ai_guide
mdpress build https://github.com/yeasy/mdPress --branch main --subdir docs/manual/en --format html
mdpress build --format html,site --output release/manual --plan
```

## Outputs

| Format | Result |
| --- | --- |
| `pdf` | A single PDF file |
| `html` | A self-contained single-page HTML file |
| `site` | A multi-page static site directory |
| `epub` | A single ePub file |
| `typst` | A PDF file generated via the Typst CLI (Chromium-free) |

## Notes

- The `pdf` format requires Chrome or Chromium.
- Typst output requires the Typst CLI. If it is not installed, `--format typst` builds will fail.
- During the build, mdpress checks heading numbering, Markdown links, and Mermaid diagnostics. Many of these are warnings and do not necessarily stop the build.
- When building a single book with its usual chapter list, mdpress reports one example and a count of unlisted Markdown files on stderr. The build still publishes the listed chapters. Run `mdpress validate --strict` in the book directory for details.
- When `LANGS.md` exists at the project root, `build` generates one output set per language and also creates a language landing page.
- For remote GitHub inputs without `--output`, outputs are written to the current working directory (files as `./<Title>.pdf` etc., site as `./_book/`).
- If a plugin cannot be loaded, the build stops and names it. Fix or remove the entry, or pass `--no-plugins`.
- For remote GitHub inputs, plugins declared in the remote `book.yaml` are not executed unless `--allow-plugins` is passed, since plugins are arbitrary executables.
- If `--quiet` and `--verbose` are both set, the current implementation gives precedence to `--quiet`.

## FAQ

### 1. Why are there more chapters than expected?

Without a recognized project or outline, `build` scans Markdown files under the source directory. At the root of a repository, that may include files under `docs/`, `examples/`, and `tests/`.

Preferred fixes:

- Build a narrower directory, for example `mdpress build ./docs`
- Or add `book.yaml` or `SUMMARY.md`

### 2. Why does the site preview not match the PDF layout exactly?

That is expected. `site` and `serve` are optimized for website-style reading, while `pdf` and single-page `html` are optimized for document-style layout. When judging final layout quality, use `build --format pdf` or `build --format html`.
