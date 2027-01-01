# CLI 命令参考

本页汇总当前 CLI 提供的命令和标志。

## 全局标志

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `--config <path>` | `book.yaml` | 项目配置文件。 |
| `--cache-dir <path>` | OS 默认 | 覆盖缓存目录。 |
| `--no-cache` | off | 禁用运行时缓存。 |
| `-v, --verbose` | off | 显示详细日志。 |
| `-q, --quiet` | 关闭 | 省略进度和警告，`build` 等命令仍显示结果。 |
| `--version` | - | 打印版本号。 |

构建或预览整本书时，优先使用 `--config` 指定的配置。相对路径先在当前工作目录查找，再到所选的书稿目录查找。指定的文件不存在时，命令会报错。

## 核心命令

### `build`

```bash
mdpress build [source] [flags]
```

从当前目录、其他本地目录或 GitHub 仓库构建整本书。只发布一篇 Markdown 文稿，可运行 `mdpress build notes.md --format html`。

主要标志：

- `-f, --format` 可接受多种格式，以逗号分隔。`--format all` 生成 `pdf,html,site,epub` 四种格式。要用 Typst 排版 PDF，请先安装 Typst，再指定 `--format typst`。 省略时使用 `output.formats`，未配置时默认生成 `pdf`。
- `--file` 可指定本地书稿目录中的一篇文稿，例如 `mdpress build ./my-book --file chapters/notes.md --format html`。书稿目录可包含共用的图片等资源。单篇导出不接受 `--config` 或 `--summary`。
- `--branch` 选择 GitHub 源的分支；未指定源时会被拒绝。
- `--subdir` 指定书籍在源中的目录（未指定源时相对于当前目录），该目录必须存在且位于源之内。
- `--as` 指明文件夹是一本书（`book`）还是书库（`library`），默认自动判断。[一个文件夹里有多本书](../guide/live-preview.md#a-folder-of-books)时，逐本构建到各自的目录，不能使用 `--output` 和 `--summary`。
- `-o, --output` 设置输出目标：已存在的目录（或以斜杠结尾的路径）会接收各格式文件，站点页面直接写入该目录；其他路径作为文件名基名（`manual.pdf`、`manual.html`、`manual_site/`）。当 `site` 是唯一请求的格式时，该路径会被原样当作站点目录（`--format site -o ./dist` 生成 `dist/index.html`）。不传 `--output` 时，站点格式输出到项目目录下的 `_book/`。
- 站点不会覆盖书稿：输出目录就是书稿目录、包含书稿或位于章节目录中，或者里面有不是 mdPress 生成的 Markdown 文件和图片时，构建会在写入前停止。请使用单独的目录，例如 `_book`。
- `--plan` 列出各成品的最终路径后退出。例如，`mdpress build --format html,epub,site --output release/manual --plan` 可在导出前核对文件名和站点入口。
- `--plan --json` 列出实际署名、章节、未入选文稿、下载附件、检查结果和内容摘要。多语言项目按语言列出。实建时加 `--expect-digest=<摘要>`，可在检查后内容发生变化时中止。请沿用同一组格式和选项。
- `--chapter intro.md --chapter usage.md` 按指定顺序收录普通目录中的文稿。仅适用于没有配置文件和显式目录的本地书稿，不能与 `--file` 混用。
- `--author="作者名"` 覆盖本次署名，`--author=` 匿名。两者均不修改书稿配置。
- `--attachments references` 仅保留受支持的本地下载链接的文字。`--attachments include` 附上原件，包括标注为出处的文件。省略该选项时，普通链接附上原件，出处只保留文字。PDF 和 Typst PDF 只保留本地附件的文字，单独导出时不要求提供原件。
- `--strict` 在写入前拦截内容错误和无效的小节锚点。可省略署名，未编入目录的文稿仍会列出。
- `--overlay` 指定一份 YAML 文件，其中的 `book` 和 `output` 设置优先于书稿自己的设置，适合网站在不改动书稿的情况下托管图书。见[托管图书](../guide/output-formats.md#托管图书)。
- `--summary` 只收录指定目录列出的章节。即使书稿含 `LANGS.md`，也不会展开为多本书。另选的配置文件若明确列出章节，也按该清单生成一本书。
- `--language` 只导出 `LANGS.md` 列出的一种语言。用 `--language=.` 选择与 `LANGS.md` 同目录的版本，或用 `--language=en` 选择 `en/` 子目录。不能与 `--summary`、`--chapter` 或 `--file` 一起使用。请为单语版选择独立的输出位置。
- 重发多语言网站时，所有语言生成成功后才替换旧站。共享目录中的旧附件可能保留，`--quiet` 会隐藏警告。对外交付时请用 `--strict`，或将成品生成到独立的空目录。若换站和自动恢复都失败，请按报错中的路径找回旧站。
- `--allow-plugins` 允许运行远程书稿中的插件，`--no-plugins` 跳过书稿中的所有插件，也不运行书稿自带的 `plantuml.jar` 或本机上的 PlantUML 服务器。
- `--allow-html` 渲染远程书稿 Markdown 中的原始 HTML。不加时，远程书稿的原始 HTML 会被省略。

中断构建（Ctrl+C）会在下一个阶段边界停止，并以状态码 130 退出。已经完成的格式会被保留并列出；被中断的构建只写了一部分的文件会被删除。

### `serve`

```bash
mdpress serve [source] [flags]
```

启动实时预览服务器。

它接受当前目录、本地目录或 GitHub URL。

主要标志：

- `--host` 指定监听地址，默认是 `127.0.0.1`。使用反向代理时，可用 `--allowed-host` 添加主机名。
- `--port` 指定端口。省略时从 `9000` 开始寻找可用端口。
- `-o, --output` 设置预览输出目录（默认 `_book/`）。
- `--open` 自动打开浏览器。加上 `--edit` 后可以在浏览器中编辑本地书稿。点击正文即可原地编辑，也可用 **Markdown 源码** 图标编辑整章。编辑时须监听回环地址，不能同时指定 `--allowed-host`。按 Ctrl+C 停止预览。
- `--as` 指明文件夹是一本书（`book`）还是书库（`library`），默认自动判断。[一个文件夹里有多本书](../guide/live-preview.md#a-folder-of-books)时，首页是书架。
- `--summary` 从指定的 `SUMMARY.md` 加载章节。
- `--branch` 选择 GitHub 源的分支；未指定源时会被拒绝。
- `--subdir` 指定书籍在源中的目录（未指定源时相对于当前目录），该目录必须存在且位于源之内。
- `--no-plugins` 在预览和下载单文件网页时都停用书稿插件。
- `--allow-plugins` 执行远程项目 `book.yaml` 中声明的插件。
- `--allow-html` 渲染远程项目 Markdown 中的原始 HTML。

### `init`

```bash
mdpress init [directory] [-i]
```

为已有 Markdown 文件生成 `book.yaml`。在空目录运行时，还会创建示例章节。语言取自 README，没有 README 时按章节正文识别。加上 `-i, --interactive` 可依次设置书名、作者、语言和主题。

### `quickstart`

```bash
mdpress quickstart [directory] [--lang en-US|zh-CN] [--blank] [--force]
```

在 `my-book` 或指定目录创建示例书。用 `--lang zh-CN` 生成中文内容，默认语言为英语。指定 `--blank` 可从单章书稿 `chapter.md` 开始写。`--force` 允许使用非空目录，如果要创建的书稿文件已存在，命令会停止。

### `validate`

```bash
mdpress validate [directory] [flags]
```

验证配置、被引用的文件、图像、章节链接以及页内锚点。它还会报告没有被任何章节列表收录的
Markdown 文件，以及被列为多个章节的文件。

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `--report <path>` | — | 将校验报告写入 `.json` 或 `.md` 文件 |
| `--strict` | off | 只要出现任何告警（而不只是错误）就以非零状态退出 |

不加 `--strict` 时只有错误会让运行失败，因此告警 —— 重复的章节条目、无法识别的配置键 ——
仍然以 0 退出。把 validate 用作 CI 门禁时请加上 `--strict`：

```bash
mdpress validate --strict
```

### `config show`

```bash
mdpress config show [directory] [flags]
```

打印这个项目在构建时实际会使用的配置：应用默认值之后的 `book.yaml` 设置（没有 `book.yaml`
时则是自动发现推断出的设置），外加一个 `resolved` 小节，说明加载了哪个配置文件、主题来自
哪里、样式覆盖之后渲染器收到的排版参数，以及每种请求的格式将写入哪个文件。

遇到“我明明设置了却没生效”时就用这个命令。

多语言项目的 `resolved.languages` 分别列出语言名称、源目录、章节数和各格式的成品路径。

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `-f, --format <yaml\|json>` | `yaml` | 输出编码 |

```bash
mdpress config show
mdpress config show ./my-book
mdpress config show --config release.yaml

# 脚本化
mdpress config show --format json | jq -r .style.theme
mdpress config show --format json | jq -r .resolved.artifacts.pdf
```

### `cache info` / `cache clear`

```bash
mdpress cache info
mdpress cache clear
```

mdPress 会缓存解析后的章节、排好的公式以及其他构建中间产物，使未改动的章节不必重新渲染。`cache info`
打印缓存位置、条目数和占用大小，不会创建或改动任何东西；`cache clear` 删除缓存条目。两周未使用的
条目会被自动清理，所以这个命令用于立刻回收空间，或强制一次完全冷启动的重建。

缓存位置由 `--cache-dir` 或 `MDPRESS_CACHE_DIR` 决定；`--no-cache` 只让单次命令绕过缓存，
不会删除任何东西。

`cache clear` 只删除 mdPress 自己创建的内容：它的子目录（`parsed-chapters/`、`images/`、
`chrome-runtime/`、已渲染的 `plantuml/` 与 `mermaid/` 图表、`pdf-toc-pages/`、`knowledge-index/`、Mac 应用的 `reader-previews/`），以及清空后的缓存目录本身。如果该目录没有被标记为 mdPress 缓存（即没有注明
mdPress 的 `CACHEDIR.TAG` 文件），且其中还有其他内容（例如在书籍项目里使用 `--cache-dir .`，
或指向 `~/.cache` 这样的共享目录），则不会删除任何东西，命令会报错退出。请为缓存使用一个专用目录。

## doctor

检查环境与系统就绪情况。

```bash
mdpress doctor [directory] [flags]
```

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `-r, --report <path>` | — | 将诊断报告写入 `.json` 或 `.md` 文件 |
| `--strict` | off | 当任何错误级检查失败时以非零状态退出（可用作 CI 门禁） |

```bash
# 检查环境
mdpress doctor

# 生成 JSON 报告
mdpress doctor --report report.json

# 在 CI 中让错误级检查导致任务失败
mdpress doctor --strict

# 检查特定项目
mdpress doctor ./docs
```

检查项：平台/OS、Go 安装、Chrome/Chromium 与 Typst 可用性、CJK 字体、git、网络、磁盘空间、缓存目录、已声明的插件、配置有效性、章节和图像引用。

详见 [doctor.md](../troubleshooting/doctor.md)。

## upgrade

检查并安装 mdpress 的新版本。

```bash
mdpress upgrade [flags]
```

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `--check` | off | 仅检查更新，不安装 |
| `--force` | off | 即使二进制归包管理器或容器镜像所有，也强制替换 |
| `--skip-checksum` | off | 跳过对下载内容的校验和与签名验证（不推荐） |
| `--allow-unverified` | off | cosign 和 Homebrew tap 都无法确认发布的校验和时仍然安装（不推荐） |
| `-v, --verbose` | off | 启用详细输出 |
| `-q, --quiet` | off | 仅打印错误 |

```bash
# 检查更新但不安装
mdpress upgrade --check

# 安装最新版本
mdpress upgrade

# 验证升级结果
mdpress --version
```

特性：自动平台检测、备份与恢复、语义化版本比较、进度反馈。支持 Linux、macOS 和 Windows 上的 x86_64 与 ARM64。

**包管理器安装。** 当 mdpress 归某个包管理器所有时，`upgrade` 不会改动它，而是打印应当执行的升级命令：
Homebrew 为 `brew upgrade --cask yeasy/tap/mdpress-cli`，`go install` 为 `go install github.com/yeasy/mdpress@latest`，
发布页的 `.deb`/`.rpm`/`.apk` 包（Linux 上位于 `/usr/bin` 的安装）对应 `apt`/`rpm`/`apk` 命令，
在 mdpress 容器镜像中则为 `docker pull`。`--force` 会无视这一点强制替换。通过符号链接安装的
（例如 `~/bin/mdpress` 指向某个带版本号的目录）会保留链接，被替换的是链接指向的文件。

**验证。** 下载内容会与发布页的 `checksums.txt` 比对，`checksums.txt` 还要由第二个来源确认，
因为能替换发布文件的人也能同时替换它。如果 `PATH` 中有
[cosign](https://docs.sigstore.dev/cosign/system_config/installation/)，会验证 `checksums.txt`
的签名；签名缺失或并非由 mdpress 发布工作流生成时，升级会被拒绝。没有 cosign 时，下载内容的
SHA-256 必须与 Homebrew tap 中 `mdpress-cli` cask 为同一版本列出的值一致；两者不一致时升级中止。
cask 只覆盖 macOS 和 Linux，并可能比发布晚几分钟更新，因此在 Windows 上，或 tap 尚未更新时，
需要安装 cosign，或传 `--allow-unverified` 只信任 `checksums.txt`。此时 `upgrade`
会打印手动验证签名的命令：

```bash
cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/vX.Y.Z \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt
```

**Windows。** Windows 上无法删除正在运行的程序，因此旧的二进制会保留为 `mdpress.exe.old`，
并在下一次运行 `mdpress upgrade` 时被删除。

## migrate

将 GitBook 或 HonKit 项目转换为 mdPress。

```bash
mdpress migrate [directory]
```

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `--dry-run` | off | 预览变更而不写入文件 |
| `--force` | off | 覆盖已有的 `book.yaml` 而非跳过 |

```bash
# 迁移 GitBook 项目
mdpress migrate ./gitbook-project
```

Git Sync 项目沿用 `.gitbook.yaml` 指定的内容目录和导航。旧项目可将 `book.json` 转换为 `book.yaml`。迁移命令转换 Markdown 中支持的 GitBook 标记，并为修改的文件保留 `.bak` 备份；已有备份时依次存为 `.bak.1`、`.bak.2`。加上 `--dry-run` 可先预览变更。

## import

将网页和本地 HTML、PDF、EPUB 文件转成可编辑的 Markdown 书稿。各份资料按传入顺序排列，每个网页或 HTML 文件成为一章。合并多份资料时，每份 PDF 或 EPUB 的章节都放在单独的文件夹里。

```bash
mdpress import <source>...
```

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `-o`、`--output` | 以书名命名 | 要新建的文件夹，必须尚不存在或为空 |
| `--title` | 网页标题、EPUB 标题或 PDF 文件名 | 书名 |
| `--author` | 网页或 EPUB 作者 | 作者 |
| `--no-images` | off | 图片保留网络链接，不保存副本 |
| `--json` | off | 以 JSON 输出结果 |

```bash
# 导入本地 PDF，在浏览器里编辑正文
mdpress import report.pdf -o report
mdpress serve report --edit --open
```

网页只保留正文和图片，去掉导航和评论。导入本地 HTML 时，mdPress 只复制网页所在文件夹及其子文件夹里的本地图片，跳过隐藏路径和符号链接。EPUB 保留章节、分部、封面和书内链接。导入的书稿设置 `markdown.allow_html: false`。

PDF 每个有文字的页面生成一章，保留原始页码。导入时会列出跳过的页面。要识别扫描件，请安装 [Tesseract](https://tesseract-ocr.github.io/tessdoc/Installation.html) 和相应语言包。默认识别英文和简体中文（`eng+chi_sim`），可用环境变量 `MDPRESS_OCR_LANG` 修改。请对照原文检查文字，尤其是表格和公式。PDF 内的图片不会复制到书稿中。

## themes

管理主题并查看主题信息。

```bash
mdpress themes <subcommand>
```

### `themes list`

列出可用主题。

```bash
mdpress themes list
```

### `themes show`

显示主题详情和配置选项。

```bash
mdpress themes show <theme-name>
```

### `themes preview`

生成所有内置主题的预览。

```bash
mdpress themes preview
# 输出：themes-preview.html
```

使用 `-o, --output <path>` 将预览写入自定义位置：

```bash
mdpress themes preview --output custom-preview.html
```

## completion

生成 shell 补全脚本。

```bash
mdpress completion <shell>
```

支持的 shell：`bash`、`zsh`、`fish`、`powershell`。

```bash
# Bash（写入 ~/.bashrc 可永久生效）
source <(mdpress completion bash)

# Zsh（写入 ~/.zshrc 可永久生效）
source <(mdpress completion zsh)

# Fish
mdpress completion fish > ~/.config/fish/completions/mdpress.fish

# PowerShell
mdpress completion powershell >> $PROFILE
```

## kb

在资料文件夹里打开终端，运行 `mdpress kb index --open`。搜索页只在本机运行，按 Ctrl+C 即可停止。也可以直接在终端搜索。

```bash
mdpress kb index
mdpress kb search "注意力机制" --limit 5
mdpress kb sources . --type pdf
mdpress kb status . --json
```

索引包含提取出的正文，保存在本机 mdPress 缓存中。增删或修改资料后，重新运行 `mdpress kb index` 即可刷新。支持 Markdown、纯文本、PDF、EPUB、HTML、DOCX 和 RTF。扫描版 PDF 需要安装 Tesseract 和相应语言包。请查看建索引时的警告，确认哪些页面或文件没有收录。

| 子命令 | 用途 | 常用参数 |
| --- | --- | --- |
| `kb index [folder]` | 建立或刷新索引，默认使用当前文件夹 | `--open` 打开浏览器，不能和 `--json` 同用 |
| `kb search <folder> <query>` | 搜索索引原文和已有的 Mac 版资料卡、概念页 | `--limit N`（默认 8）、`--full`（加搜 Mac 版提取的正文） |
| `kb ask <folder> <question>` | 依据本地索引中的原文回答问题 | `--model NAME`（必填） |
| `kb sources <folder>` | 列出索引文件和资料卡 | `--tag`、`--type`、`--since YYYY-MM-DD`、`--until YYYY-MM-DD`、`--limit N` |
| `kb status <folder>` | 查看索引位置、文档和段落数，以及 Mac 版资料卡的提取状态 | `--json` |
| `kb concept <folder> <name>` | 查看 Mac 版概念页及其出处 | `--json` |
| `kb path <folder> <from> <to>` | 查找 Mac 版图谱中两个概念之间的最短路径 | `--json` |

所有子命令都支持 `--json`。命令行与 Mac 版可以共用同一资料文件夹。命令行只读访问 Mac 版生成的 `.mdpress/knowledge/`，浏览器搜索和问答只使用本地索引。详见[文件夹知识库指南](../guide/knowledge-base.md)。

只有 `ask` 会调用模型。把以下命令里的 `NAME` 换成 `ollama list` 列出的本机文本模型。mdPress 会核对引文是否出现在对应的原文片段中。请自行核实回答，尤其是涉及扫描件时。

```bash
mdpress kb ask "注意力机制如何工作？" --model NAME
```

## version

显示 mdPress 版本和构建信息。

```bash
mdpress version
mdpress --version
```

| 标志 | 默认值 | 用途 |
| --- | --- | --- |
| `--json` | off | 以 JSON 打印构建信息 |

```bash
mdpress version --json | jq -r .version
```

该 JSON 对象包含 `version`、`commit`、`built_at`、`go_version`、`os` 和 `arch`。

## 环境变量

### MDPRESS_CHROME_PATH

Chrome 或 Chromium 二进制文件的路径：

```bash
export MDPRESS_CHROME_PATH=/usr/bin/chromium
mdpress build --format pdf
```

### MDPRESS_PDF_ENGINE

Mac App 内置引擎生成 PDF 的方式。不设置时，装有 Chrome 或 Chromium 就用它们；没有安装或打印失败时，用
macOS 自带的 WebKit。设为 `webkit` 总是用 WebKit，设为 `chrome` 则从不用 WebKit。单独安装的命令行工具始终用 Chrome
或 Chromium 生成 PDF。

```bash
MDPRESS_PDF_ENGINE=webkit /Applications/mdPress.app/Contents/Helpers/mdpress build --format pdf
```

### MDPRESS_CACHE_DIR

构建缓存所在目录，等价于 `--cache-dir`。在 CI 中很有用 —— 缓存需要放在任务能够恢复的位置：

```bash
export MDPRESS_CACHE_DIR=.mdpress-cache
mdpress build --format site
```
