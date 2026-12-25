# 配置参考

本页说明 `book.yaml`。路径相对于配置文件所在位置。如果 `chapters` 为空，则改用 `SUMMARY.md`。

## 默认值

- `book.title`：`Untitled Book`
- `book.language`：`en-US`。未提供配置时，mdPress 会根据书稿正文推断语言。要固定为简体中文，可设置 `zh-CN`
- `style.theme`：`technical`
- `style.page_size`：`A4`
- `style.code_theme`：为空 —— 继承主题的代码配色（technical/elegant 为 `github`，minimal 为 `bw`）；显式设置的值优先
- `output.filename`：为空 —— 除非你设置它，否则产物名由书籍标题（或目录名）推导
- `output.toc`、`output.cover`、`output.header`、`output.footer`：启用
- `output.toc_max_depth`：`2`
- `output.generate_bookmarks`：`true`
- `output.show_theme_badge`：`false`
- `markdown.allow_html`：`true`
- `plantuml.server`：空 —— 不使用远程渲染，图只在本地渲染
- `plantuml.jar`：空 —— 依次使用 `PLANTUML_JAR`、`PATH` 上的 `plantuml`

`mdpress config show` 会打印某个项目实际生效的配置 —— 上面每一项默认值解析后的真实取值，
外加主题来源以及每种格式将写入的文件。在断定某个设置“没生效”之前，先用它看一眼。

