# mdPress 架构设计文档

[English](ARCHITECTURE.md)

> 版本: v0.47.1
> 更新日期: 2027-01-01

## 1. 系统架构总览

mdPress 的 Go 核心负责资料导入、本地检索、浏览器编辑和多格式发布。Windows、macOS 和 Linux 共用同一套命令行实现。

`internal/pdfimport` 用内嵌的 PDFium WebAssembly 模块按页读取 PDF，可调用本机 Tesseract 识别扫描页。`import` 把结果写成 Markdown，`internal/kb` 则将段落和页码存入本机 SQLite FTS5 索引。每个资料目录有独立索引，刷新时按内容摘要复用已有段落，在单个事务中提交。浏览器搜索服务只监听本机回环地址，不提供文件下载。

macOS 桌面版的实时预览和源码模式共享一个本地编辑器，以 Markdown 草稿作为文档来源。编辑器根据语法解析得到的源码范围调整光标周围的排版，保存时由桌面会话将草稿写回文件。发布使用下文的 Go 构建流程。

### 1.1 核心 Pipeline

```
输入源 (Source)
  │
  ▼
配置加载 (Config)
  │  book.yaml / SUMMARY.md / 自动发现
  ▼
预处理 (Preprocessing)
  │  变量展开、多语言检测
  ▼
Markdown 解析 (Parser)
  │  Goldmark AST → HTML
  │  代码高亮、GFM 扩展、脚注
  ▼
后处理 (PostProcessing)
  │  图片处理（base64 嵌入/路径解析）
  │  交叉引用解析（{{ref:id}} → 编号）
  │  术语表高亮（tooltip 注释）
  │  GFM Alert / Mermaid / PlantUML 转换
  ▼
组装 (Assembly)
  │  封面 + 目录 + 章节 → 完整 HTML
  │  主题 CSS + 自定义 CSS + 打印 CSS
  ▼
输出 (Output)
  ├─ PDF (Chromium):  Chromium headless → printToPDF
  ├─ PDF (Typst): Typst 命令行 → 原生 PDF
  ├─ HTML: 单页 HTML 文档
  ├─ Site: 多页静态站点
  └─ ePub 3: ZIP(OPF + NCX + XHTML + Navigation Document)
```

### 1.2 命令结构

```
mdpress (root)
  ├─ build       构建 PDF/HTML/ePub/Site 输出
  ├─ serve       启动本地预览服务器
  ├─ init        初始化项目骨架
  ├─ quickstart  创建示例项目并立即构建
  ├─ import      把网页和本地 HTML、PDF、EPUB 文件转成 Markdown 书稿
  ├─ kb          为资料文件夹建立索引、检索段落、向本地模型提问
  ├─ validate    验证项目配置
  ├─ doctor      验证环境设置
  ├─ migrate     从 GitBook/HonKit 迁移
  ├─ config      查看解析后的配置
  ├─ cache       查看或清理运行时缓存
  ├─ upgrade     自升级到最新版本
  ├─ completion  生成 shell 补全脚本
  ├─ version     打印版本信息
  └─ themes      查看主题（list / show / preview）
```

## 2. 模块依赖关系图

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

只有 `cmd` 导入 `internal/build` 与 `internal/server`，二者互不导入；`internal/assets` 不依赖 mdPress 的任何包。

### 2.1 分层

| 层 | 包 | 作用 |
|----|----|------|
| CLI | `cmd` | Cobra 命令：解析 flag、打印结果、连接预览服务器、桌面端 RPC |
| 资料 | `internal/kb`、`internal/pdfimport`、`internal/readerai` | 文档提取、段落检索、带引文的本地问答 |
| 构建 | `internal/build` | 解析源、章节流水线、格式分发 |
| 内容 | `internal/config`、`internal/markdown`、`internal/crossref`、`internal/glossary`、`internal/variables`、`internal/toc`、`internal/cover`、`internal/i18n`、`internal/linkrewrite`、`internal/mermaid`、`internal/plantuml`、`internal/plugin` | 加载图书，把 Markdown 转为章节 HTML |
| 输出 | `internal/renderer`、`internal/output`、`internal/pdf`、`internal/typst` | HTML 组装、站点、EPUB、PDF |
| 预览 | `internal/server` | HTTP、WebSocket 刷新、文件监听、编辑器接口 |
| 基础设施 | `pkg/utils`、`internal/assets`、`internal/source`、`internal/theme` | 文件、图片、内容源、主题 |

## 3. 各模块职责和接口定义

### 3.1 cmd/ — CLI 命令层

`cmd` 把 flag 解析为 `internal/build` 的选项类型并打印结果，同时保留与构建无关的命令：

