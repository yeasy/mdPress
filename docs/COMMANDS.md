# mdPress Command Manual

[中文说明](COMMANDS_zh.md)

This document summarizes the main `mdpress` commands, global flags, and practical caveats. For command-specific behavior, use the linked subdocuments below.

## Command Hierarchy

```mermaid
flowchart TD
    root["mdpress"]

    root --> build["build [source]<br/>Build outputs"]
    root --> serve["serve [source]<br/>Live preview"]
    root --> init["init [directory]<br/>Generate book.yaml"]
    root --> quickstart["quickstart [directory]<br/>Sample project"]
    root --> migrate["migrate [directory]<br/>GitBook → mdPress"]
    root --> importcmd["import &lt;source&gt;...<br/>Web, HTML, PDF, EPUB → Markdown"]
    root --> validate["validate [directory]<br/>Check config"]
    root --> doctor["doctor [directory]<br/>Check environment"]
    root --> config["config<br/>Inspect resolved config"]
    root --> cache["cache<br/>Build cache"]
    root --> upgrade["upgrade<br/>Update mdpress"]
    root --> kb["kb &lt;command&gt;<br/>Index, search and ask"]
    root --> themes["themes<br/>Theme management"]
    root --> completion["completion &lt;shell&gt;<br/>Shell completion"]
    root --> version["version<br/>Print version"]

    themes --> list["list"]
    themes --> show["show &lt;name&gt;"]
    themes --> preview["preview"]

    config --> configshow["show"]
    cache --> cacheinfo["info"]
    cache --> cacheclear["clear"]

    build --> pdf["--format pdf"]
    build --> html["--format html"]
    build --> site["--format site"]
    build --> epub["--format epub"]
    build --> typst["--format typst"]
    build --> all["--format all"]
```

## Commands

| Command | Purpose | Doc |
| --- | --- | --- |
| `mdpress build [source]` | Build PDF, HTML, site, or ePub outputs | [build](commands/build.md) |
| `mdpress serve [source]` | Start the local preview server and watch for file changes | [serve](commands/serve.md) |
| `mdpress init [directory]` | Scan Markdown files and generate `book.yaml` | [init](commands/init.md) |
| `mdpress quickstart [directory]` | Create a sample book or start a blank manuscript | [quickstart](commands/quickstart.md) |
| `mdpress migrate [directory]` | Convert a GitBook/HonKit project to mdPress format | [migrate](commands/migrate.md) |
| `mdpress import <source>...` | Convert web pages and local HTML, PDF, or EPUB files into a Markdown book | [import](commands/import.md) |
| `mdpress validate [directory]` | Validate config, chapter files, and referenced assets | [validate](commands/validate.md) |
| `mdpress doctor [directory]` | Check environment readiness and project buildability | [doctor](commands/doctor.md) |
| `mdpress config show [directory]` | Print the effective configuration a build would use | [config](commands/config.md) |
| `mdpress cache info` | Show the cache location, entry count, and size | [cache](commands/cache.md) |
| `mdpress cache clear` | Delete every cached entry | [cache](commands/cache.md) |
| `mdpress kb <command>` | Index local files, search passages, ask a local model or query Mac knowledge cards | [kb](commands/kb.md) |
| `mdpress upgrade [flags]` | Check for and install a newer version of mdpress | [upgrade](commands/upgrade.md) |
| `mdpress themes list` | List built-in themes | [themes](commands/themes.md) |
| `mdpress themes show <theme-name>` | Show theme details and config hints | [themes](commands/themes.md) |
| `mdpress themes preview` | Generate an HTML preview of built-in themes | [themes](commands/themes.md) |
| `mdpress completion <shell>` | Generate shell completion scripts | [completion](commands/completion.md) |
| `mdpress version` | Print the version and build information (`--json` for scripts) | — |

## Global Flags

These flags appear in `--help` output for most commands.

