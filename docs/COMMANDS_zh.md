# mdPress 命令手册

[English](COMMANDS.md)

本文档汇总 `mdpress` 的所有主要命令、全局参数和常见注意事项。更细的说明见下方分命令文档。

## 命令层级

```mermaid
flowchart TD
    root["mdpress"]

    root --> build["build [source]<br/>构建输出"]
    root --> serve["serve [source]<br/>实时预览"]
    root --> init["init [directory]<br/>生成 book.yaml"]
    root --> quickstart["quickstart [directory]<br/>示例项目"]
    root --> migrate["migrate [directory]<br/>GitBook 转 mdPress"]
    root --> importcmd["import &lt;source&gt;...<br/>网页、HTML、PDF、EPUB 转 Markdown"]
    root --> validate["validate [directory]<br/>校验配置"]
    root --> doctor["doctor [directory]<br/>环境检查"]
    root --> config["config<br/>查看解析后的配置"]
    root --> cache["cache<br/>构建缓存"]
    root --> upgrade["upgrade<br/>更新 mdpress"]
    root --> kb["kb &lt;command&gt;<br/>建立索引、搜索和提问"]
    root --> themes["themes<br/>主题管理"]
    root --> completion["completion &lt;shell&gt;<br/>补全脚本"]
    root --> version["version<br/>版本信息"]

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

## 命令一览

| 命令 | 作用 | 文档 |
| --- | --- | --- |
| `mdpress build [source]` | 构建 PDF、HTML、站点或 ePub | [build](commands/build_zh.md) |
| `mdpress serve [source]` | 启动本地预览服务并监听文件变化 | [serve](commands/serve_zh.md) |
| `mdpress init [directory]` | 扫描 Markdown 并生成 `book.yaml` | [init](commands/init_zh.md) |
| `mdpress quickstart [directory]` | 创建示例书或空白书稿 | [quickstart](commands/quickstart_zh.md) |
| `mdpress migrate [directory]` | 将 GitBook/HonKit 项目转换为 mdPress 格式 | [migrate](commands/migrate_zh.md) |
| `mdpress import <source>...` | 将网页和本地 HTML、PDF、EPUB 文件转成 Markdown 书稿 | [import](commands/import_zh.md) |
| `mdpress validate [directory]` | 校验配置、章节文件和引用资源 | [validate](commands/validate_zh.md) |
| `mdpress doctor [directory]` | 检查运行环境和项目可构建性 | [doctor](commands/doctor_zh.md) |
| `mdpress config show [directory]` | 打印构建时实际生效的配置 | [config](commands/config_zh.md) |
| `mdpress cache info` | 查看缓存位置、条目数和占用大小 | [cache](commands/cache_zh.md) |
| `mdpress cache clear` | 删除全部缓存条目 | [cache](commands/cache_zh.md) |
| `mdpress kb <command>` | 为本地文件夹建索引、搜索原文、向本地模型提问或查阅 Mac 版知识库 | [kb](commands/kb_zh.md) |
| `mdpress upgrade [flags]` | 检查并安装 mdpress 的新版本 | [upgrade](commands/upgrade_zh.md) |
| `mdpress themes list` | 列出内置主题 | [themes](commands/themes_zh.md) |
| `mdpress themes show <theme-name>` | 查看主题详情和配置提示 | [themes](commands/themes_zh.md) |
| `mdpress themes preview` | 生成内置主题的 HTML 预览页 | [themes](commands/themes_zh.md) |
| `mdpress completion <shell>` | 生成自动补全脚本 | [completion](commands/completion_zh.md) |
| `mdpress version` | 打印版本号和构建信息（加 `--json` 供脚本使用） | — |

## 全局参数

以下参数会显示在大多数命令的 `--help` 中。

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--config <path>` | `book.yaml` | 配置文件路径。主要对会加载配置的命令有效，例如 `build`、`serve`、`validate`。 |
| `--cache-dir <path>` | 系统默认 | 覆盖 mdPress 运行时缓存目录。 |
| `--no-cache` | 关闭 | 禁用当前命令的 mdPress 运行时缓存。强制全量重建。 |
| `-v, --verbose` | 关闭 | 输出更详细的日志和逐条警告。 |
| `-q, --quiet` | 关闭 | 省略进度和警告，`build` 等命令仍会显示结果。 |

