# mdPress Architecture

[中文说明](ARCHITECTURE_zh.md)

> Version: v0.48.0
> Updated: 2027-01-01

## 1. System Overview

The Go core handles document import, local search, browser editing, and publishing on Windows, macOS, and Linux.

`internal/pdfimport` reads PDF pages with embedded PDFium WebAssembly and optionally calls local Tesseract for scans. The importer writes Markdown while `internal/kb` stores passages and page numbers in a local SQLite FTS5 index. Each folder has its own index. A refresh reuses passages by content digest and commits in one transaction. Browser search listens on loopback and serves no source files.

The macOS app hosts Live Preview and source editing in one local editor. A Markdown draft remains the document source. The editor changes the presentation around the caret using parsed source ranges, and the desktop session writes the draft to disk on save. Publishing uses the Go build pipeline below.

### 1.1 Core Pipeline

```
Source
  │
  ▼
Config Loading
  │  book.yaml / SUMMARY.md / auto-discovery
  ▼
Preprocessing
  │  variable expansion, language detection
  ▼
Markdown Parsing
  │  Goldmark AST -> HTML
  │  code highlighting, GFM extensions, footnotes
  ▼
Post-Processing
  │  image embedding / path resolution
  │  cross-reference resolution
  │  glossary highlighting
  │  GFM Alert / Mermaid conversion
  │  PlantUML local/server rendering
  ▼
Assembly
  │  cover + TOC + chapters -> full HTML
  │  theme CSS + custom CSS + print CSS
  ▼
Output
  ├─ PDF: Chromium headless -> printToPDF
  ├─ PDF (Typst): Typst CLI -> native PDF
  ├─ HTML: single-page document or multi-page site
  ├─ Site: multi-page static website
  └─ ePub 3: ZIP(OPF + NCX + XHTML + Navigation Document)
```

### 1.2 Command Structure

```
mdpress (root)
  ├─ build       Build PDF/HTML/ePub/site outputs
  ├─ serve       Start the local preview server
  ├─ init        Initialize a project skeleton
  ├─ quickstart  Create a sample project and preview it
  ├─ import      Convert web pages and local HTML, PDF or EPUB files into a Markdown book
  ├─ kb          Index folders, search passages, and ask a local model
  ├─ validate    Validate project configuration
  ├─ doctor      Verify environment setup
  ├─ migrate     Migrate from GitBook/HonKit
  ├─ config      Inspect the resolved configuration
  ├─ cache       Inspect or clear the runtime cache
  ├─ upgrade     Self-upgrade to the latest release
  ├─ completion  Generate shell completion scripts
  ├─ version     Print version information
  └─ themes      Inspect themes (list / show / preview)
```

## 2. Module Dependency Map

```mermaid
graph TD
    main[main.go] --> cmd[cmd]

    cmd --> build[internal/build]
    cmd --> server[internal/server]
    server --> kb[internal/kb]
    cmd --> kb
    cmd --> pdfimport[internal/pdfimport]
    kb --> pdfimport
    kb --> readerai[internal/readerai]
    cmd --> config[internal/config]

    build --> source[internal/source]
    build --> config
    build --> markdown[internal/markdown]
    build --> features[cover / toc / crossref / glossary / variables / i18n / theme / linkrewrite]
    build --> diagrams[internal/mermaid / internal/plantuml]
    build --> plugin[internal/plugin]
    build --> renderer[internal/renderer]
    build --> output[internal/output]
    build --> pdf[internal/pdf]
    build --> typst[internal/typst]
    build --> utils[pkg/utils]

    server --> config
    server --> markdown

    utils --> assets[internal/assets]
    output --> assets
    typst --> assets
```

`cmd` is the only package that imports `internal/build` and `internal/server`;
neither imports the other, and `internal/assets` imports nothing from mdPress.

### 2.1 Layers

| Layer | Packages | Role |
| --- | --- | --- |
| CLI | `cmd` | Cobra commands: flags, printing, wiring the preview server, desktop RPC |
| Research | `internal/kb`, `internal/pdfimport`, `internal/readerai` | Document extraction, passage search, and local Q&A with quotations |
| Build | `internal/build` | Source resolution, chapter pipeline, format dispatch |
| Content | `internal/config`, `internal/markdown`, `internal/crossref`, `internal/glossary`, `internal/variables`, `internal/toc`, `internal/cover`, `internal/i18n`, `internal/linkrewrite`, `internal/mermaid`, `internal/plantuml`, `internal/plugin` | Load the book and turn Markdown into chapter HTML |
| Output | `internal/renderer`, `internal/output`, `internal/pdf`, `internal/typst` | HTML assembly, site, EPUB, PDF |
| Preview | `internal/server` | HTTP, WebSocket reload, file watching, editor endpoints |
| Infrastructure | `pkg/utils`, `internal/assets`, `internal/source`, `internal/theme` | Files, images, sources, themes |

