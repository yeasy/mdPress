# `mdpress serve`

[English](serve.md)

## 作用

构建本地预览站点并启动 HTTP 服务。适合在写作过程中持续预览内容，文件变化后会自动重建并刷新页面。

## 语法

```bash
mdpress serve [source] [flags]
```

## 位置参数

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `[source]` | 否 | 本地书稿目录、存放多本书的文件夹或 GitHub 仓库地址。省略时使用当前目录。 |

## 命令参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--host <addr>` | `127.0.0.1` | HTTP 监听地址。默认只接受本机访问；如果要暴露给局域网或绑定到特定网卡地址，需要显式传入，例如 `0.0.0.0`。 |
| `--port <number>` | `9000` | HTTP 服务端口。未显式指定时，会从 `9000` 开始自动寻找可用端口。 |
| `-o, --output <dir>` | `<project>/_book` | 预览站点输出目录。 |
| `--open` | 关闭 | 启动后在浏览器中打开预览。 |
| `--edit` | 关闭 | 在浏览器中原地编辑正文或编辑整章 Markdown 源码。仅适用于本地书稿和回环地址，不能与 `--allowed-host` 同用。 |
| `--allowed-host <name>` | 无 | 预览服务器额外接受的主机名，例如你自己控制的隧道或反向代理（可重复）。`localhost`、回环地址和 `--host` 地址总是允许。 |
| `--as <kind>` | `auto` | 文件夹按什么打开：`book`（一本书）、`library`（书库）或 `auto`（自动判断）。见[一个文件夹里有多本书](#a-folder-of-books)。 |
| `--summary <path>` | 自动检测 | 显式指定 `SUMMARY.md` 文件路径。会覆盖 `book.yaml` 中的章节定义或自动发现结果。 |
| `--branch <name>` | 仓库默认分支 | GitHub 仓库分支名，仅对远程仓库输入生效。 |
| `--subdir <path>` | 源根目录 | 书所在的源子目录（本地目录或远程仓库均可），不能越出源目录。 |
| `--allow-plugins` | 关闭 | 执行远程项目 `book.yaml` 中声明的插件（任意代码）。本地项目始终执行插件。有插件加载失败时，预览不会启动。 |
| `--allow-html` | 关闭 | 渲染远程项目 Markdown 中的原始 HTML。不加时，无论远程项目的 `book.yaml` 怎么写，预览都按 `markdown.allow_html` 关闭处理，因为其中的脚本会在预览页面里运行。本地项目始终渲染，除非 `book.yaml` 将其关闭。 |
| `--config <path>` | `book.yaml` | 项目配置文件。 |
| `-v, --verbose` | 关闭 | 输出详细日志。 |
| `-q, --quiet` | 关闭 | 只输出错误。 |
| `--cache-dir <path>` | 系统默认 | 自定义构建缓存目录。 |
| `--no-cache` | 关闭 | 禁用所有构建缓存。 |

## 用法说明

### 预览内容

在本地书稿目录运行 `mdpress serve --edit`，打开终端显示的地址。点击正文即可原地编辑。要修改整章，可以点击右上角的 **Markdown 源码** 图标。加上 `--open` 可自动打开浏览器。编辑多语言书时，先用 `--subdir` 选择一种语言，例如 `mdpress serve --subdir zh --edit --open`。回到终端按 Ctrl+C 可停止预览。

如果另一处同时改了章名、删掉了你正在编辑的段落或调整了段落顺序，预览可能无法保存。请在关闭标签页前复制草稿，重新打开最新章节，核对位置后再粘贴。

### 一个文件夹里有多本书 {#a-folder-of-books}

指定的文件夹里每个子文件夹各是一本书时，`serve` 会把它作为书库打开：

```bash
mdpress serve ~/books
```

首页是书架，列出每本书的封面和书名。没有封面的书会配上一张印着书名的布面封面。放在下一层文件夹里的书，例如 `~/books/languages/go`，会归在该文件夹的名字下面。点开一本就能阅读，侧栏书名上方的“书架”可以返回。

- 文件夹本身不是书，而且至少有两个子文件夹是书时，mdPress 会认出它是书库。含有 `book.yaml`、`SUMMARY.md` 或其他 mdPress 能读取的项目文件的文件夹算一本书，其余文件夹和零散文件不显示。
- 每本书在第一次打开时才构建，需要不到一秒到几秒。此后和普通预览一样，随文件变化自动更新。新加的书在回到书架时出现。
- 读到哪里由浏览器记住，书架会带你回到那一章。浏览器按地址和端口分别保存，请使用相同的地址和端口。
- 搜索查找书名和文件夹名，输入的每个词都要匹配，顺序不限。按 `/` 开始搜索，用方向键在书之间移动，按回车打开。
- 不会向书稿目录写入任何文件。各书的站点放在缓存里，服务停止时删除。指定 `--output` 时，每本书在其中各占一个文件夹。
- `--edit`、`--open`、`--host` 和 `--allowed-host` 对所有书都有效。只能逐个语言编辑的多语言书，在书架上只供阅读。
- 某本书构建失败时，它的页面会说明原因，其他书不受影响。

mdPress 没有把文件夹认作书库时，例如一堆代码项目中夹着几份手册，可以加 `--as library`。`--as book` 会像以前那样，把整个文件夹合并成一本书。用 `--config` 或 `--summary` 指定的始终是一本书。

### 自动发现范围

没有识别到项目配置或目录时，`serve` 会扫描书稿目录下的 Markdown 文件。

这意味着：

- 在纯文档目录里执行 `mdpress serve`，通常效果符合预期
- 在代码仓库根目录直接执行 `mdpress serve`，可能会把 `README.md`、`docs/`、`examples/`、`tests/`、内部设计文档等一起纳入预览

如果你只想预览正式文档，建议优先使用下面两种方式之一：

```bash
mdpress serve ./docs
mdpress serve --config ./docs/book.yaml ./docs
```

或者在目标目录中显式提供 `book.yaml` / `SUMMARY.md`，限制章节范围和顺序。

### 输出目录

预览默认写入项目下的 `_book/`。站点独占这个目录时，重建会整体替换目录。若之前同时导出了站点和单文件 HTML 或 EPUB，刷新预览会保留各语言的下载文件。请将原稿和附件放在预览目录之外。用 `--output ./preview` 可以单独指定预览目录。

```bash
mdpress serve
mdpress serve --open
mdpress serve --output ./preview
```

如果没有显式传 `--port`，`serve` 会从 `9000` 开始向上尝试，直到找到一个可用端口。

在同一个浏览器里，不同端口的预览共用主题、字号、行距、双页阅读和侧栏宽度。

### 网络监听

默认情况下，`serve` 监听在 `127.0.0.1`，因此只有本机可以访问预览页面。

如果你确实要暴露给其他机器，或者绑定到某个明确的地址，需要显式传入 `--host`：

```bash
mdpress serve --host 0.0.0.0
mdpress serve --host 192.168.1.10 --port 9000
```

### 配置加载

构建或预览整本书时，优先使用 `--config` 指定的配置。相对路径先在当前工作目录查找，再到所选的书稿目录查找。指定的文件不存在时，命令会报错。

未指定配置文件时，mdPress 依次检查 `book.yaml`、GitBook 的配置和目录（`book.json` 或 `.gitbook.yaml`）、根目录的 `SUMMARY.md`，再检查 MkDocs 的导航（`mkdocs.yml` 或 `mkdocs.yaml`）。没有识别到项目配置或目录时，才扫描 Markdown 文件。

自动发现模式下会跳过隐藏目录、`node_modules`、`vendor`、`_book`，但不会自动识别“哪些 Markdown 只是仓库说明、哪些才是正式章节”。

## 示例

```bash
mdpress serve
mdpress serve --open
mdpress serve --host 0.0.0.0
mdpress serve --port 9000
mdpress serve --port 3000
mdpress serve --output ./preview
mdpress serve /path/to/book
mdpress serve ~/books
mdpress serve ~/projects --as library
mdpress serve https://github.com/yeasy/agentic_ai_guide
```

## 注意事项

- `serve` 支持 GitHub 仓库 URL。自 v0.7.12 起还支持 `--branch` 和 `--subdir`，可预览远程仓库的非默认分支或子目录。
- 文件监听会忽略生成产物（`_book/`、`*_site/`、`--output` 指定的目录以及临时交换目录），因此重建不会再次触发自身。
- 对远程仓库输入，如果没有显式指定 `--output`，当前实现会把预览产物写到临时目录；进程退出后，这些文件通常也会被清理。
- 默认只监听 `127.0.0.1`，不会自动暴露给局域网；如需对外访问，必须显式传入 `--host`。
- 默认不会自动打开浏览器；只有显式传入 `--open` 才会打开。
- 要检查分页和打印边距，请运行 `mdpress build --format pdf`，再打开生成的 PDF。
- `serve` 主要用于本地阅读体验，不会生成 PDF 或 ePub。
- 如果同时传 `--quiet` 和 `--verbose`，当前实现以 `--quiet` 为准。

## 常见问题

### 1. 为什么页面里出现了很多我不想预览的 Markdown？

在含有多套文档、又缺少书稿目录配置的仓库中，从根目录启动预览可能会收入其他项目的 Markdown 文件。

优先解决方式：

- 改成 `mdpress serve ./docs`
- 或者补一份 `book.yaml` / `SUMMARY.md`

### 2. 为什么预览布局看起来像“文档页边距”和“网站侧边栏”混在一起？

多页预览站点和 PDF/单页 HTML 的布局目标不同。`serve` 侧重网站式浏览，而不是打印排版。站点模式应以导航、宽度和可读性为主，不应直接拿来判断 PDF 最终效果。

### 3. 图片不显示怎么办？

优先检查：

- Markdown 里的相对路径是否相对当前章节文件而不是仓库根目录
- 图片文件是否真实存在
- 是否在预览远程仓库且网络资源不可用

如果是远程图片，建议优先结合 `mdpress validate` 和 `mdpress doctor` 一起排查。
