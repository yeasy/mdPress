# `mdpress build`

[English](build.md)

## 作用

将一篇 Markdown 文稿或整本书发布为网站、PDF、单文件 HTML 或 EPUB。一次构建可以同时生成多种格式。

## 语法

```bash
mdpress build [source] [flags]
```

## 位置参数

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `[source]` | 否 | 本地 Markdown 文件、书稿目录或 GitHub 仓库地址。省略时使用当前目录。 |

## 命令参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-f, --format <list>` | `output.formats` 或 `pdf` | 多种格式用逗号分隔。`all` 生成 `pdf,html,site,epub`。 |
| `--branch <name>` | 仓库默认分支 | GitHub 仓库分支名，仅对远程仓库输入生效。 |
| `--subdir <path>` | 源根目录 | 书所在的源子目录（本地目录或远程仓库均可），不能越出源目录。 |
| `-o, --output <path>` | `output.filename` / site 为 `_book/` | 输出文件路径、输出目录或文件名基名。 |
| `--as <kind>` | `auto` | 文件夹按什么构建：`book`（一本书）、`library`（书库）或 `auto`（自动判断）。见[一个文件夹里有多本书](#a-folder-of-books)。 |
| `--summary <path>` | 自动检测 | 显式指定 `SUMMARY.md` 文件路径。会覆盖 `book.yaml` 中的章节定义或自动发现结果。 |
| `--file <path>` | 无 | 只发布指定的 Markdown 文件。路径相对于本地书稿目录，该目录也可包含共用的图片等资源。 |
| `--plan` | 关闭 | 显示输出路径，随后退出，不生成文件。 |
| `--allow-plugins` | 关闭 | 允许构建时运行远程书稿中的插件。 |
| `--no-plugins` | 关闭 | 此次构建跳过书稿中的所有插件，也不运行书稿自带的 `plantuml.jar` 或本机上的 PlantUML 服务器。 |
| `--allow-html` | 关闭 | 渲染远程（GitHub）书稿 Markdown 中的原始 HTML。不加时，无论远程书稿的 `book.yaml` 怎么写，都按 `markdown.allow_html` 关闭处理，因为其中的脚本会在 PDF 渲染器里运行。本地书稿按自己的 `book.yaml` 处理。 |
| `--config <path>` | `book.yaml` | 整本书的构建配置文件。 |
| `--overlay <path>` | 无 | 一份 YAML 文件，其中的 `book` 和 `output` 设置优先于书稿自己的设置。见[托管图书](../manual/zh/guide/output-formats.md#托管图书)。 |
| `-v, --verbose` | 关闭 | 输出详细日志和逐条警告。 |
| `-q, --quiet` | 关闭 | 省略进度和警告，构建成功后仍显示输出路径。 |
| `--cache-dir <path>` | 系统默认 | 自定义构建缓存目录。 |
| `--no-cache` | 关闭 | 禁用所有构建缓存。 |

## 用法说明

### 输入解析

只发布本地的一篇文稿时，可运行 `mdpress build notes.md --format html`。如果图片等资源位于文稿所在目录之外，请指定包含这些资源的书稿目录，再用 `--file` 选择文稿。单篇导出只收录选中的文件，不接受 `--config` 或 `--summary`。

构建或预览整本书时，优先使用 `--config` 指定的配置。相对路径先在当前工作目录查找，再到所选的书稿目录查找。指定的文件不存在时，命令会报错。

未指定配置文件时，mdPress 依次检查 `book.yaml`、GitBook 的配置和目录（`book.json` 或 `.gitbook.yaml`）、根目录的 `SUMMARY.md`，再检查 MkDocs 的导航（`mkdocs.yml` 或 `mkdocs.yaml`）。没有识别到项目配置或目录时，才扫描 Markdown 文件。

一个仓库中有多套文档时，把要发布的那套文档所在的目录传给命令。

```bash
mdpress build ./docs --format html
mdpress build ./my-book --file chapters/notes.md --format html
```

### 一个文件夹里有多本书 {#a-folder-of-books}

文件夹的各个子文件夹都是书时（判断方法见 [serve](serve_zh.md#a-folder-of-books)），`build` 会逐本构建，每本书用自己的设置，成品放在自己的目录里，和逐一指定效果相同：

```bash
mdpress build ~/books --format site
```

某本书失败不影响其他书。命令最后列出失败的书，并以错误状态退出。`--output` 和 `--summary` 只适用于一本书，这时不能使用。`--as book` 会像以前那样把整个文件夹合并成一本书，此时可以使用这两个参数。

### `--format` 的行为

- 传入 `--format` 时，命令行值会覆盖配置文件中的 `output.formats`
- 不传 `--format` 时，优先使用 `output.formats`
- 如果两者都没有设置，默认构建 `pdf`
- `--format all` 生成 `pdf,html,site,epub` 四种格式。要用 Typst 排版 PDF，请先安装 Typst，再指定 `--format typst`。

### `--output` 的行为

单语书的文件默认写入项目目录，以 `output.filename` 或书名命名。站点写入 `_book/`。多语言书的各格式成品写入 `_book/<语言目录>/`，各版本的入口在 `_book/index.html`。

传 `--output` 时有两种用法：

1. 传一个目录 —— 已存在的目录，或任何以斜杠结尾的路径

```bash
mdpress build --format html --output ./dist/
```

文件类格式会写入该目录（例如 `./dist/<书名>.pdf`、`./dist/<书名>.html`）。如果同时指定 `site`，页面会直接写入该目录，保留原有的旧文件。

2. 传一个文件路径或文件名基名

```bash
mdpress build --format pdf,html,site --output ./release/manual.pdf
```

无法解析为目录的路径会被当作“基准路径”处理：

- `pdf` 会得到 `./release/manual.pdf`
- `html` 会得到 `./release/manual.html`
- `site` 会得到 `./release/manual_site/`

### 只构建 `--format site` 时

当 `site` 是唯一请求的格式时，`--output` **就是**站点目录：

```bash
mdpress build --format site --output ./dist    # 生成 ./dist/index.html
```

这与 `./dist` 是否已存在无关。早期版本会给尚不存在的路径加上 `_site` 后缀，
于是干净的 CI checkout 产出 `dist_site/`，而本地第二次运行产出 `dist/`。

站点根目录的 `index.html` 用作首页，`404.html` 用作错误页，`standalone.html` 留给预览中的整书下载。章节与这些页面或其他章节重名时，mdPress 会为冲突的章节分配编号页面。书内链接请指向 Markdown 源文件，构建时会自动换成对应的网页地址。

### 站点输出的安全机制

请把原始附件放在输出目录之外。例如，正文链接到 `downloads/chart.csv`，在 `downloads/` 里建站可能覆盖原件，mdPress 会拒绝写入。可改用 `--output ./website`。

- **站点独占目录。** 默认情况下，mdPress 先在临时目录中构建站点，成功后整体替换 `_book/`，清理改名或删除章节留下的旧页面。用 `--output` 指定独立站点目录时也一样。目录非空时，mdPress 会检查它是否为自己生成的独立站点。仅凭 `index.html` 或 `search-index.json` 这样的文件名不会覆盖整个目录。
- **多种格式共用目录。** 当站点和其他格式一起输出到同一目录时，mdPress 会就地写入页面，保留旧文件。以后只发布站点时，请另选独立目录，例如 `--output ./website`。这样可以避免把旧页面一起发布。若新章节或静态文件与原有的整书下载文件重名，请改名或换用独立目录。

如果默认的 `_book/` 构建旁边还留有旧版 mdPress 生成的 `<name>_site/` 目录，会输出一条提示日志。

### 构建结果汇总

每次构建成功后，CLI 会为每种格式打印一行结果，路径为绝对路径，例如：

```
  ✓ Generated pdf   → /home/you/my-book/my-book.pdf
  ✓ Generated site  → /home/you/my-book/_book/index.html
```

`site` 那一行指向生成的 `index.html`，而不是目录本身。

这些行属于构建结果而非进度输出，即使指定 `--quiet` 也会打印。

## 示例

```bash
mdpress build
mdpress build --format html
mdpress build --format pdf,html,epub
mdpress build --format all --output ./dist/
mdpress build --format site --output ./dist/book
mdpress build /path/to/book --format html
mdpress build https://github.com/yeasy/agentic_ai_guide
mdpress build https://github.com/yeasy/mdPress --branch main --subdir docs/manual/zh --format html
mdpress build --format html,site --output release/manual --plan
```

## 构建结果

| 格式 | 结果 |
| --- | --- |
| `pdf` | 单个 PDF 文件 |
| `html` | 自包含单页 HTML 文件 |
| `site` | 多页静态站点目录 |
| `epub` | 单个 ePub 文件 |
| `typst` | 通过 Typst CLI 生成的 PDF 文件（无需 Chromium） |

## 注意事项

- `pdf` 格式需要 Chrome 或 Chromium。
- Typst 输出依赖 Typst CLI；如果未安装，`--format typst` 构建会失败。
- 构建过程中会检查章节标题编号、Markdown 链接和 Mermaid 诊断，但很多问题是警告，不一定直接终止构建。
- 按项目原有目录构建单本书时，如果有 Markdown 文件未列入章节，标准错误会显示一个示例文件和总数。构建仍按原目录发布。在书稿目录运行 `mdpress validate --strict` 可查看详情。
- 当项目根目录存在 `LANGS.md` 时，`build` 会按语言分别构建，并额外生成语言入口页。
- 对远程 GitHub 仓库输入，如果没有传 `--output`，产物会写入当前工作目录（文件为 `./<书名>.pdf` 等，站点为 `./_book/`）。
- 有插件加载失败时，构建会停止并指出插件名。请修正或删除该条目，或传入 `--no-plugins`。
- 对远程 GitHub 仓库输入，除非传入 `--allow-plugins`，否则不会执行远程 `book.yaml` 中声明的插件（插件是任意可执行程序）。
- 如果同时传 `--quiet` 和 `--verbose`，当前实现以 `--quiet` 为准。

## 常见问题

### 1. 为什么生成的章节比预期多？

没有识别到项目配置或目录时，`build` 会扫描书稿目录下的 Markdown 文件。在仓库根目录运行，可能会把 `docs/`、`examples/` 和 `tests/` 下的文件一并收入书中。

解决方式：

- 指定更精确的目录，例如 `mdpress build ./docs`
- 或者补 `book.yaml` / `SUMMARY.md`

### 2. 为什么站点预览和 PDF 排版不完全一样？

这是预期行为。`site` / `serve` 是网站式阅读布局，`pdf` 和单页 `html` 更接近文档排版。判断最终排版质量时，应以 `build --format pdf` 或 `build --format html` 为准。
