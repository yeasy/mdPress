# mdPress Architecture

[中文说明](ARCHITECTURE_zh.md)

> Version: v0.21.0
> Updated: 2026-12-15

## 1. System Overview

mdPress is a CLI that turns Markdown books or long-form documentation into PDF, HTML, site, and ePub outputs. The overall architecture follows a pipeline model: content moves from source loading through parsing and post-processing into final output generation.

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
  ├─ import      Convert web pages, HTML files or EPUBs into a Markdown book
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
    main[main.go] --> cmd[cmd/]

    cmd --> |build/serve| config[internal/config]
    cmd --> |build/serve| markdown[internal/markdown]
    cmd --> |build/serve| theme[internal/theme]
    cmd --> |build/serve| cover[internal/cover]
    cmd --> |build/serve| toc_mod[internal/toc]
    cmd --> |build/serve| crossref[internal/crossref]
    cmd --> |build/serve| glossary[internal/glossary]
    cmd --> |build/serve| i18n[internal/i18n]
    cmd --> |build/serve| variables[internal/variables]
    cmd --> |build/serve| renderer_mod[internal/renderer]
    cmd --> |build| pdf_mod[internal/pdf]
    cmd --> |build/serve| output[internal/output]
    cmd --> |build/serve| linkrewrite[internal/linkrewrite]
    cmd --> |build| typst[internal/typst]
    cmd --> |build/serve| plugin_mod[internal/plugin]
    cmd --> |build/serve| source[internal/source]

    renderer_mod --> config
    renderer_mod --> theme

    variables --> config
    cover --> config

    config --> |ParseSummary| config

    cmd --> utils[pkg/utils]
    output --> utils

    subgraph External_Dependencies
        cobra[spf13/cobra]
        goldmark[yuin/goldmark]
        chromedp[chromedp/chromedp]
        yaml[gopkg.in/yaml.v3]
    end

    cmd --> cobra
    markdown --> goldmark
    pdf_mod --> chromedp
    config --> yaml
```

### 2.1 Layered Architecture

```mermaid
graph TB
    subgraph CLI_Layer
        cmd_build[cmd/build.go]
        cmd_serve[cmd/serve.go]
        cmd_init[cmd/init_cmd.go]
        cmd_themes[cmd/themes.go]
    end

    subgraph Core_Processing
        config_pkg[config - config management]
        markdown_pkg[markdown - parser engine]
        renderer_pkg[renderer - HTML assembly]
    end

    subgraph Feature_Modules
        cover_pkg[cover - cover generation]
        toc_pkg[toc - table of contents]
        crossref_pkg[crossref - cross references]
        glossary_pkg[glossary - glossary]
        i18n_pkg[i18n - multilingual support]
        variables_pkg[variables - template variables]
        theme_pkg[theme - theme system]
    end

    subgraph Output_Layer
        pdf_pkg[pdf - PDF generation]
        html_out[output/html - HTML output]
        epub_out[output/epub - ePub output]
        site_out[output/site - static site output]
    end

    subgraph Infrastructure
        utils_pkg[pkg/utils - files and images]
    end

    CLI_Layer --> Core_Processing
    CLI_Layer --> Feature_Modules
    CLI_Layer --> Output_Layer
    Core_Processing --> Feature_Modules
    Output_Layer --> Infrastructure