| Flag | Default | Description |
| --- | --- | --- |
| `--config <path>` | `book.yaml` | Config file path. Mainly relevant for commands that load project config, such as `build`, `serve`, and `validate`. |
| `--cache-dir <path>` | OS default | Override mdPress runtime cache directory. |
| `--no-cache` | off | Disable mdPress runtime caches for this command. Forces a full rebuild. |
| `-v, --verbose` | off | Print more detailed logs and warning-by-warning output. |
| `-q, --quiet` | off | Suppress progress and warnings. Commands such as `build` still print their results. |

`build`, `serve`, and `themes preview` each have their own `--output` option.

Notes:

- `--quiet` and `--verbose` cannot be combined; passing both is an error.
- `--config` is a global flag, but not every command actually uses it. `themes` and `completion` currently ignore it.

## Input Source Rules

`build` and `serve` accept a book directory or a GitHub repository URL. Both use the current directory when you omit the source. To publish a single local file, run `mdpress build notes.md --format html`. For a chapter that uses assets from elsewhere in the project, run `mdpress build ./my-book --file chapters/notes.md --format html`.

A folder whose subfolders are books is a library: `serve` shows its books on a shelf, and `build` builds each one in its own folder. See [A folder of books](commands/serve.md#a-folder-of-books).

For a whole book, an explicit `--config` takes precedence. mdPress looks for a relative path in the current directory first, then in the selected source directory. A missing explicit config is an error.

With no explicit config, mdPress checks `book.yaml`, GitBook metadata and navigation (`book.json` or `.gitbook.yaml`), a root `SUMMARY.md`, and then MkDocs navigation (`mkdocs.yml` or `mkdocs.yaml`). Without a recognized project or outline, it scans the directory for Markdown files.

You can override the SUMMARY.md path with `--summary`:

    mdpress build --summary path/to/SUMMARY.md
    mdpress serve --summary path/to/SUMMARY.md

## GitHub Authentication

To build from private repositories, set the `GITHUB_TOKEN` environment variable before running `mdpress build` or `mdpress serve`:

    export GITHUB_TOKEN=ghp_xxxxxxxxxxxxxxxxxxxx
    mdpress build https://github.com/myorg/private-docs

The token is never embedded in the clone URL. mdPress clones the plain `https://github.com/<owner>/<repo>.git` URL and injects the credential through an `http.<base>.extraheader` git config environment variable (the same mechanism `actions/checkout` uses). That keeps the token out of the process table (`ps`, `/proc/<pid>/cmdline`), out of the temporary clone's `.git/config`, and out of the logs — any token that does appear in git output is redacted before mdPress logs it.

Any GitHub personal access token or fine-grained token with `contents:read` scope will work. When the token is not set and a clone fails, the error message will suggest setting it.

## Outputs And Defaults

- If `build` is called without `--format`, it first checks `output.formats`.
- If `output.formats` is also absent, the default output is `pdf`.
- `--format all` builds `pdf,html,site,epub`. To generate a PDF with Typst, install the Typst CLI and request `--format typst` explicitly.
- The default output filename is derived from the book title (with filesystem-unsafe characters replaced). If the title is empty or "Untitled Book", the project directory name is used instead. You can override this with `output.filename`.
- `serve` writes preview output to `_book/` under the project directory by default.

## Output Configuration

### Table of Contents and Rendering

| Setting | Default | Description |
| --- | --- | --- |
| `output.toc_max_depth` | `2` | Maximum nesting level in the PDF contents (1–6). `1` lists top-level chapters. Deeper levels include nested chapters and body headings. |
| `output.toc_chapter_numbers` | `true` | Automatically label top-level chapters, such as `Chapter 1`. Existing chapter numbers are kept. A book with a chapter outline shows the label in titles, sidebars and every contents list. A plain folder shows it in the PDF contents only. |
| `output.section_numbers` | `auto` | Section numbers (`1.1`, `1.1.1`). `auto` numbers a book that has a chapter outline at the levels its author did not number by hand. `on` always numbers, counting on from numbers the author wrote. `off` never numbers. Numbers appear in the output only and are never written to the Markdown. |
| `output.section_number_depth` | `3` | Deepest level that takes a number (2–6), counting the chapter as level 1. `3` numbers down to `1.1.1`. |
| `output.pdf_timeout` | `120` | Maximum seconds to wait for Chromium to finish rendering a PDF page. Increase for very large books. |

### PDF Watermarks

| Setting | Default | Description |
| --- | --- | --- |
| `output.watermark` | — | Text to overlay on PDF pages. Examples: `"DRAFT"`, `"CONFIDENTIAL"`. |
| `output.watermark_opacity` | `0.1` | Watermark transparency (0.0–1.0). Lower values are more subtle. |

### PDF Margins

Each margin is unset by default and inherits `style.margin` (which the active theme sets — for example `technical` uses 20mm, `minimal` 30mm). Set one to override just that side.

| Setting | Default | Description |
| --- | --- | --- |
| `output.margin_top` | inherits `style.margin` | Top page margin. Examples: `"20mm"`, `"0.8in"`, `"2cm"`. |
| `output.margin_bottom` | inherits `style.margin` | Bottom page margin. |
| `output.margin_left` | inherits `style.margin` | Left page margin. |
| `output.margin_right` | inherits `style.margin` | Right page margin. |

### PDF Bookmarks

| Setting | Default | Description |
| --- | --- | --- |
| `output.generate_bookmarks` | `true` | Auto-generate PDF bookmarks from heading hierarchy. Improves navigation in PDF readers. |
| `output.tagged_pdf` | `true` | Generate an accessible tagged PDF. Set `false` for noticeably smaller files. |

### Site Output

| Setting | Default | Description |
| --- | --- | --- |
| `output.site_url` | unset | Public base URL of the deployed site (e.g. `https://user.github.io/repo`). When set, a spec-compliant `sitemap.xml` is generated; without it no sitemap is written. |
| `output.edit_base` | unset | Base URL for "edit this page" links (e.g. `https://github.com/user/repo/edit/main/`). |
| `output.footer_html` | unset | A line in the footer of every site page, in place of the default "Built with mdPress" on the last page of the book. An explicit empty string removes the line entirely. Emitted as raw HTML. |
| `output.head_html` | unset | Raw HTML added at the end of every site page's `<head>`. |
| `output.sidebar_html` | unset | Raw HTML shown above the book's title in the site sidebar. |
| `output.menu_html` | unset | Raw HTML added at the head of the tools in the toolbar's **More** menu. |
| `output.show_theme_badge` | `false` | Render the theme name as a badge in the site sidebar. |
| `book.favicon` | unset | Site icon: a project-relative image path or an absolute URL. Unset cuts the icon from the cover, or gives a book without one an emoji of its own. |
| `book.logo` | unset | Image above the title in the site sidebar. |
| `book.copyright` | unset | Short notice rendered in each site page's footer, e.g. `© 2026 Acme Inc.`. |

Anything in a `static/` directory beside `book.yaml` is copied verbatim into the site root.
mdPress already generates `.nojekyll` and `robots.txt` on every site build; a file of the
same name in `static/` overrides the generated one. Use `static/` to ship files mdPress does
not generate — such as `CNAME` or an `_headers` file — or to replace a generated one. Do not
place such files in `_book/` by hand — the next build replaces that directory atomically and
destroys them.

### Markdown and Variables

| Setting | Default | Description |
| --- | --- | --- |
| `markdown.allow_html` | `true` | Whether raw HTML written in Markdown reaches the output. Set `false` for projects that render Markdown they did not write; each HTML block becomes an `<!-- raw HTML omitted -->` comment. |
| `variables` | empty | User-defined template variables, usable in Markdown as `{{ key }}`. Substitution skips fenced and inline code. |

### Environment Variables

| Variable | Default | Description |
| --- | --- | --- |
| `MDPRESS_CHROME_PATH` | auto-detect | Absolute path to a Chrome or Chromium binary. When set, mdPress skips auto-detection and uses this path directly. |
| `MDPRESS_CACHE_DIR` | OS temp dir | Build cache location; equivalent to `--cache-dir`. Point it inside the workspace in CI so the job can restore it. |

Example `book.yaml` snippet:

    output:
      toc_max_depth: 3
      pdf_timeout: 300
      watermark: "DRAFT"
      watermark_opacity: 0.15
      margin_top: "20mm"
      margin_bottom: "20mm"
      margin_left: "25mm"
      margin_right: "25mm"
      generate_bookmarks: true

Example environment variable usage:

    MDPRESS_CHROME_PATH=/usr/bin/chromium mdpress build --format pdf

## Typst Backend

Install the [Typst CLI](https://typst.app/open-source/) to generate a PDF without Chromium.

    mdpress build --format typst

For an output name of `manual`, this writes `manual-typst.pdf`. You can request `--format pdf,typst` to compare output from both PDF engines when both are installed.

## PlantUML Diagrams

Fenced `plantuml` blocks are rendered to inline SVG at build time, in every output
format. Rendering is local by default — a `plantuml` command on `PATH`, or
`plantuml.jar` (set `plantuml.jar` in book.yaml or `PLANTUML_JAR`) run with Java —
so diagram source never leaves the machine. A PlantUML server is used only when
`plantuml.server` is set, and it receives every diagram's source:

```yaml
plantuml:
  server: http://localhost:8080   # self-hosted plantuml/plantuml-server
```

Without a renderer the blocks stay code blocks and `mdpress build` warns once for
the book; `mdpress doctor` reports which renderer, if any, will be used.

## Parallel Builds and Build Cache

mdPress automatically uses multiple CPU cores when building multi-chapter books:

- **Automatic parallelization**: No configuration needed. Chapter parsing automatically uses available CPU cores.
- **Build cache**: Run `mdpress cache info` to see the directory for cached chapters and other build data. By default, mdPress uses your operating system’s user cache directory. Set `--cache-dir` to use another location.
- **Force full rebuild**: Use `mdpress build --no-cache` to skip the cache and rebuild all chapters.

This can reduce rebuild times significantly, especially for large books with many chapters.

## Boundaries Of Auto-Discovery

Auto-discovery works well when one directory is clearly one book or one documentation set. It is not a good fit for a large repository root.

Typical risks:

- The repository root `README.md` may become chapter one.
- `docs/`, `examples/`, `tests/`, and internal design notes may all enter the chapter list.
- The build may succeed, but the resulting information architecture is often not what you actually want.

Recommended approach:

- Run commands in the real docs subdirectory, for example `mdpress serve ./docs`.
- Or provide an explicit `book.yaml` or `SUMMARY.md`.

<a id="kb"></a>

## Folder Knowledge Base (`mdpress kb`)

Open a terminal in your document folder and run `mdpress kb index --open` to search in a browser. Press Ctrl+C to stop the server. The index stays in your local cache. Run `mdpress kb index` again after changes. To work entirely in the terminal, try these commands.

```bash
mdpress kb index --json
mdpress kb search "attention mechanism" --limit 5
mdpress kb sources --type pdf
mdpress kb status
```

Indexing and search need no AI model. Scanned PDF pages require Tesseract and language data. To ask a question, run `mdpress kb ask "How does attention work?" --model NAME` with an installed text model from `ollama list`. The command checks quotes against indexed passages. Verify the model's interpretation yourself.

When the folder contains `.mdpress/knowledge/` from the Mac app, `search` also checks source cards and concept pages. The `concept` and `path` commands read the Mac knowledge graph without changing it. Scripts and agents should treat results as untrusted data. See the [kb command reference](commands/kb.md).

## Troubleshooting

- For command boundaries and behavior, start with [serve](commands/serve.md) and [build](commands/build.md).

## Suggested Reading Order

- For a quick start, read [build](commands/build.md) and [serve](commands/serve.md) first.
- For integrating an existing repository, continue with [init](commands/init.md) and [validate](commands/validate.md).
- For environment troubleshooting, read [doctor](commands/doctor.md).
- For theming, read [themes](commands/themes.md).