| 文件 | 职责 |
|------|------|
| `root.go` | 根命令、全局 flag（`--config`、`--verbose`、`--quiet`）、版本信息 |
| `build.go` | `mdpress build`：flag → `build.Options`，再调用 `build.Build` |
| `serve.go` | `mdpress serve`：打开项目，用 `build.BuildPreview` 构建预览，启动 `internal/server` 并设置其回调 |
| `publish_check.go`、`publish_fix.go`、`chapter_retitle.go` | 预览服务器调用的发布检查、修复与改标题回调 |
| `validate.go`、`validate_mermaid.go` | `mdpress validate` |
| `doctor.go` | 环境检查（Chromium、字体、PlantUML、Typst） |
| `init_cmd.go`、`init_chapters.go`、`quickstart*.go`、`migrate.go`、`import*.go` | 创建或转换项目 |
| `themes.go`、`themes_preview.go`、`config_show.go`、`config_path.go`、`cache.go`、`kb.go`、`upgrade.go`、`completion.go`、`version.go` | 其他命令 |
| `desktop_*.go`、`project_graph.go`、`project_glossary.go` | macOS 应用调用的隐藏子命令；其名称、flag 与 JSON 输出是与应用的约定 |

### 3.1a internal/build — 构建流水线

从源到写出各格式之间的全部工作；`mdpress build` 与预览服务器的重建运行同一套代码。

| 文件 | 职责 |
|------|------|
| `build.go` | `Options`、`Build`、格式名称与解析 |
| `project.go` | `OpenProject`：解析路径或 Git URL、`--subdir`、`--config`、`--summary`，计算 `TrustPolicy` |
| `build_run.go` | 一次组装全书，再渲染所有请求的格式 |
| `language_config.go`、`build_multilingual.go`、`language_staging.go`、`language_switch.go`、`language_info.go` | `LANGS.md` 多语言项目：逐语言构建、落地页、语言切换 |
| `build_orchestrator.go` | 一次构建的主题、解析器、术语表与插件；运行章节流水线 |
| `chapter_source.go` | 读取、规范化、展开变量并解析单个章节（`ChapterParser`，`validate` 也使用） |
| `chapter_pipeline.go` | 并行章节解析与后处理 |
| `chapter_images.go`、`chapter_mermaid.go`、`chapter_plantuml.go` | 章节工作协程中的图片与图表处理 |
| `chapter_cache.go` | 解析后章节缓存 |
| `math_cache.go` | 排好的公式，网站、HTML、PDF 和 ePub 共用 |
| `chapter_links.go`、`markdown_links.go`、`wikilinks.go` | 章节链接改写、链接检查、wiki 链接 |
| `chapter_title_checks.go`、`heading_numbers.go`、`navigation.go` | 标题检查、标题编号、站点导航 |
| `format_builders.go` | `formatBuilder` 注册表：html、site、pdf、epub、typst |
| `site_output.go` | 章节到站点页面与输出路径的映射 |
| `site_staging.go` | 暂存和替换站点。失败时逆序撤销已完成的移动，若文件在此期间被改写，则保留当前文件和旧版备份，报告恢复路径 |
| `preview_site.go`、`preview_math.go` | 供 `serve` 使用的 `BuildPreview` |
| `site_sources.go` | 拒绝与书稿源文件重叠的站点输出目录 |
| `site_exports.go` | 重建站点时保留同目录中的其他导出文件 |
| `markdown_options.go`、`issues.go` | 解析选项、问题报告 |

**主要 API：**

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

`TrustPolicy` 描述图书可以运行或渲染什么（其插件和其他程序、原始 HTML、克隆仓库之外的文件）。`OpenProject` 根据源（本地或远程）和 `TrustFlags`（`--allow-plugins`、`--allow-html`、`--no-plugins`）一次性算出它。`RunSettings` 携带 `--quiet`、`--verbose` 以及仅规划和阅读预览开关，因此该包不保留命令行全局变量。

### 3.1b internal/assets — 本地文件解析

`Resolve(root, chapterDir, src)` 是章节引用本地文件的唯一规则：`src` 相对于章节所在目录，拒绝根路径，结果无论按字面还是跟随符号链接都必须位于 `root` 之内；否则返回 `ErrRooted`、`ErrOutsideRoot` 或 `ErrNotFound`。章节流水线（`pkg/utils` 图片处理）、站点资源发布、EPUB 打包与 Typst 图片改写都使用它。章节流水线对每张无法解析的图片只警告一次并注明章节；各格式再次解析同一引用时不再重复警告。

显式目录和另选配置中的章节限定本次成书范围。多语言项目的配置查看、校验与发布共用语言目录解析和输出路径计算。整站先在同一文件系统暂存，所有语言及导航生成成功后才替换旧站。预检摘要包含语言名称、顺序、源目录和发布相对路径，不绑定保存位置。