## 3. Module Responsibilities And Interfaces

### 3.1 `cmd/` - CLI Command Layer

`cmd` parses flags into the option types of `internal/build` and prints what
comes back. It keeps the commands that are not a build:

| File | Responsibility |
| --- | --- |
| `root.go` | Root command, global flags (`--config`, `--verbose`, `--quiet`), version info |
| `build.go` | `mdpress build`: flags → `build.Options`, then `build.Build` |
| `serve.go` | `mdpress serve`: open the project, build the preview with `build.BuildPreview`, start `internal/server` and connect its callbacks |
| `publish_check.go`, `publish_fix.go`, `chapter_retitle.go` | Callbacks the preview server calls for the publish check, its fixes and retitling |
| `validate.go`, `validate_mermaid.go` | `mdpress validate` |
| `doctor.go` | Environment check (Chromium, fonts, PlantUML, Typst) |
| `init_cmd.go`, `init_chapters.go`, `quickstart*.go`, `migrate.go`, `import*.go` | Create or convert projects |
| `themes.go`, `themes_preview.go`, `config_show.go`, `config_path.go`, `cache.go`, `kb.go`, `upgrade.go`, `completion.go`, `version.go` | Other commands |
| `desktop_*.go`, `project_graph.go`, `project_glossary.go` | Hidden subcommands the macOS app runs; their names, flags and JSON output are a contract with the app |

### 3.1a `internal/build` - Build Pipeline

Everything between a source and the written outputs: `mdpress build` and the
preview server's rebuilds run the same code.

| File | Responsibility |
| --- | --- |
| `build.go` | `Options`, `Build`, format names and parsing |
| `project.go` | `OpenProject`: resolve a path or Git URL, `--subdir`, `--config` and `--summary`; compute the `TrustPolicy` |
| `build_run.go` | Assemble the book once, then render every requested format |
| `language_config.go`, `build_multilingual.go`, `language_staging.go`, `language_switch.go`, `language_info.go` | `LANGS.md` projects: per-language builds, landing page, language switcher |
| `build_orchestrator.go` | Theme, parser, glossary and plugins for one build; runs the chapter pipeline |
| `chapter_source.go` | Read, normalize, expand variables and parse one chapter (`ChapterParser`, also used by `validate`) |
| `chapter_pipeline.go` | Parallel chapter parsing and post-processing |
| `chapter_images.go`, `chapter_mermaid.go`, `chapter_plantuml.go` | Images and diagrams inside the chapter workers |
| `chapter_cache.go` | Parsed-chapter cache |
| `math_cache.go` | Typeset formulas, shared by the site, HTML, PDF and ePub |
| `chapter_links.go`, `markdown_links.go`, `wikilinks.go` | Chapter link rewriting, link checks, wiki links |
| `chapter_title_checks.go`, `heading_numbers.go`, `navigation.go` | Title checks, heading numbers, site navigation |
| `format_builders.go` | `formatBuilder` registry: html, site, pdf, epub, typst |
| `site_output.go` | Map chapters to site pages and output paths |
| `site_staging.go` | Stage and install a site. Failed installs undo moves in reverse order. If a concurrent edit prevents recovery, keep the edited file and the backup and report its path. |
| `preview_site.go`, `preview_math.go` | `BuildPreview` for `serve` |
| `site_sources.go` | Refuse a site output that overlaps the book's sources |
| `site_exports.go` | Keep the other exports in a site's directory when it is rebuilt |
| `markdown_options.go`, `issues.go` | Parser options, issue reporting |

Main API:

```go
type Options struct { Source, Branch, SubDir, Summary string; Config ConfigFile;
    Trust TrustFlags; Run RunSettings; Formats, Output, Overlay, File string }
func Build(ctx context.Context, opts Options, logger *slog.Logger) error

func OpenProject(req ProjectRequest, logger *slog.Logger) (*Project, error)
func (p *Project) LoadConfig(ctx context.Context, req ProjectRequest, logger *slog.Logger) (*config.BookConfig, error)

type Resources struct { PDFBrowser *pdf.Browser; ReaderEditRanges bool; Trust TrustPolicy; Run RunSettings }
func BuildPreview(ctx context.Context, cfg *config.BookConfig, shared Resources,
    outputDir string, logger *slog.Logger, editable bool) (PreviewBuild, error)
```