```

## 3. Module Responsibilities And Interfaces

### 3.1 `cmd/` - CLI Command Layer

| File | Responsibility |
| --- | --- |
| `root.go` | Cobra root command and global flags such as `--config` and `--verbose` |
| `project.go` | Resolve source, `--subdir`, `--branch`, `--config` and `--summary` into a loaded config (shared by `build` and `serve`) |
| `build.go` | Build command: flag handling and dispatch to the build run |
| `build_run.go` | Core build execution: assemble the book once, then render every requested format |
| `build_multilingual.go` | `LANGS.md` projects: per-language builds and the landing page |
| `language_switch.go` | Links the languages of a project: same-page switch, `hreflang`, redirect from the root |
| `build_orchestrator.go` | `buildOrchestrator` for concurrent chapter processing |
| `chapter_source.go` | Read, normalize, expand variables and parse one chapter (shared by build, serve and validate) |
| `chapter_pipeline.go` | Parallel chapter parsing and post-processing pipeline |
| `chapter_images.go` | Embed file-referenced images for self-contained outputs |
| `chapter_cache.go` | Chapter-level build caching |
| `chapter_title_checks.go` | Chapter numbering and title consistency checks |
| `site_output.go` | Map chapters onto site pages and output paths |
| `markdown_options.go` | Map `book.yaml` settings onto Markdown parser options |
| `markdown_scan.go` | Code-aware line scanning for the Markdown checks |
| `format_builders.go` | `formatBuilderRegistry` for output format dispatch |
| `serve.go` | Build the preview site and start the HTTP server |
| `init_cmd.go`, `init_chapters.go` | Scan a directory and generate a `book.yaml` skeleton |
| `quickstart.go` | Create a sample project and make it previewable immediately |
| `validate.go` | Validate `book.yaml` and related project structure |
| `validate_orphans.go` | Find Markdown files that no chapter list references |
| `validate_mermaid.go` | Mermaid render check for `validate`, using the build's renderer (`internal/mermaid`) |
| `themes.go` | List and show built-in themes |
| `themes_preview.go` | Generate visual theme preview images |
| `doctor.go` | Verify environment setup (Chromium, fonts, etc.) |
| `migrate.go` | Migrate from GitBook/HonKit configuration |
| `cache.go` | `mdpress cache info` / `cache clear` |
| `config_show.go`, `config_path.go` | `mdpress config show` and config-file resolution |
| `upgrade.go` | Self-upgrade to the latest release from GitHub |
| `navigation.go` | Navigation helpers for site output (prev/next) |
| `issues.go` | Project issue collection and reporting |
| `completion.go` | Shell completion script generation |
| `version.go` | Print version and build information |

Key functions:

- `executeBuild()` dispatches to `executeBuildForConfig()` per language
- `executeBuildForConfig()` runs the full render-and-output pipeline
- `buildOrchestrator.ProcessChapters()` for concurrent chapter parsing
- `executeServe()` as build-plus-server orchestration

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

Responsibility: file I/O, image downloading and base64 embedding, path resolution, and HTML escaping.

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
`cmd/chapter_plantuml.go` runs it in the chapter workers.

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

`cmd/chapter_mermaid.go` runs it in the chapter workers next to PlantUML; a block it cannot draw stays `<div class="mermaid">` for the client-side CDN loader.

### 3.18 `internal/server` - Development Server

Responsibility: provide file watching and live browser reloads for `mdpress serve`.

The `Server` type:

- Listens on a specified host and port
- Watches `.md`, `.yaml`, `.yml`, and `.css` files using `fsnotify`
- Injects live-reload JavaScript into HTML responses
- Maintains a WebSocket hub for push notifications to connected clients
- Debounces file changes (500ms) to avoid repeated rebuilds
- Supports CSS-only updates (reload stylesheets) vs. full page reloads
- Falls back to polling if `fsnotify` is unavailable

Reloads are triggered via WebSocket messages; the browser-side script listens for `{"type":"reload"}` and full-page navigation.

## 4. Data Flow

### 4.1 Build Command Flow

```mermaid
sequenceDiagram
    participant User
    participant CLI as cmd/build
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
  ├─ utils.ProcessImages()     -> resolve image paths / embed base64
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

The parsed-chapter cache (`cmd/chapter_cache.go`) lets an unchanged chapter skip parsing:

- Each entry holds a chapter's HTML, headings and diagnostics, keyed by its Markdown source, the parser options and a fingerprint of the mdpress binary (`rendererFingerprint`), so a renderer change never serves stale HTML.
- Entries live under the runtime cache root, are pruned after 14 days unused and capped at 512 MB in total.
- `mdpress cache` inspects or clears the cache; `--no-cache` (or `MDPRESS_DISABLE_CACHE`) bypasses it.

## 5. Implemented And Planned Architecture Extensions

> Sections 5.1 through 5.4 describe architecture that has been **implemented**. Section 5.5 describes plugin extension points that are now available.

### 5.1 Source Abstraction (Implemented)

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
- `cmd/build.go` and `cmd/serve.go` use `Source` for project retrieval
- `LocalSource` wraps filesystem behavior so existing flows remain compatible

### 5.2 Config Discovery Chain (Implemented)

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

### 5.3 Output Format Abstraction (Implemented)

All output formats are normalized behind the `formatBuilder` interface (in `cmd/format_builders.go`) with a `formatBuilderRegistry` for registration and dispatch. The build pipeline uses the registry instead of switch-case logic.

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

### 5.4 Server Module (Implemented)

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
    Watcher -->|debounce 500ms| Builder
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

Format builders run in parallel, so `cmd/build_run.go` serializes hook calls.
See the [plugin lifecycle guide](manual/en/plugins/lifecycle-hooks.md).

## 6. Refactoring Notes

### 6.1 Refactors Already Completed

#### 6.1.1 New Interface Files

- `internal/source/source.go` for `Source` and `LocalSource`
- `internal/plugin/plugin.go` for plugin interfaces and hook phases

#### 6.1.2 Interface Design Principles

1. Backward compatibility: new interfaces wrap existing behavior
2. Incremental migration: `cmd/build.go` can move gradually
3. Minimal interfaces: each interface exposes only required methods
4. Context propagation: long-running work should accept `context.Context`

### 6.2 Refactors Completed In v0.2.0

The following refactors from the original plan have been completed:

#### 6.2.1 Build Pipeline Split (Completed)

`buildOrchestrator` (`cmd/build_orchestrator.go`) and `chapterPipeline` (`cmd/chapter_pipeline.go`) now encapsulate the shared build workflow. Both `build` and `serve` delegate to these types:

```go
type buildOrchestrator struct {
    Config        *config.BookConfig
    Theme         *theme.Theme
    Parser        *markdown.Parser
    Gloss         *glossary.Glossary
    Logger        *slog.Logger
    PluginManager *plugin.Manager
}

func (o *buildOrchestrator) ProcessChapters(ctxOpts ...context.Context) (*chapterPipelineResult, error)
func (o *buildOrchestrator) LoadCustomCSS() string
```

#### 6.2.2 Duplicate Logic Removal (Completed)

`chapterPipeline` eliminated approximately 135 lines of duplicate chapter processing code between `build` and `serve`.

#### 6.2.3 Hard-Coded Values Extraction (Completed)

| Original Location | Change |
| --- | --- |
| PDF timeout | Moved to `OutputConfig.PDFTimeout` (default 120s) |
| Chrome path | Supports `MDPRESS_CHROME_PATH` environment variable |
| Mermaid CDN URL | Centralized in `pkg/utils/constants.go` as `MermaidCDNURL`; the same file is vendored in `internal/mermaid` for build-time rendering |

#### 6.2.4 Error Handling (Completed)

- `renderer.NewHTMLRenderer()` and `NewStandaloneHTMLRenderer()` now return `(*Type, error)` instead of calling `panic`
- `pkg/utils/escape.go` provides centralized `EscapeHTML()`, `EscapeXML()`, and `EscapeAttr()`

#### 6.2.5 Testability (Completed)

- `serveOptions` struct replaces global variables for serve configuration
- `internal/pdf/mock.go` provides `mockGenerator` for testing without Chromium
- `server.go` uses an independent `http.ServeMux`

### 6.3 Remaining Refactoring Opportunities

- `source/github.go`: add `GitLabSource` for broader Git hosting support