### 3.1c internal/attachment — 附件与出处

`internal/config` 先确定本次使用的目录。清单预检可逐项报告失效条目，实际构建仍要求章节齐全。叠加配置只校验可改动的设置，保留目录诊断。

`internal/build` 根据成品格式确定附件选项。命令行清单和站点生成器都用 `attachment.Selection` 解析链接，按磁盘上的实际文件名汇总到 `attachment.Inventory`。同一原件既有引用又有下载链接时，只需附一份。若某网页既被排除又是导航目标，生成前报告冲突。两种 PDF 引擎共用本机链接判定，保留书内跳转和外部网址。

### 3.2 internal/config — 配置管理

**职责：** 加载 book.yaml，解析 SUMMARY.md，自动检测 GLOSSARY.md / LANGS.md。

**核心类型：**
```go
type BookConfig struct {     // 顶层配置
    Book     BookMeta         // 书籍元数据
    Chapters []ChapterDef     // 章节定义（支持嵌套）
    Style    StyleConfig      // 样式配置
    Output   OutputConfig     // 输出配置
    Plugins  []PluginConfig   // 插件配置
}

type ChapterDef struct {     // 章节定义
    Title    string
    File     string
    Sections []ChapterDef     // 嵌套子章节
}
```

**关键方法：**
- `Load(path) → (*BookConfig, error)` — 加载配置，自动发现辅助文件
- `Validate() → error` — 校验配置完整性
- `ResolvePath(p) → string` — 基于配置目录解析相对路径
- `ParseSummary(path) → ([]ChapterDef, error)` — 解析 SUMMARY.md

### 3.3 internal/markdown — Markdown 解析引擎

**职责：** 基于 Goldmark 的 Markdown → HTML 转换，支持 GFM、脚注、代码高亮、heading ID 生成。

**核心类型：**
```go
type Parser struct { ... }           // Markdown 解析器
type ParserOption func(*Parser)      // 函数式选项
type HeadingInfo struct {            // 标题信息
    Level  int
    Text   string
    ID     string
    Line   int
    Column int
}
```

**关键方法：**
- `NewParser(opts...) → *Parser` — 创建解析器
- `Parse(content) → (html, []HeadingInfo, error)` — 解析 Markdown
- `postProcess(html) → string`（包级未导出函数）— GFM Alert / Mermaid 后处理

### 3.4 internal/renderer — HTML 组装器

**职责：** 将封面、目录、章节等部件组装成完整的 HTML5 文档。

**核心类型：**
```go
type HTMLRenderer struct { ... }
type RenderParts struct {
    CoverHTML    string
    TOCHTML      string
    ChaptersHTML []ChapterHTML
    CustomCSS    string
}
```

**关键方法：**
- `Render(parts) → (string, error)` — 组装完整 HTML

### 3.5 internal/pdf — PDF 生成器

**职责：** 通过 Chromium headless 浏览器将 HTML 转换为 PDF。

**核心类型：**
```go
type Generator struct { ... }
type GeneratorOption func(*Generator)
```

**关键方法：**
- `Generate(html, outputPath) → error` — HTML 字符串 → PDF 文件
- `GenerateFromFile(htmlPath, outputPath) → error` — HTML 文件 → PDF 文件

### 3.6 internal/output — 输出格式生成

**职责：** 生成 HTML 静态站点和 ePub 电子书。（单文件 HTML 由 `internal/renderer.StandaloneHTMLRenderer` 渲染。）

| 组件 | 职责 |
|------|------|
| `SiteGenerator` | Gitbook 风格多页静态站点 |
| `EpubGenerator` | ePub 3 电子书 |

网站的颜色、字号、圆角和动画时长只在 `internal/webassets/look.css` 中定义一次，深浅各一套。预览服务器的样式、Markdown 编辑器（`desktop/macos/live-preview`，其中的副本由 `npm run build` 生成）和 Mac 应用（`desktop/macos/ReaderLook.swift`）都取自这里。`tests/look_test.go` 不允许出现其他数值，并核对各处副本是否一致、文字对比度是否足够。单文件 HTML、PDF 和 ePub 使用各自的配色。

### 3.7 internal/cover — 封面生成

**职责：** 根据书籍元数据生成 HTML 封面页，支持封面图片或纯色背景。

### 3.8 internal/toc — 目录生成

**职责：** 从扁平的 heading 列表构建层级目录树，渲染为嵌套的 HTML 列表。

**算法：** 使用栈（stack）结构按 heading level 构建父子关系树。

### 3.9 internal/crossref — 交叉引用