`TrustPolicy` says what a book may run or render (its plugins and other
programs, raw HTML, files outside a cloned repository). `OpenProject`
computes it once from the source (local or remote) and `TrustFlags`
(`--allow-plugins`, `--allow-html`, `--no-plugins`). `RunSettings` carries
`--quiet`, `--verbose` and the plan-only and reading-preview switches, so the
package keeps no command-line globals.

### 3.1b `internal/assets` - Local File Resolution

`Resolve(root, chapterDir, src)` is the one rule for a file a chapter
references: `src` is relative to the chapter, rooted paths are refused, and
the result must stay inside `root` both as written and with symbolic links
followed. It returns `ErrRooted`, `ErrOutsideRoot` or `ErrNotFound`
otherwise. The chapter pipeline (`pkg/utils` image processing), the site
asset publisher, the EPUB packager and the Typst image rewriter all use it.
The chapter pipeline warns once per unresolved image, naming the chapter; the
formats resolve the same references again without repeating the warning.

An explicit outline or a chapter list in an alternate configuration limits the edition. Configuration reports, validation and builds share language discovery. The build and configuration report use the same output path calculation. A multilingual website is staged on the destination filesystem before installation. The review digest covers language names, order and relative source and destination paths, independent of the chosen output folder.

### 3.1c `internal/attachment` - Downloads and citations

`internal/config` resolves the active outline first. Review can list every missing entry. A build still requires the complete outline. Overlays validate only settings and preserve the outline diagnostics.

`internal/build` resolves the attachment choice for the selected formats. The manifest and website writer use `attachment.Selection` to interpret links and `attachment.Inventory` to group files by their on-disk spelling. A file used as both a citation and a download ships once. Both paths report a conflict before publishing an excluded page used for navigation. The two PDF engines share the check for local links and retain chapter jumps and public URLs.

### 3.2 `internal/config` - Config Management

Responsibility: load `book.yaml`, parse `SUMMARY.md`, and auto-detect `GLOSSARY.md` and `LANGS.md`.

Core types:

```go
type BookConfig struct {
    Book     BookMeta
    Chapters []ChapterDef
    Style    StyleConfig
    Output   OutputConfig
    Plugins  []PluginConfig
}

type ChapterDef struct {
    Title    string
    File     string
    Sections []ChapterDef
}
```

Key methods:

- `Load(path) -> (*BookConfig, error)` to load config and discover companion files
- `Validate() -> error` to check config completeness
- `ResolvePath(p) -> string` to resolve relative paths against the config directory
- `ParseSummary(path) -> ([]ChapterDef, error)` to parse GitBook-style `SUMMARY.md`

### 3.3 `internal/markdown` - Markdown Parsing Engine

Responsibility: convert Markdown to HTML using Goldmark with support for GFM, footnotes, syntax highlighting, and heading ID generation.

Core types:

```go
type Parser struct { ... }
type ParserOption func(*Parser)
type HeadingInfo struct {
    Level  int
    Text   string
    ID     string
    Line   int
    Column int
}
```

Key methods:

- `NewParser(opts...) -> *Parser`
- `Parse(content) -> (html, []HeadingInfo, error)`
- `postProcess(html) -> string` (package-level, unexported) for alert and Mermaid transformations

### 3.4 `internal/renderer` - HTML Assembler

Responsibility: combine cover, TOC, chapter HTML, and CSS into one complete HTML5 document.

Core types:

```go
type HTMLRenderer struct { ... }
type RenderParts struct {
    CoverHTML    string
    TOCHTML      string
    ChaptersHTML []ChapterHTML
    CustomCSS    string
}
```

Key method:

- `Render(parts) -> (string, error)`

### 3.5 `internal/pdf` - PDF Generator

Responsibility: convert HTML into PDF through a headless Chromium session.

Core types:

```go
type Generator struct { ... }
type GeneratorOption func(*Generator)
```

Key methods:

- `Generate(html, outputPath) -> error`
- `GenerateFromFile(htmlPath, outputPath) -> error`

### 3.6 `internal/output` - Output Generation

Responsibility: produce static sites and ePub outputs. (The single-file HTML document is rendered by `internal/renderer.StandaloneHTMLRenderer`.)

| Component | Responsibility |
| --- | --- |
| `SiteGenerator` | GitBook-style multi-page static site |
| `EpubGenerator` | ePub output |