## `book`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `title` | string | 必需。 |
| `subtitle` | string | 可选。 |
| `author` | string | 可选。 |
| `version` | string | 可选。 |
| `language` | string | BCP 47 标签，例如 `en-US` 或 `zh-CN`。 |
| `description` | string | 用于 EPUB 和 HTML 的元数据。 |
| `cover.image` | string | 封面图像路径。 |
| `cover.background` | string | 未使用封面图像时的背景颜色。浅色背景（包括 `white` 以及颜色名/`rgb()` 形式）会自动使用深色封面文字。 |
| `favicon` | string | `site` 格式的站点图标：项目相对的图片路径或绝对 URL。留空时见[浏览器标签页图标](#浏览器标签页图标)。 |
| `logo` | string | 站点侧边栏标题上方显示的图片：项目相对的图片路径或绝对 URL。留空则不显示 logo。 |
| `copyright` | string | 渲染在每个站点页面页脚的简短声明，例如 `© 2026 Acme Inc.`。留空则不渲染。同时作为 EPUB 的版权声明（`dc:rights`）。 |
| `publisher` | string | EPUB 出版者（`dc:publisher`）。 |
| `isbn` | string | 有效的 ISBN-10 或 ISBN-13 时作为 EPUB 标识符；连字符和空格会被忽略。 |
| `date` | string | EPUB 出版日期（`dc:date`），建议 `YYYY` 或 `YYYY-MM-DD`。 |
| `subjects` | 字符串列表 | EPUB 主题（`dc:subject`），例如 `[编程, Go]`。 |

使用 Chromium 生成 PDF 时，优先采用 `book.cover.image`、`book.cover.background` 指定的封面设置或插件提供的封面。设为 `output.cover: false` 可省略封面页。

未指定封面时，如果首章是书稿根目录下的 `README.md`，mdPress 会将其中第一张符合条件的图片移到封面页。图片须为本地 PNG 或 JPEG 文件，替代文本须包含英文单词 `cover` 或中文「封面」。文件名去掉扩展名后应为 `cover` 或「封面」。使用其他文件名时，替代文本还须包含完整书名。没有符合条件的图片时，mdPress 按[所选主题](../themes/builtin-themes.md)生成文字封面。

### 浏览器标签页图标

未设置 `favicon` 时，mdPress 从封面上色彩最丰富的地方裁出一小块方形作图标。依次查找：

1. `cover.image` 指定的封面；
2. 书稿目录下名为 `cover` 的 PNG、JPEG 或 SVG 文件；
3. 目录中 `README.md` 里标明是封面的图片，规则与上面 PDF 的封面相同。

没有封面的书按书名分到一个 emoji，书名不变，图标就不变。单文件 HTML 也用同样的图标，但不读取 `favicon`。

## `chapters`

`chapters` 是章节定义的有序列表：

```yaml
chapters:
  - title: Introduction
    file: README.md
  - title: Part One
    file: part-1.md
    sections:
      - title: Setup
        file: part-1/setup.md
```

- `title` 是读者在导航中看到的文字。
- `file` 是必需的，且必须指向一个 Markdown 文件。
- `sections` 在当前条目下嵌套更多章节。
- `section` 是可选的分组标签，渲染在站点侧边栏中该章节的上方，并开启一个新分组。它挂在一个真实的章节上，而不是自成一条没有文件的条目：

  ```yaml
  chapters:
    - title: Introduction
      section: Getting Started   # 开启 "Getting Started" 分组
      file: README.md
    - title: Installation
      file: install.md           # 延续同一个分组
    - title: CLI
      section: Reference         # 开启 "Reference" 分组
      file: cli.md
  ```

- `SUMMARY.md` 用 Markdown 链接和缩进来表达同样的树状结构；其中的 `## Part I` 标题会为紧随其后的章节设置 `section`。

## `style`

- `theme`：内置主题（`technical`、`elegant`、`minimal`）、项目内 `themes/<name>.yaml`（或 `.yml`）定义的自定义主题名，或指向 YAML 主题文件的路径（如 `theme: mytheme.yaml`，相对于 `book.yaml`）。`themes/<name>.yaml` 文件也可以覆盖同名的内置主题。主题文件的字段说明见[内置主题](../themes/builtin-themes.md)。
- `page_size`：`A4`、`A5`、`Letter`、`Legal` 或 `B5`。
- `font_family`、`font_size`、`code_theme` 和 `line_height` 控制排版。`code_theme` 留空时继承主题的代码配色；站点/HTML 输出中代码高亮会自动匹配深色模式的对应样式（如 `github` → `github-dark`）。多页站点的读者可以在此基础上[调整行距](../guide/output-formats.md#行距)。
- `margin` 设置上、下、左、右页边距，单位为毫米。
- `header` 和 `footer` 分别用于自定义 PDF 页眉和页脚。空间足够时，默认正文页眉左侧显示书名，右侧显示章名。默认页脚居中显示页码。两项均可设置 `left`、`center` 和 `right`，支持 `{title}`、`{author}`、`{page}`、`{pages}` 等[占位符](template-variables.md)。示例见[页眉和页脚](../themes/headers-footers.md)。
- `custom_css` 指向额外的 CSS 文件。

## `output`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `filename` | string | 生成输出的基础文件名。 |
| `formats` | list[string] | 支持的值：`pdf`、`html`、`site`、`epub`、`typst`。 |
| `toc` | bool | 包含目录。 |
| `toc_max_depth` | int | PDF 目录的最大层级，范围 `1` 到 `6`。`1` 只列顶层章节。 |
| `toc_chapter_numbers` | bool | 默认为 `true`，为没有章号的顶层章节添加「第一章」等章号，显示在标题、侧栏和目录中。设为 `false` 时仅显示章节标题。 |
| `section_numbers` | string | 小节编号：`auto`（默认）、`on` 或 `off`。见下文[自动编号](#自动编号)。 |
| `section_number_depth` | int | 编号的最深层级，范围 `2` 到 `6`，章算第 1 级。默认 `3`，即编到 `1.1.1`。 |
| `cover` | bool | 包含封面页。 |
| `header` | bool | 启用页眉。 |
| `footer` | bool | 启用页脚。 |
| `pdf_timeout` | int | PDF 生成超时，单位秒。 |
| `watermark` | string | 水印文本。 |
| `watermark_opacity` | float | 不透明度，`0.0` 到 `1.0`。 |
| `margin_top` | string | PDF 或 Typst 的页边距覆盖，例如 `20mm`。 |
| `margin_bottom` | string | PDF 或 Typst 的页边距覆盖，例如 `20mm`。 |
| `margin_left` | string | PDF 或 Typst 的页边距覆盖，例如 `20mm`。 |
| `margin_right` | string | PDF 或 Typst 的页边距覆盖，例如 `20mm`。 |
| `generate_bookmarks` | bool | 生成 PDF 书签。 |
| `site_url` | string | 部署站点的公开基础 URL（例如 `https://user.github.io/repo`）。设置后，`site` 格式会生成符合规范的 `sitemap.xml`（绝对 `<loc>` 加 `<lastmod>`）；不设置则不生成 sitemap。 |
| `language_paths` | map | 配合 `LANGS.md`：每种语言发布到输出里的哪个文件夹，按 `LANGS.md` 写的目录指定（`.` 是它旁边的那本书），例如 `{.: zh/}`。没写到的语言发布在它自己的目录里。见[多语言书籍](../guide/multi-language.md#每种语言一个文件夹)。 |
| `default_language` | string | 配合 `LANGS.md` 且每种语言都在自己的文件夹里：站点根打开的语言，例如 `zh-CN`。 |
| `edit_base` | string | “编辑此页”链接的基础 URL（例如 `https://github.com/user/repo/edit/main/`）。设置后每个站点章节都会带一个编辑链接。 |
| `tagged_pdf` | bool | 生成可访问的带标签 PDF（默认 `true`）。设为 `false` 可显著减小文件体积，代价是丢失无障碍标签。 |
| `footer_html` | string | 站点每一页页脚中的一行，取代默认的“使用 mdPress 构建”；默认的这一行只出现在全书最后一页。不设置则保留默认值；显式设为空字符串（`footer_html: ""`）会彻底移除这一行。它的取值按原始 HTML 输出，信任级别与 Markdown 中的原始 HTML 相同。 |
| `head_html` | string | 加在每个站点页面 `<head>` 的末尾，例如样式表或访问统计脚本。与 `footer_html` 一样是原始 HTML。各页面的目录深度不同，地址要写完整，或从网站根目录写起（`/style.css`）。 |
| `sidebar_html` | string | 显示在站点侧边栏的书名上方，例如返回书架的链接。原始 HTML。 |
| `menu_html` | string | 加在工具栏**更多**（⋯）菜单里工具一组的开头。`<button>` 和 `<a>` 的外观与菜单自带的条目一致。原始 HTML。 |
| `show_theme_badge` | bool | 在站点侧边栏中把主题名渲染成一个徽章（默认 `false`）。 |

`style.margin` 与 `output.margin_*` 字段是相互独立的。用 `style.margin` 做通用布局设置，用 `output.margin_*` 做 PDF 或 Typst 的覆盖。

### 自动编号

标题里不必手写序号。mdPress 在输出中为章节和小节加上编号，Markdown 源文件保持原样。

- **章号**：没有章号的顶层章节显示为「第一章」「第二章」。书名页、前言、附录、后记、修订记录等不占章号。
- **小节号**：章内标题和嵌套在章下的子章节显示为 `1.1`、`1.1.1`，默认编到第三级。
- **显示位置**：正文标题、侧栏、上一章和下一章链接、PDF 目录与书签、ePub 目录、交叉引用，以及 Typst PDF。

已经手写的编号会被识别：

- 写了 `第三章`、`Chapter 3`、`3.` 的章节保持原样，后面的章号接着往下排。`30_标题` 这类沿用文件名的编号显示为 `30 标题`；新的分组里章号从 1 重新开始时，计数也随之重新开始。
- `section_numbers: auto` 时，作者已手写编号的层级不再加号，像「延伸阅读」这样有意不编号的标题及其下级也保持原样。更深的层级如果都没有手写编号，就接着往下编：`3.4 需求变更` 下的小标题显示为 `3.4.1`、`3.4.2`。
- `section_numbers: on` 时，只为没有编号的小节补号，并接着手写的编号往下排。
- 以 `1. 安装`、`2) 运行`、`一、安装` 这类步骤序号开头的标题不再加编号。

章末的「本章小结」「小结」「本章总结」不编号也不占号，无论它是章内标题还是单独一页。

章节编号在新的部分里重新开始的合集（例如按年份编号的博客文章）默认不加小节号：每篇文章独立成篇，`1.1` 会同时指向好几篇里的小节。没有 `book.yaml` 或 `SUMMARY.md` 的普通 Markdown 文件夹默认也不编号。需要时设 `section_numbers: on`。

单个标题可以用 `{.unnumbered}` 排除，它下面的标题也不编号：

```markdown
## 致谢 {.unnumbered}
```

要完全关闭：

```yaml
output:
  toc_chapter_numbers: false
  section_numbers: off
```

## `markdown`

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `allow_html` | bool | Markdown 中书写的原始 HTML 是否进入输出（默认 `true`）。 |

mdPress 把 Markdown 源文件视为可信输入 —— 它们与 `book.yaml` 来自同一个仓库 —— 因此原始
HTML 默认不经过滤直接透传，包括 `<script>` 和 `<iframe>`。如果项目要渲染不是自己写的
Markdown（社区投稿、用户提交），应当关掉它；此时每个 HTML 块都会被替换为
`<!-- raw HTML omitted -->` 注释：

```yaml
markdown:
  allow_html: false
```

远程来源（例如 `mdpress build github.com/owner/repo`）同样不是你写的，因此 `build` 和 `serve`
渲染它时一律关闭 `allow_html`，不论它自己的 `book.yaml` 怎么设置。信任该仓库时，传入
`--allow-html` 即可渲染其中的原始 HTML。

## `plantuml`

控制 ```plantuml 代码块如何在构建时渲染成 SVG（见[Markdown 扩展](../guide/markdown-extensions.md#plantuml-图表)）。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `jar` | string | `plantuml.jar` 的路径（相对于 `book.yaml`），用 `java -jar` 运行。未设置时依次使用环境变量 `PLANTUML_JAR`、`PATH` 上的 `plantuml` 命令。 |
| `server` | string | PlantUML 服务器的基础 URL（`http://` 或 `https://`）。默认为空，即从不把图发往任何地方。设置后优先于本地安装，**服务器会收到每张图的源码**。允许 `localhost`，其他私有地址会被拒绝。 |

```yaml
plantuml:
  server: http://localhost:8080   # 自托管：docker run -p 8080:8080 plantuml/plantuml-server
```

## `variables`

用户自定义的模板变量，可在 Markdown 中以 `{{ key }}` 的形式使用，与内置的
`book.*` / `style.*` / `output.*` 取值并列：

```yaml
variables:
  product: mdPress
  release: "2.1"
```

```markdown
Welcome to {{ product }} {{ release }}.
```

替换会刻意跳过围栏代码块和行内代码，因此一本讲解模板语法的书不会破坏自己的示例。无法识别
的变量会被报告出来，而不是把字面的花括号送给读者。

## `plugins`

插件是按声明顺序运行的外部可执行文件。

```yaml
plugins:
  - name: word-count
    path: ./examples/plugins/word-count
    config:
      warn_threshold: 500
```

- `name` 是插件标识符。
- `path` 指向可执行文件，相对于 `book.yaml`。
- `config` 以 JSON 数据形式传递给插件。

> **安全提示：** 插件是在你机器上运行的可执行文件，会在构建和预览期间被执行（包括探测阶段）。只对你信任的项目执行 build/serve。从 v0.7.12 起，远程来源默认拒绝运行插件，除非传入 `--allow-plugins`。详见 [插件概述](../plugins/overview.md)。

## `static/` 目录

它不是 `book.yaml` 的键，而是项目布局的一部分：与 `book.yaml` 并列的 `static/` 目录中的
内容会被原样复制到 `site` 输出的根目录。mdPress 已经会生成 `.nojekyll` 和 `robots.txt`；
`static/` 中同名文件会覆盖生成的版本。用它来携带 mdPress 不会生成的文件（如 `CNAME`、
`_headers`），或替换某个已生成的文件：

```
book.yaml
static/
├── CNAME
└── .nojekyll
```

不要改为手工把这类文件放进 `_book/`：下一次构建会原子地替换那个目录，它们会被销毁。

## 发现说明

当 `book.yaml` 不存在时，为兼容 GitBook 会支持 `book.json`，但本页聚焦于 `book.yaml`。