**职责：** 注册图表/表格/章节引用，替换 `{{ref:id}}` 占位符，自动添加 figcaption / caption。

**编号规则：** 图表和表格按出现顺序递增编号；章节使用层级编号（如 1.2.3）。

### 3.10 internal/glossary — 术语表

**职责：** 解析 GLOSSARY.md，在 HTML 中高亮术语并添加 tooltip，渲染术语表页面。

### 3.11 internal/variables — 变量替换

**职责：** 在 Markdown 解析前展开 `{{ book.title }}` 等模板变量。

### 3.12 internal/theme — 主题系统

**职责：** 管理内置和自定义主题，提供 CSS 生成。

**内置主题：** technical（技术文档）、elegant（文艺风格）、minimal（极简设计）

### 3.13 internal/i18n — 多语言支持

**职责：** 解析 LANGS.md，检测多语言项目。

### 3.14 internal/linkrewrite — 链接重写

**职责：** 根据输出格式将 HTML 中的 Markdown `.md` 链接重写为对应目标。

**核心类型：**
```go
type Mode string   // ModeSingle 或 ModeSite
type Target struct {
    ChapterID    string    // 章节锚点 ID
    PageFilename string    // 站点模式下的页面文件名
}
```

**关键函数：**
- `RewriteLinks(html, currentFile, targets, mode) → string` — 重写所有 `.md` href 属性
- `NormalizePath(path) → string` — 规范化章节文件路径以确保查找一致性

在单页模式（`ModeSingle`）下，`.md` 链接变为 `#chapter-id` 锚点。在站点模式（`ModeSite`）下，变为 `ch_001.html` 等页面文件名。未解析的链接会被标注 `data-mdpress-link="unresolved-markdown"` 属性。

### 3.15 pkg/utils — 工具函数

**职责：** 文件 I/O、图片处理（下载、base64 嵌入、经 `internal/assets` 解析路径）、HTML 转义。

### 3.16 internal/typst — Typst PDF 生成

**职责：** 通过 Typst 命令行工具将 Markdown 或中间格式转换为原生 PDF。

Typst 是基于标记语言的 PDF 引擎。`Generator` 类型：

- 接受 Markdown 或原始 Typst 内容
- 使用 `MarkdownToTypstConverter` 将 Markdown 转换为 Typst 语法
- 使用文档元数据、页面尺寸、边距和字体渲染 Typst 模板
- 调用 `typst compile` 生成最终 PDF

配置选项：

```go
type Generator struct {
    timeout, pageSize, margins, fontFamily, fontSize, lineHeight, language, author, title, version, date
}
```

相比 Chromium 的优势：编译更快、原生 PDF 输出、无浏览器依赖。

### 3.17 internal/plantuml — PlantUML 处理

**职责：** 在 HTML 中检测 PlantUML 代码块并渲染成 SVG。由 `internal/build/chapter_plantuml.go` 在章节工作协程中调用。

默认私密渲染：图表由本地 PlantUML 绘制（PATH 中的 `plantuml`、`book.yaml` 里的 `plantuml.jar` 或 `PLANTUML_JAR`）。只有 `plantuml.server` 指定了服务端时才会发送图表源码，且该地址会经过私网与链路本地地址校验。没有可用渲染器时，代码块按普通代码块发布，`build`、`validate` 和 `doctor` 会给出一条带安装提示的警告。

`Renderer` 类型：

- 在 HTML 中搜索 `language-plantuml` 代码块
- 通过本地后端或配置的服务端渲染（服务端使用 deflate + PlantUML 自定义 base64 字母表编码）
- 清理 SVG，并缓存到缓存根目录的 `plantuml/` 下
- 将每个 SVG 包装在 div 中以便样式设置

关键方法：`RenderHTML(ctx, html) -> (string, error)` 将所有 PlantUML 代码块替换为 SVG 输出。

### 3.17a internal/mermaid — 构建时 Mermaid 渲染

**职责：** 在构建时把 Mermaid 图表绘制成内联 SVG。

- 内置 `mermaid.min.js`（与锁定的 `MermaidCDNURL` 逐字节相同，测试会用 `MermaidSRI` 校验）
- 每次构建在一个无头 Chrome 标签页中加载（有共享的 PDF 浏览器时复用它），并屏蔽网络
- 使用 `securityLevel: 'strict'`、`htmlLabels: false`、固定随机种子并关闭甘特图的“今天”标线，保证输出可复现
- 经 `utils.SanitizeSVG` 清理，为游离和重复的 id 加命名空间，根据 viewBox 设定尺寸
- 在内存和缓存目录的 `mermaid/` 中缓存；只有遇到未缓存的图时才启动 Chrome