The site's colors, text sizes, corners and durations are named once, in `internal/webassets/look.css`, light and dark. The preview server's styles, the Markdown editor (`desktop/macos/live-preview`, which carries a copy that `npm run build` makes) and the Mac app (`desktop/macos/ReaderLook.swift`) take theirs from it. `tests/look_test.go` refuses any other value, checks that the copies agree, and measures the contrast of text. The single-file HTML, the PDF and the ePub have palettes of their own.

### 3.7 `internal/cover` - Cover Generation

Responsibility: generate a cover page from book metadata, with either a cover image or a solid-color background.

### 3.8 `internal/toc` - Table Of Contents

Responsibility: build a hierarchical TOC tree from flattened heading lists and render it as nested HTML.

Algorithm: use a stack to build parent-child relationships from heading levels.

### 3.9 `internal/crossref` - Cross References

Responsibility: register figures, tables, and sections; replace `{{ref:id}}` placeholders; add figure and table captions automatically.

Numbering rules:

- Figures and tables increment in appearance order
- Sections use hierarchical numbering such as `1.2.3`

### 3.10 `internal/glossary` - Glossary

Responsibility: parse `GLOSSARY.md`, highlight glossary terms in HTML, attach tooltips, and render a glossary page.

### 3.11 `internal/variables` - Variable Expansion

Responsibility: expand template variables such as `{{ book.title }}` before Markdown parsing.

### 3.12 `internal/theme` - Theme System

Responsibility: manage built-in and custom themes and produce CSS.

Built-in themes:

- `technical`
- `elegant`
- `minimal`

### 3.13 `internal/i18n` - Multilingual Support

Responsibility: parse `LANGS.md` and detect multilingual projects.

### 3.14 `internal/linkrewrite` - Link Rewriting

Responsibility: rewrite Markdown `.md` links in HTML content to appropriate targets based on the output format.

Core types:

```go
type Mode string   // ModeSingle or ModeSite
type Target struct {
    ChapterID    string
    PageFilename string
}
```

Key functions:

- `RewriteLinks(html, currentFile, targets, mode) -> string` — rewrite all `.md` href attributes
- `NormalizePath(path) -> string` — normalize chapter file paths for consistent lookups

In single-page mode (`ModeSingle`), `.md` links become `#chapter-id` anchors. In site mode (`ModeSite`), they become page filenames like `ch_001.html`. Unresolved links are annotated with `data-mdpress-link="unresolved-markdown"`.

### 3.15 `pkg/utils` - Utility Helpers

Responsibility: file I/O, image processing (download, base64 embedding, path rewriting through `internal/assets`), and HTML escaping.

### 3.16 `internal/typst` - Typst PDF Generator

Responsibility: generate PDF files using the Typst command-line tool as an alternative to Chromium.

Typst is a markup-based PDF engine. The `Generator` type:

- Accepts Markdown or raw Typst content
- Converts Markdown to Typst syntax using `MarkdownToTypstConverter`
- Renders a Typst template with document metadata, page size, margins, and fonts
- Invokes `typst compile` to produce the final PDF

Configuration options:

```go
type Generator struct {
    timeout, pageSize, margins, fontFamily, fontSize, lineHeight, language, author, title, version, date
}
```

Advantages over Chromium: faster compilation, native PDF output, no browser dependency.

### 3.17 `internal/plantuml` - PlantUML Diagram Renderer

Responsibility: detect and render PlantUML code blocks in HTML to SVG.
`internal/build/chapter_plantuml.go` runs it in the chapter workers.

Rendering is private by default: a diagram is drawn by a local PlantUML
(`plantuml` on PATH, `plantuml.jar` in `book.yaml`, or `PLANTUML_JAR`). Its
source is sent to a server only when `plantuml.server` names one, and that URL
is checked against private and link-local addresses. With no renderer, each
block is published as a code block and `build`, `validate` and `doctor` print
one warning with the install hint.

The `Renderer` type:

- Searches HTML for `language-plantuml` code blocks
- Renders through the local backend, or the configured server (deflate + PlantUML's base64 alphabet)
- Sanitizes the SVG and caches it under the cache root's `plantuml/`
- Wraps each SVG in a div for styling

Key method: `RenderHTML(ctx, html) -> (string, error)` replaces all PlantUML blocks with SVG output.

### 3.17a `internal/mermaid` - Build-time Mermaid Renderer

Responsibility: draw Mermaid diagrams to inline SVG during the build.

- Vendors `mermaid.min.js` (byte-identical to the pinned `MermaidCDNURL`; a test checks it against `MermaidSRI`)
- Loads it into one headless Chrome tab per build (a tab of the shared PDF browser when there is one), with the network blocked
- Renders with `securityLevel: 'strict'`, `htmlLabels: false`, seeded randomness and no Gantt today marker, so output is reproducible
- Sanitizes with `utils.SanitizeSVG`, namespaces stray and repeated ids, sizes the root from its viewBox
- Caches in memory and under the cache root's `mermaid/`; Chrome starts only on the first uncached diagram

`internal/build/chapter_mermaid.go` runs it in the chapter workers next to PlantUML; a block it cannot draw stays `<div class="mermaid">` for the client-side CDN loader.

### 3.18 `internal/server` - Development Server

Responsibility: provide file watching and live browser reloads for `mdpress serve`.

The `Server` type:

- Listens on a specified host and port
- Watches `.md`, `.yaml`, `.yml`, and `.css` files using `fsnotify`
- Injects live-reload JavaScript into HTML responses
- Maintains a WebSocket hub for push notifications to connected clients
- Debounces file changes to avoid repeated rebuilds: 150ms while a single file changes, 500ms once there are more or a file is missing (`quietTime`)
- Supports CSS-only updates (reload stylesheets) vs. full page reloads
- Falls back to polling if `fsnotify` is unavailable

Reloads are triggered via WebSocket messages; the browser-side script listens for `{"type":"reload"}` and full-page navigation.

The server does not build books itself. `cmd/serve.go` sets its callbacks:
`BuildFunc` runs `build.BuildPreview`, `ReadOutline` and `AddOutlineChapter`
call `internal/config`, and `PublishCheck`, `ApplyPublishFix` and
`Editor.Retitle` call code in `cmd` shared with `validate` and the desktop
subcommands.

The first build of a preview is a draft (`build.PreviewDraft`): formulas and
diagrams that are not in the cache stay as source. The server completes a page
before it serves it (`SetFinisher`), the rest is completed in the background,
and an ordinary build, which then finds everything in the cache, replaces the
draft (`Rebuild`). Books with plugins, and builds without the cache, have no draft.

`Shelf` serves a folder of books at `/`. With `StandOn` it is served beside a
single book instead, below `/__mdpress_library/`. Books added from other folders
have IDs that begin with `~` and are listed in `shelves/` in the settings folder.

### 3.19 `desktop/` - Desktop Apps

Both desktop apps run the Go executable as their engine and do not reimplement
building or search.

| Directory | Platforms | Notes |
| --- | --- | --- |
| `desktop/macos` | macOS 13 and later | Native Swift app, shipped with every release. Calls the engine through hidden subcommands such as `desktop-*` |
| `desktop/app` | Windows, macOS, Linux | Experimental Electron app. The `desktop.yml` workflow builds its installers, which are not part of a release yet. Calls `kb`, `import`, `build` and `desktop-extract` |

- They share the CodeMirror editor in `desktop/macos/live-preview`. After changing it, rebuild and commit the bundle; CI compares the two.
- The renderer of `desktop/app` is sandboxed and limited to the API in `preload.cjs`. The main process owns file access and engine calls, and exports run without plugins or raw HTML.
- In `desktop/macos`, `LocalHistory.swift` keeps earlier versions of Markdown files in Application Support, one complete file per version. `MarkdownDraft.save` keeps what it replaces. For changes by other apps, the text comes from the previous in-memory search index, since the file on disk is already new. Standalone tests leave `LocalHistory.shared` unset, so they never write to the real history.
- The book reader loads its pages from `mdpress-book://` (`ReaderPages.swift`), because WebKit does not let a page opened from disk read another. The site script can then turn to another chapter by swapping the text, as on a published site. It first asks the app (`mdpressTurnPage`), which finishes an edit in the page and hands over the reader's place. When the app itself asks for the turn and nothing is being edited, it sends its answer along (`agreed`), and a chapter already fetched is swapped at once. A chapter with a script of its own still loads as a new page.
- A web view outlives the reader of one book (`ReaderWebPage.swift`). The next book opens in it, which saves starting a WebKit process, and `ReaderActions.openAhead` has its page loading before the window is arranged around it. Without another book the web view goes after three seconds. `Workspace.OpeningPages` fetches the saved preview first, so that the window changes once, from book to book.
- On a turn to the start of a chapter, `site.js` gives the block after the first screens the class `page-rest`, which hides it and all that follow, so that they need neither styles nor layout before the first frame is drawn. Code that goes to a place in a chapter just shown calls `mdpress.showWholeChapter()` first.
- The chapters before and after the one on screen, and one whose link is pointed at, are parsed in a `<template>` ahead of time, with the words of their first screens already marked (`preparePage`, `mdpress.preparePhrases`). Only the last three are kept. Such a page must end up the same as one that was not prepared, which `TestSitePreparedChapterIsTheSamePage` checks.
- `site.js` and the Markdown editor measure 48 characters with a hidden `.prose-ruler`, because no CSS unit tells the width of the system font's ideographs. Where they are wider than 1em, `--reader-character` widens the column.
- After a save, the reader keeps its page: `window.__mdpressShowRebuilt` puts in only the blocks that changed. When a style, picture or other file of the book changed, or the chapter is gone, the app opens a new reader instead (`ReaderPages.sharesFiles`).
- `drafts.cjs` keeps unsaved text in the user data folder, one file per session, and removes it after a save or discard. A restored draft keeps the version of its original file, so an outside edit still reports a conflict.

## 4. Data Flow

### 4.1 Build Command Flow

```mermaid
sequenceDiagram
    participant User
    participant CLI as internal/build
    participant Config as config
    participant Parser as markdown
    participant Proc as post-processing
    participant Renderer as renderer
    participant Out as output

    User->>CLI: mdpress build
    CLI->>Config: Load(book.yaml)
    Config-->>CLI: BookConfig

    loop each chapter
        CLI->>CLI: ReadFile(chapter.md)
        CLI->>CLI: variables.Expand()
        CLI->>Parser: Parse(markdown)
        Parser-->>CLI: HTML + Headings
        CLI->>Proc: ProcessImages()
        CLI->>Proc: crossref.ProcessHTML()
        CLI->>Proc: glossary.ProcessHTML()
    end

    CLI->>CLI: cover.RenderHTML()
    CLI->>CLI: toc.Generate() + RenderHTML()
    CLI->>Renderer: Render(parts)
    Renderer-->>CLI: Full HTML

    alt PDF
        CLI->>Out: pdf.Generate(html)
    end
    alt HTML
        CLI->>Out: html.Generate(html)
    end
    alt ePub
        CLI->>Out: epub.Generate(chapters)
    end
```

### 4.2 Chapter Processing Flow

```
chapter.md (raw Markdown)
  │
  ├─ variables.Expand()        -> replace {{book.title}} and similar variables
  │
  ├─ parser.Parse()            -> HTML + HeadingInfo[]
  │
  ├─ utils.ProcessImages()     -> resolve image paths (assets.Resolve) / embed base64;
  │                               warn once per unresolved image
  │
  ├─ crossref.RegisterSection()
  ├─ crossref.ProcessHTML()    -> replace {{ref:id}} with numbered links
  ├─ crossref.AddCaptions()    -> add figcaption / caption
  │
  └─ glossary.ProcessHTML()    -> term highlighting + tooltip
      │
      ▼
  ChapterHTML { Title, ID, Content }
```

### 4.3 Parallel Chapter Processing

`parseChaptersParallel()` starts at most eight workers, bounded by the chapter count. By default it uses the CPU count. A negative `MaxConcurrency` selects sequential parsing.

Workers share a parser but keep per-document state separate. Each worker claims the next index under a lock and writes directly to that slot, preserving chapter order for the table of contents and assembly. After the first error or recovered panic, workers stop claiming chapters. The pipeline waits for active workers and returns a cancellation error first if the context was canceled.

### 4.4 Incremental Builds

The parsed-chapter cache (`internal/build/chapter_cache.go`) lets an unchanged chapter skip parsing:

- Each entry holds a chapter's HTML, headings and diagnostics, keyed by its Markdown source, the parser options and a fingerprint of the mdpress binary (`rendererFingerprint`), so a renderer change never serves stale HTML.
- Entries live under the runtime cache root, are pruned after 14 days unused and capped at 512 MB in total.
- Typeset formulas (`math_cache.go`) share this directory and its limits. Their key is the formulas and `katex.OutputVersion`, not the executable, so they outlive an update of mdPress.
- The Mac app keeps the last preview of each book under `reader-previews/` (`desktop/macos/SavedPreview.swift`) and shows it before anything is built. The key is the book's folder, the engine and the interface language. A digest of the size, dates and identity of every file the pages can depend on then decides, in the background, whether they still stand. A file changed while the engine ran, a link to a folder outside the project, a remote image that did not download or a diagram that was not drawn (`provisional` in `reader-contents.json`) all mean a new build. Limits: 20 books, 30 days, 512 MB.
- The Mac app asks `desktop-library --names-only` whether a folder is a shelf of books before it scans the folder, in parallel with fetching a saved preview. A folder with a book file of its own is not asked about. `BookShelf.swift` holds the last listing of each shelf as JSON in the app's caches, shows it at once and reads it again in the background. The rules for what is a book are in `internal/library` alone, so that the app and `serve` agree.
- The indexes behind the Book Assistant (`BookPassageIndex`) and Section Relations (`BookSectionGraph`) are files beside a preview's pages, read through `mmap` so they add almost nothing to the app's memory (`desktop/macos/BookIndexFile.swift`). Each is bound to the digest of `search-index.json`, checked against its own checksum when opened, and kept with the saved preview. After a save, sections whose title and text are unchanged take their word counts from the previous index; the result is byte for byte what a new build makes (`tests/macos/BookIndexWorkflows.swift`). Raise `BookIndexFile.format` when the layout or the way text is split into words changes.
- When a Mac app preview replaces another (`MDPRESS_PREVIOUS_PREVIEW`), pages that would come out the same are taken from it (`internal/output/page_reuse.go`). `reader-pages.json` in the preview records what each page was made from: a key for everything pages share, the chapter's text, and the images it shows, which are read again every time. A new title or setting changes the shared key, so every page is made again; so are pages with downloads or inline images, and always the first page. Anything a page newly depends on must be part of a key: `TestPreviewAfterEditsMatchesAFreshOne` edits a book at random and compares each preview, byte by byte, with one built from nothing. `serve` does the same, but keeps the records in memory (`PageMemory`, one for each language in `PreviewMemory`), because people publish the site it writes. A page gets its links to the other languages after it is made, so its record holds a key for them too. If the links of a page that was taken over are no longer the same, all languages are made again.
- `mdpress cache` inspects or clears the cache; `--no-cache` (or `MDPRESS_DISABLE_CACHE`) bypasses it.

## 5. Extension Points

### 5.1 Source Abstraction

The `Source` interface abstracts "where content comes from" so mdPress can read from local filesystems, GitHub repositories, and future providers.

Interface:

```go
// Source defines a unified abstraction for content sources.
// Prepare returns a local directory path containing the content.
type Source interface {
    Prepare() (string, error)
    Cleanup() error
    Type() string
}
```

Class diagram:

```mermaid
classDiagram
    class Source {
        <<interface>>
        +Prepare() (string, error)
        +Cleanup() error
        +Type() string
    }

    class LocalSource {
        -path string
        -opts Options
        +Prepare() (string, error)
        +Cleanup() error
        +Type() string
    }

    class GitHubSource {
        -owner string
        -repo string
        -tempDir string
        -opts Options
        +Prepare() (string, error)
        +Cleanup() error
        +Type() string
    }

    Source <|.. LocalSource
    Source <|.. GitHubSource
```

Current implementations:

- `LocalSource` (implemented)
- `GitHubSource` (implemented, supports `GITHUB_TOKEN` for private repos)
- `GitLabSource` (future extension)
- `URLSource` (future extension)

Integration:

- `source.Detect()` selects a `Source` implementation based on the input URL or path
- `build.OpenProject` uses `Source` for project retrieval, for both `build` and `serve`
- `LocalSource` wraps filesystem behavior so existing flows remain compatible

### 5.2 Config Discovery Chain

Priority:

```
1. book.yaml with explicit chapters              ← Highest priority
   │ (if chapters is empty)
   ▼
2. book.json (GitBook compatibility)             ← Converted to book.yaml format
   │ (if book.json does not exist)
   ▼
3. SUMMARY.md in the same directory              ← GitBook compatible
   │ (if SUMMARY.md does not exist)
   ▼
4. Automatic scanning of *.md files              ← Zero-config experience
   by directory structure + filename order
   uses README.md as first chapter if present
   excludes: SUMMARY.md, GLOSSARY.md, LANGS.md
```

Design:

The `Discover()` function in `internal/config/discover.go` implements a priority-based
discovery chain with inline logic:

```go
func Discover(ctx context.Context, dir string) (*BookConfig, error)
```

Discovery priority:

1. `book.yaml` / `book.json` — loads explicit configuration
2. `SUMMARY.md` — parses GitBook-compatible summary
3. Auto-discover — scans Markdown files by directory structure

### 5.3 Output Format Abstraction

All output formats are normalized behind the `formatBuilder` interface (in `internal/build/format_builders.go`) with a `formatBuilderRegistry` for registration and dispatch. The build pipeline uses the registry instead of switch-case logic.

Interface:

```go
type formatBuilder interface {
    Name() string
    Build(ctx *buildContext, baseName string) error
}
```

Mappings:

| Implementation | Existing Code |
| --- | --- |
| `pdfBuilder` | `internal/pdf.Generator` |
| `htmlBuilder` | `internal/renderer.StandaloneHTMLRenderer` |
| `siteBuilder` | `internal/output.SiteGenerator` |
| `epubBuilder` | `internal/output.EpubGenerator` |
| `typstBuilder` | `internal/typst.Generator` |

The `formatBuilderRegistry` is created at startup with all built-in builders pre-registered:

```go
type formatBuilderRegistry struct {
    builders map[string]formatBuilder
}
```

### 5.4 Server Module

The development server provides file watching and browser reload for `serve`.

Architecture diagram:

```mermaid
graph LR
    subgraph serve command
        Watcher[fsnotify file watching]
        Builder[incremental builder]
        Server[HTTP Server]
        WS[WebSocket Hub]
    end

    FS[file system *.md] -->|file changes| Watcher
    Watcher -->|debounce| Builder
    Builder -->|rebuild| Server
    Builder -->|notify| WS
    WS -->|reload message| Browser[browser]
    Browser -->|HTTP request| Server
    Browser -->|WS connection| WS
```

Key components:

```go
// Server is the development server with live reload.
type Server struct {
    Host      string
    Port      int
    WatchDir  string
    OutputDir string
    AutoOpen  bool
    BuildFunc func() error

    clients   map[*wsClient]struct{}
    clientsMu sync.RWMutex
    logger    *slog.Logger
    upgrader  websocket.Upgrader

    // Debounce state for file-change rebuilds.
    debounceTimer *time.Timer
    debounceMu    sync.Mutex
}

// wsClient wraps a single WebSocket connection with a dedicated write lock.
type wsClient struct {
    conn    *websocket.Conn
    writeMu sync.Mutex
}
```

The server performs:

1. Reuses the existing site build for the initial render
2. Watches `.md`, `.yaml`, `.yml`, and `.css` files with `fsnotify`
3. Injects WebSocket client code into generated HTML via middleware
4. Debounces file change events and triggers rebuilds
5. Broadcasts reload messages to connected WebSocket clients

### 5.5 Plugin Extension Points

External plugins are executables declared in `book.yaml` (`internal/plugin`).
mdPress probes each with `--mdpress-info` / `--mdpress-hooks`, then sends one
JSON request per hook on stdin. A remote project's plugins run only with
`--allow-plugins`. Errors warn and never abort the build; a failed phase keeps
its original content.

```mermaid
graph TD
    BeforeBuild[before_build - config loaded]
    AfterParse[after_parse - per chapter HTML]
    BeforeRender[before_render - cover HTML]
    AfterRender[after_render - html / pdf document]
    AfterBuild[after_build - per written format]

    BeforeBuild --> AfterParse
    AfterParse --> BeforeRender
    BeforeRender --> AfterRender
    AfterRender --> AfterBuild
```

| Phase | Fires | Content | Returned content |
| --- | --- | --- | --- |
| `before_build` | once per build | empty | ignored |
| `after_parse` | per chapter (also on every `serve` rebuild) | chapter HTML | replaces the chapter |
| `before_render` | once per build | cover HTML | replaces the cover |
| `after_render` | once per `html` / `pdf` output | complete document, `output_format` set | written or printed |
| `after_build` | once per written format | `output_format`, `output_path` set | ignored |
| `before_serve` | once, before `serve` accepts requests | empty | ignored |
| `after_serve` | once, when `serve` stops | empty | ignored |

Format builders run in parallel, so `internal/build/build_run.go` serializes hook calls.
See the [plugin lifecycle guide](manual/en/plugins/lifecycle-hooks.md).

## 6. Design Rules

- `cmd` parses and prints; build logic lives in `internal/build`, which never imports `cmd` or `internal/server`.
- Builds receive their settings (`Options`, `Resources`, `TrustPolicy`, `RunSettings`) as values rather than package globals, so a build depends only on what its caller passes in.
- A local file a chapter references is resolved only through `internal/assets`; each problem is reported once, by the chapter pipeline.
- Long-running work takes a `context.Context`.
- The hidden `desktop-*` subcommands are the macOS app's interface: keep their names, flags and JSON output stable.

Open items:

- `internal/server` still reaches build and validation code through callbacks set by `cmd/serve.go`.
- `internal/source`: a `GitLabSource` would broaden Git hosting support.