`build`、`serve` 和 `themes preview` 都有各自的 `--output` 参数。

注意：

- `--quiet` 和 `--verbose` 不能同时使用，同时传入会报错。
- `--config` 虽然是全局参数，但并不是每个命令都会真正使用它。`themes`、`completion` 等命令当前不会按这个参数切换配置文件。

## 输入源规则

`build` 和 `serve` 接受书稿目录或 GitHub 仓库地址，省略时使用当前目录。只发布本地的一篇文稿，可运行 `mdpress build notes.md --format html`。如果这篇文稿引用了项目其他目录里的图片，可运行 `mdpress build ./my-book --file chapters/notes.md --format html`。

如果文件夹里的各个子文件夹都是书，它就是一个书库：`serve` 用书架列出这些书，`build` 逐本构建，成品放在各自的目录里。见[一个文件夹里有多本书](commands/serve_zh.md#a-folder-of-books)。

构建或预览整本书时，优先使用 `--config` 指定的配置。相对路径先在当前工作目录查找，再到所选的书稿目录查找。指定的文件不存在时，命令会报错。

未指定配置文件时，mdPress 依次检查 `book.yaml`、GitBook 的配置和目录（`book.json` 或 `.gitbook.yaml`）、根目录的 `SUMMARY.md`，再检查 MkDocs 的导航（`mkdocs.yml` 或 `mkdocs.yaml`）。没有识别到项目配置或目录时，才扫描 Markdown 文件。

可通过 `--summary` 指定 SUMMARY.md 路径：

    mdpress build --summary path/to/SUMMARY.md
    mdpress serve --summary path/to/SUMMARY.md

## GitHub 认证

如需从私有仓库构建，在运行 `mdpress build` 或 `mdpress serve` 前设置 `GITHUB_TOKEN` 环境变量：

    export GITHUB_TOKEN=ghp_xxxxxxxxxxxxxxxxxxxx
    mdpress build https://github.com/myorg/private-docs

Token 不会被嵌入 clone URL。mdPress 始终 clone 普通的 `https://github.com/<owner>/<repo>.git`，并通过 `http.<base>.extraheader` 这个 git config 环境变量注入凭据（与 `actions/checkout` 使用的机制相同）。因此 token 不会出现在进程表（`ps`、`/proc/<pid>/cmdline`）中，不会写入临时 clone 的 `.git/config`，也不会出现在日志里——git 输出中若含 token，mdPress 会先脱敏再记录。

任何具有 `contents:read` 权限的 GitHub 个人访问令牌或细粒度令牌均可使用。未设置 token 时 clone 失败，错误信息会提示设置此变量。

## 输出与默认值

- `build` 如果没有显式传 `--format`，会先读取 `output.formats`。
- 如果配置里也没有 `output.formats`，默认构建 `pdf`。
- `--format all` 生成 `pdf,html,site,epub` 四种格式。要用 Typst 排版 PDF，请先安装 Typst，再指定 `--format typst`。
- 默认输出文件名根据书籍标题自动生成（文件系统不安全字符会被替换）。如果标题为空或为 "Untitled Book"，则使用项目目录名。你可以通过 `output.filename` 手动覆盖。
- `serve` 默认把预览产物写到项目目录下的 `_book/`。

## 输出配置

### 目录和渲染

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `output.toc_max_depth` | `2` | PDF 目录的最大层级（1–6）。`1` 列出顶层章节，更深的层级还可包含子章节和正文标题。 |
| `output.toc_chapter_numbers` | `true` | 自动为顶层章节加「第一章」等章号，保留作者已有的章号。有章节大纲的书在标题、侧栏和各格式目录中都会显示；普通文件夹只在 PDF 目录中显示。 |
| `output.section_numbers` | `auto` | 小节编号（`1.1`、`1.1.1`）。`auto` 只为有章节大纲的书编号，并跳过作者已手写编号的层级；`on` 总是编号并接着手写的编号往下排；`off` 不编号。编号只在输出中显示，不写入 Markdown。 |
| `output.section_number_depth` | `3` | 编号的最深层级（2–6），章算第 1 级。`3` 编到 `1.1.1`。 |
| `output.pdf_timeout` | `120` | 等待 Chromium 完成 PDF 页面渲染的最大秒数。对于很大的书籍可以增加此值。 |

### PDF 水印

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `output.watermark` | — | 叠加在 PDF 页面上的文本。示例：`"DRAFT"`、`"CONFIDENTIAL"`。 |
| `output.watermark_opacity` | `0.1` | 水印透明度（0.0–1.0）。数值越小越透明。 |

### PDF 页边距

每个边距默认未设置，继承 `style.margin`（由当前主题决定 —— 例如 `technical` 为 20mm，`minimal` 为 30mm）。设置某一项即可只覆盖那一侧。

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `output.margin_top` | 继承 `style.margin` | 页面上边距。示例：`"20mm"`、`"0.8in"`、`"2cm"`。 |
| `output.margin_bottom` | 继承 `style.margin` | 页面下边距。 |
| `output.margin_left` | 继承 `style.margin` | 页面左边距。 |
| `output.margin_right` | 继承 `style.margin` | 页面右边距。 |

### PDF 书签

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `output.generate_bookmarks` | `true` | 从标题层级自动生成 PDF 书签，增强 PDF 阅读器中的导航体验。 |
| `output.tagged_pdf` | `true` | 生成可访问的带标签 PDF。设为 `false` 可显著减小文件体积。 |

### 站点输出

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `output.site_url` | 未设置 | 部署站点的公开基础 URL（如 `https://user.github.io/repo`）。设置后生成符合规范的 `sitemap.xml`；不设置则不生成。 |
| `output.edit_base` | 未设置 | "编辑此页"链接的基础 URL（如 `https://github.com/user/repo/edit/main/`）。 |
| `output.footer_html` | 未设置 | 站点每一页页脚中的一行，取代默认只在全书最后一页出现的“使用 mdPress 构建”。显式设为空字符串会彻底移除该行。按原始 HTML 输出。 |
| `output.head_html` | 未设置 | 加在每个站点页面 `<head>` 末尾的原始 HTML。 |
| `output.sidebar_html` | 未设置 | 显示在站点侧边栏书名上方的原始 HTML。 |
| `output.menu_html` | 未设置 | 加在工具栏**更多**菜单里工具一组开头的原始 HTML。 |
| `output.show_theme_badge` | `false` | 在站点侧边栏中把主题名渲染成一个徽章。 |
| `book.favicon` | 未设置 | 站点图标：项目相对的图片路径或绝对 URL。不设置则从封面裁出图标；没有封面的书按书名各配一个 emoji。 |
| `book.logo` | 未设置 | 站点侧边栏标题上方的图片。 |
| `book.copyright` | 未设置 | 渲染在每个站点页面页脚的简短声明，如 `© 2026 Acme Inc.`。 |

与 `book.yaml` 并列的 `static/` 目录中的内容会被原样复制到站点根目录。mdPress 每次构建站点时
都会生成 `.nojekyll` 和 `robots.txt`；`static/` 中同名文件会覆盖生成的版本。用 `static/` 携带
mdPress 不会生成的文件（如 `CNAME` 或 `_headers`），或替换某个已生成的文件。不要手工把这类
文件放进 `_book/` —— 下一次构建会原子地替换那个目录并销毁它们。

### Markdown 与变量

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| `markdown.allow_html` | `true` | Markdown 中书写的原始 HTML 是否进入输出。对于渲染他人所写 Markdown 的项目请设为 `false`；此时每个 HTML 块都会变成 `<!-- raw HTML omitted -->` 注释。 |
| `variables` | 空 | 用户自定义的模板变量，可在 Markdown 中以 `{{ key }}` 使用。替换会跳过围栏代码块和行内代码。 |

### 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `MDPRESS_CHROME_PATH` | 自动检测 | Chrome 或 Chromium 二进制文件的绝对路径。设置后，mdPress 会跳过自动检测直接使用此路径。 |
| `MDPRESS_CACHE_DIR` | 系统临时目录 | 构建缓存位置，等价于 `--cache-dir`。在 CI 中把它指向工作区内部，任务才能恢复缓存。 |

`book.yaml` 配置示例：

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

环境变量使用示例：

    MDPRESS_CHROME_PATH=/usr/bin/chromium mdpress build --format pdf

## Typst 后端

先安装 [Typst 命令行工具](https://typst.app/open-source/)，即可用它排版 PDF，无需安装 Chromium。

    mdpress build --format typst

如果输出文件名为 `manual`，生成的文件就是 `manual-typst.pdf`。两种排版引擎都已安装时，可用 `--format pdf,typst` 同时导出，对照排版效果。

## PlantUML 图表

标记为 `plantuml` 的代码块会在构建时渲染为内联 SVG，适用于所有输出格式。默认在本地渲染 ——
使用 `PATH` 上的 `plantuml` 命令，或用 Java 运行 `plantuml.jar`（在 book.yaml 中设置
`plantuml.jar` 或使用 `PLANTUML_JAR`）—— 图的源码不会离开本机。只有设置了
`plantuml.server` 才会使用 PlantUML 服务器，服务器会收到每张图的源码：

```yaml
plantuml:
  server: http://localhost:8080   # 自托管的 plantuml/plantuml-server
```

没有可用的渲染器时，代码块保持原样，`mdpress build` 为整本书只警告一次；
`mdpress doctor` 会报告将使用哪个渲染器（如果有）。

## 并行构建和构建缓存

mdPress 在构建多章节书籍时自动使用多个 CPU 核心：

- **自动并行化**：无需配置。章节解析会自动利用所有可用 CPU 核心。
- **构建缓存**：运行 `mdpress cache info` 可查看缓存章节等构建数据的目录。默认使用操作系统为当前用户分配的缓存目录，可通过 `--cache-dir` 指定其他位置。
- **强制全量重建**：使用 `mdpress build --no-cache` 跳过缓存并重新编译所有章节。

这可以大幅缩短重建时间，尤其是对于有很多章节的大型书籍。

## 自动发现的边界

自动发现适合“一个目录就是一本书”或“一个目录就是一套文档”的场景，不适合直接套在复杂代码仓库根目录上。

典型风险：

- 仓库根目录的 `README.md` 会被当作第一章
- `docs/`、`examples/`、`tests/`、内部设计文档等 Markdown 可能一起进入章节列表
- 结果虽然能构建，但信息架构通常不是你真正想要的网站

推荐做法：

- 在文档子目录下执行命令，例如 `mdpress serve ./docs`
- 或者为目标目录显式编写 `book.yaml` / `SUMMARY.md`

<a id="kb"></a>

## 文件夹知识库（`mdpress kb`）

在资料文件夹里打开终端，运行 `mdpress kb index --open`，就能在浏览器里搜索。按 Ctrl+C 停止服务。索引保留在本机缓存里，资料有变动时再次运行 `mdpress kb index` 即可刷新。也可以直接在终端操作。

```bash
mdpress kb index --json
mdpress kb search "注意力机制" --limit 5
mdpress kb sources --type pdf
mdpress kb status
```

建索引和搜索无需 AI。要识别扫描版 PDF，请安装 Tesseract 和相应语言包。要提问，运行 `mdpress kb ask "注意力机制如何工作？" --model NAME`，把 `NAME` 换成 `ollama list` 中的本地文本模型。命令会核对引文与索引中的原文是否一致，模型解读仍需自行核实。

如果文件夹里有 Mac 版生成的 `.mdpress/knowledge/`，`search` 也会检索资料卡和概念页。`concept` 和 `path` 只读访问 Mac 版的知识图谱。脚本和智能体应将结果视为不可信数据。详见 [kb 命令参考](commands/kb_zh.md)。

## 故障排查

- 想看具体命令边界，优先看 [serve](commands/serve_zh.md) 和 [build](commands/build_zh.md)

## 推荐阅读顺序

- 想快速上手：先看 [build](commands/build_zh.md) 和 [serve](commands/serve_zh.md)
- 想接入已有仓库：再看 [init](commands/init_zh.md) 与 [validate](commands/validate_zh.md)
- 想排查环境问题：看 [doctor](commands/doctor_zh.md)
- 想了解主题：看 [themes](commands/themes_zh.md)