`internal/build/chapter_mermaid.go` 在章节工作协程中与 PlantUML 一起调用它；无法绘制的图保留为 `<div class="mermaid">`，由客户端从 CDN 加载绘制。

### 3.18 internal/server — 开发服务器

**职责：** 为 `serve` 命令提供完整的开发服务器架构，支持文件监听和浏览器自动刷新。

**核心组件：**

```go
type Server struct {
    Host      string
    Port      int
    WatchDir  string
    OutputDir string
    AutoOpen  bool
    BuildFunc func() error
    clients   map[*wsClient]struct{}
    clientsMu sync.RWMutex
}

type wsClient struct {
    conn    *websocket.Conn
    writeMu sync.Mutex
}
```

**关键功能：**
- 初始构建（复用现有 site 构建流程）
- 使用 fsnotify 监听 `.md`、`.yaml`、`.yml` 和 `.css` 文件变更
- 注入 WebSocket 客户端脚本到生成的 HTML 页面
- 维护 WebSocket 连接池，向已连接的客户端推送通知
- 文件变更防抖，避免重复构建：只有一个文件在变时等 150ms，多个文件在变或文件暂时不在时等 500ms（`quietTime`）
- 支持仅 CSS 更新（重新加载样式表）与全页面刷新
- 当 fsnotify 不可用时回退到轮询模式

重新加载通过 WebSocket 消息触发；浏览器端脚本监听 `{"type":"reload"}` 并执行全页面导航。

服务器本身不构建图书，回调由 `cmd/serve.go` 设置：`BuildFunc` 运行 `build.BuildPreview`，`ReadOutline` 与 `AddOutlineChapter` 调用 `internal/config`，`PublishCheck`、`ApplyPublishFix` 与 `Editor.Retitle` 调用 `cmd` 中与 `validate` 和桌面子命令共用的代码。

预览的首次构建是草稿（`build.PreviewDraft`）：缓存中没有的公式和图表先保留源码。服务器在返回某一页之前先把它补全（`SetFinisher`），其余页面在后台补全；随后做一次普通构建（`Rebuild`），此时内容都已在缓存中，结果取代草稿。使用插件的书和关闭缓存的构建没有草稿。

`Shelf` 在 `/` 提供一个文件夹里的多本书。用 `StandOn` 时，它与单独的一本书一起提供，地址在 `/__mdpress_library/` 之下。从其他文件夹添加的书，其 ID 以 `~` 开头，清单保存在设置目录的 `shelves/` 中。

### 3.19 desktop/ — 桌面应用

两个桌面应用都把 Go 可执行文件当作引擎运行，不重复实现构建和检索。

| 目录 | 平台 | 说明 |
| --- | --- | --- |
| `desktop/macos` | macOS 13 及以上 | 原生 Swift 应用。随每次发布提供，通过 `desktop-*` 等隐藏子命令调用引擎 |
| `desktop/app` | Windows、macOS、Linux | Electron 实验版，安装包由 `desktop.yml` 工作流构建，尚未随版本发布。调用 `kb`、`import`、`build` 和 `desktop-extract` |

- 两者共用 `desktop/macos/live-preview` 中的 CodeMirror 编辑器。修改后需重新生成并提交打包文件，CI 会核对。
- `desktop/app` 的界面进程在沙箱中运行，只能使用 `preload.cjs` 提供的接口。文件读写和引擎调用都在主进程中，导出时禁用插件和原始 HTML。
- `desktop/macos` 的 `LocalHistory.swift` 把 Markdown 文件的旧版本存放在 Application Support，每个版本是一份完整文件。`MarkdownDraft.save` 会留存被替换的内容。收到其他应用的改动时，磁盘上已是新内容，因此旧文本取自上一次的内存搜索索引。独立测试不设置 `LocalHistory.shared`，不会写入真实的历史记录。
- 图书阅读器从 `mdpress-book://` 载入页面（`ReaderPages.swift`），因为 WebKit 不允许从磁盘打开的页面读取其他页面。这样站点脚本就能像已发布的网站一样，只替换正文来翻章。翻章前脚本会先询问应用（`mdpressTurnPage`），由应用结束页内编辑，并交接阅读位置。如果翻章由应用发起，又没有正在编辑的内容，应用会随请求附上答复（`agreed`），已取到的章节便立即换入。自带脚本的章节仍作为新页面载入。
- 网页视图不随一本书的阅读器一起销毁（`ReaderWebPage.swift`）。下一本书在同一个视图里打开，省去启动 WebKit 进程；`ReaderActions.openAhead` 在重新布置窗口之前就开始载入页面。三秒内没有打开别的书，视图就会释放。`Workspace.OpeningPages` 先取出保存的预览，窗口因此直接从一本书换到另一本，只变化一次。
- 翻到一章的开头时，`site.js` 给首屏之后的那个块加上 `page-rest` 类，把它和后面的内容隐藏起来，第一帧画出前既不计算样式，也不排版。要跳到刚显示的章节中某处的代码，应先调用 `mdpress.showWholeChapter()`。
- 当前章的前后两章，以及鼠标指向的链接所通往的章节，会提前在 `<template>` 里解析好，首屏的词也已标出（`preparePage`、`mdpress.preparePhrases`），只保留最近三章。提前准备的页面最终必须与未准备的完全相同，由 `TestSitePreparedChapterIsTheSamePage` 检查。
- `site.js` 和 Markdown 编辑器用隐藏的 `.prose-ruler` 量出 48 个字的宽度，因为没有 CSS 单位能反映系统字体的汉字宽度。汉字宽于 1em 时，`--reader-character` 会加宽正文栏。
- 保存后，阅读器保留当前页面，由 `window.__mdpressShowRebuilt` 只换入有变化的块。书的样式、图片等文件有变化，或当前章节已不存在时，应用会另开一个阅读器（`ReaderPages.sharesFiles`）。
- 未保存的文字由 `drafts.cjs` 写入用户数据目录，每个会话一个文件，保存或放弃后删除。恢复时保留原文件的版本标识，外部改动仍会提示冲突。

## 4. 数据流说明

### 4.1 Build 命令数据流

```mermaid
sequenceDiagram
    participant User
    participant CLI as internal/build
    participant Config as config
    participant Parser as markdown
    participant Proc as 后处理模块
    participant Renderer as renderer
    participant Out as 输出模块

    User->>CLI: mdpress build
    CLI->>Config: Load(book.yaml)
    Config-->>CLI: BookConfig

    loop 每个章节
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
    Renderer-->>CLI: 完整 HTML

    alt PDF 输出
        CLI->>Out: pdf.Generate(html)
    end
    alt HTML 输出
        CLI->>Out: html.Generate(html)
    end
    alt ePub 输出
        CLI->>Out: epub.Generate(chapters)
    end
```

### 4.2 章节处理数据流

```
chapter.md (原始 Markdown)
  │
  ├─ variables.Expand()        → 替换 {{book.title}} 等变量
  │
  ├─ parser.Parse()            → HTML + HeadingInfo[]
  │
  ├─ utils.ProcessImages()     → 图片路径解析（assets.Resolve）/base64嵌入；
  │                               每张无法解析的图片警告一次
  │
  ├─ crossref.RegisterSection()→ 注册标题到引用表
  ├─ crossref.ProcessHTML()    → 替换 {{ref:id}} 为编号链接
  ├─ crossref.AddCaptions()    → 添加 figcaption/caption
  │
  └─ glossary.ProcessHTML()    → 术语高亮 + tooltip
      │
      ▼
  ChapterHTML { Title, ID, Content }
```

### 4.3 并行章节处理

`parseChaptersParallel()` 默认按 CPU 核心数分配工作协程，最多 8 个，也不会超过章节数。将 `MaxConcurrency` 设为负数可改为顺序解析。

工作协程共享解析器，各章的解析状态彼此独立。每个协程在锁内领取下一个章节序号，直接将结果写入对应位置，保留目录和正文的原始顺序。首次报错或捕获 panic 后，协程停止领取新章节。等正在执行的任务结束后，如果构建已取消，优先返回取消错误。

### 4.4 增量构建

解析后章节缓存（`internal/build/chapter_cache.go`）让未修改的章节跳过解析：

- 每个条目保存一章的 HTML、标题和诊断信息，键由 Markdown 源码、解析选项和 mdpress 可执行文件指纹（`rendererFingerprint`）组成，渲染器一变就不会再用旧 HTML。
- 条目存放在运行时缓存根目录下，14 天未使用即清理，总量上限 512 MB。
- 排好的公式（`math_cache.go`）使用同一目录和同样的上限。它的键由公式和 `katex.OutputVersion` 组成，不含可执行文件，因此更新 mdPress 后仍然有效。
- Mac 应用把每本书最近一次的预览存放在 `reader-previews/`（`desktop/macos/SavedPreview.swift`），打开时不等构建就先显示。键由书的文件夹、引擎和界面语言组成。随后在后台根据页面可能依赖的每个文件的大小、时间和标识计算摘要，判断页面是否仍然有效。引擎运行期间有文件改动、链接指向项目外的文件夹、远程图片没有下载成功、图表没有画出来（`reader-contents.json` 中的 `provisional`），都会重新构建。上限为 20 本书、30 天、512 MB。
- Mac 应用在扫描文件夹之前，用 `desktop-library --names-only` 判断它是不是书架，同时读取已保存的预览。自带图书文件的文件夹不必判断。`BookShelf.swift` 把每个书架最近一次的清单以 JSON 存放在应用缓存中，打开时先显示，再在后台重新读取。判断图书的规则只写在 `internal/library` 中，应用和 `serve` 的结果因此一致。
- 问书助手（`BookPassageIndex`）和章节关联（`BookSectionGraph`）的索引是放在预览页面旁边的文件，通过 `mmap` 读取，几乎不增加应用内存（`desktop/macos/BookIndexFile.swift`）。每个索引都绑定 `search-index.json` 的摘要，打开时核对自身的校验和，并随保存的预览一起保留。保存文件后，标题和正文都没变的小节直接沿用上一份索引里的词频，结果与全新构建逐字节相同（`tests/macos/BookIndexWorkflows.swift`）。改动文件布局或分词方式时，要提高 `BookIndexFile.format`。
- Mac 应用用新预览替换旧预览时（`MDPRESS_PREVIOUS_PREVIEW`），结果不会变的页面直接沿用旧预览里的（`internal/output/page_reuse.go`）。预览中的 `reader-pages.json` 记录每一页由什么生成：各页共用内容的键、本章正文，以及用到的图片（每次都会重新读取）。标题或设置变化会改变共用的键，所有页面都重新生成；带下载文件或内嵌图片的页面，以及第一页，每次都重新生成。页面若新增依赖，必须计入键中：`TestPreviewAfterEditsMatchesAFreshOne` 随机修改一本书，并把每次的预览与全新构建逐字节比较。`serve` 也这样做，但记录只放在内存里（`PageMemory`，每种语言一份，收在 `PreviewMemory` 中），因为它写出的站点会被拿去发布。页面生成之后才填入指向其他语言的链接，所以记录里也有这些链接的键；沿用的页面若链接变了，各语言全部重新生成。
- `mdpress cache` 查看或清理缓存；`--no-cache`（或 `MDPRESS_DISABLE_CACHE`）可绕过缓存。

## 5. 扩展点

### 5.1 Source 抽象层

**目标：** 将"内容从哪里来"抽象为 Source 接口，使 mdPress 能从本地文件系统、GitHub 仓库等多种来源读取内容。

**接口定义：** 见 `internal/source/source.go`

```go
// Source 定义内容来源的统一抽象。
// Prepare 返回包含内容的本地目录路径。
type Source interface {
    Prepare() (string, error)
    Cleanup() error
    Type() string
}
```

**类图：**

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

**当前实现：**

- `LocalSource`
- `GitHubSource`（已实现，支持 `GITHUB_TOKEN` 访问私有仓库）
- `GitLabSource`（未来扩展）
- `URLSource`（未来扩展）

**与现有代码的集成：**
- `source.Detect()` 根据输入 URL 或路径自动选择 Source 实现
- `build.OpenProject` 使用 Source 获取项目，`build` 与 `serve` 共用
- LocalSource 封装现有的文件系统操作，保持向后兼容

### 5.2 Config 发现链

**目标：** 实现 `book.yaml → book.json → SUMMARY.md → 自动发现` 的优先级配置发现链。

**发现优先级：**

```
1. book.yaml 中显式定义 chapters      ← 最高优先级
   │ (如果 chapters 为空)
   ▼
2. 同目录下的 book.json                ← GitBook JSON 格式兼容
   │ (如果 book.json 不存在)
   ▼
3. 同目录下的 SUMMARY.md              ← GitBook 兼容
   │ (如果 SUMMARY.md 不存在)
   ▼
4. 自动扫描 *.md 文件                  ← 零配置体验
   按目录结构 + 文件名排序
   如果存在 README.md 则作为第一章
   排除: SUMMARY.md, GLOSSARY.md, LANGS.md
```

**设计方案：**

`internal/config/discover.go` 中的 `Discover()` 函数实现了基于优先级的发现链：

```go
func Discover(ctx context.Context, dir string) (*BookConfig, error)
```

**发现优先级：**
1. `book.yaml` / `book.json` — 加载显式配置
2. `SUMMARY.md` — 解析 GitBook 兼容的目录文件
3. 自动发现 — 扫描目录下所有 .md 文件，按路径排序

### 5.3 输出格式抽象

所有输出格式通过 `formatBuilder` 接口（位于 `internal/build/format_builders.go`）和 `formatBuilderRegistry` 进行注册和分发。构建流水线使用注册表替代 switch-case 逻辑。

**接口定义：** 见 `internal/build/format_builders.go`

```go
// formatBuilder 定义输出格式的统一接口
type formatBuilder interface {
    // Name 返回格式名称（如 "pdf", "html", "site", "epub"）
    Name() string
    // Build 在给定基础路径生成输出文件
    Build(ctx *buildContext, baseName string) error
}
```

**实现映射：**

| 接口实现 | 对应现有代码 |
|---------|------------|
| `pdfBuilder` | `internal/pdf.Generator` |
| `htmlBuilder` | `internal/renderer.StandaloneHTMLRenderer` |
| `siteBuilder` | `internal/output.SiteGenerator` |
| `epubBuilder` | `internal/output.EpubGenerator` |
| `typstBuilder` | `internal/typst.Generator` |

`formatBuilderRegistry` 在启动时创建，所有内置构建器预先注册：

```go
type formatBuilderRegistry struct {
    builders map[string]formatBuilder
}
```

### 5.4 Server 模块

**目标：** 为 `serve` 命令设计完整的开发服务器架构，支持文件监听和浏览器自动刷新。

**架构设计：**

```mermaid
graph LR
    subgraph serve 命令
        Watcher[fsnotify 文件监听]
        Builder[增量构建器]
        Server[HTTP Server]
        WS[WebSocket Hub]
    end

    FS[文件系统 *.md] -->|变更事件| Watcher
    Watcher -->|防抖| Builder
    Builder -->|重新构建| Server
    Builder -->|通知| WS
    WS -->|reload 消息| Browser[浏览器]
    Browser -->|HTTP 请求| Server
    Browser -->|WS 连接| WS
```

**核心组件：**

```go
// Server 开发服务器，支持实时重载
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

    // 文件变更重建的防抖状态
    debounceTimer *time.Timer
    debounceMu    sync.Mutex
}

// wsClient 封装单个 WebSocket 连接及其写入锁
type wsClient struct {
    conn    *websocket.Conn
    writeMu sync.Mutex
}
```

**实现功能：**
1. 初始构建（复用现有 site 构建流程）
2. 使用 fsnotify 监听 .md / .yaml / .yml / .css 文件变更
3. 通过中间件注入 WebSocket 客户端脚本到生成的 HTML 页面
4. 防抖处理文件变更事件并触发重建
5. 向所有已连接的 WebSocket 客户端广播刷新消息

### 5.5 插件扩展点

外部插件是 `book.yaml` 中声明的可执行文件（`internal/plugin`）。mdPress 先用 `--mdpress-info` / `--mdpress-hooks` 探测，再在每个钩子通过 stdin 发送一个 JSON 请求。远程项目的插件只有加 `--allow-plugins` 才会运行。出错只告警、不中断构建；出错的阶段保留原内容。

```mermaid
graph TD
    BeforeBuild[before_build - 配置已加载]
    AfterParse[after_parse - 每章 HTML]
    BeforeRender[before_render - 封面 HTML]
    AfterRender[after_render - html / pdf 完整文档]
    AfterBuild[after_build - 每个已写出的格式]

    BeforeBuild --> AfterParse
    AfterParse --> BeforeRender
    BeforeRender --> AfterRender
    AfterRender --> AfterBuild
```

| 阶段 | 触发 | 内容 | 返回的 content |
| --- | --- | --- | --- |
| `before_build` | 每次构建一次 | 空 | 忽略 |
| `after_parse` | 每章一次（`serve` 每次重建也会触发） | 章节 HTML | 替换该章 |
| `before_render` | 每次构建一次 | 封面 HTML | 替换封面 |
| `after_render` | 每个 `html` / `pdf` 输出一次 | 完整文档，带 `output_format` | 写入或打印 |
| `after_build` | 每个已写出的格式一次 | 带 `output_format`、`output_path` | 忽略 |
| `before_serve` | `serve` 开始接受请求前一次 | 空 | 忽略 |
| `after_serve` | `serve` 停止时一次 | 空 | 忽略 |

各格式并行构建，`internal/build/build_run.go` 会串行化钩子调用。详见[插件生命周期指南](manual/zh/plugins/lifecycle-hooks.md)。

## 6. 设计约定

- `cmd` 只负责解析与打印；构建逻辑位于 `internal/build`，它不导入 `cmd` 或 `internal/server`。
- 构建通过值接收设置（`Options`、`Resources`、`TrustPolicy`、`RunSettings`），而不是包级全局变量，因此一次构建只依赖调用方传入的内容。
- 章节引用的本地文件只通过 `internal/assets` 解析；每个问题由章节流水线报告一次。
- 耗时操作接收 `context.Context`。
- 隐藏的 `desktop-*` 子命令是 macOS 应用的接口：保持其名称、flag 与 JSON 输出稳定。

待办：

- `internal/server` 仍通过 `cmd/serve.go` 设置的回调访问构建与校验代码。
- `internal/source`：增加 `GitLabSource` 以支持更多 Git 托管平台。
