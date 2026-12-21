# <img src="docs/assets/logo.png" alt="" width="40" /> mdPress

[English](README.md)

**从一页笔记，写到一本书。**

mdPress 是一款开源的 Markdown 编辑器和出版工具，支持 **Windows、macOS 和 Linux**。

在同一个窗口里，找回读过的那句话，把 PDF、网页和 EPUB 整理成章节，写成自己的文章。用同一份 Markdown 稿子，发布可搜索的网站、单文件 HTML、PDF 或 EPUB。

**[下载桌面预览版](https://github.com/yeasy/mdPress/actions/workflows/desktop.yml?query=branch%3Amain+is%3Asuccess)** · [安装指南](docs/manual/zh/getting-started/installation.md) · [命令行](#命令行与浏览器) · [下载样书（四种格式）](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip) · [中文手册](docs/manual/zh/SUMMARY.md)

![mdPress Desktop 编辑示例《阳台上的小花园》，左侧是章节大纲，右侧是实时排版的正文](docs/assets/screenshots/desktop-zh.png)

<a name="60-秒上手"></a><a name="安装"></a>

## 写下第一句话

[打开桌面版下载页](https://github.com/yeasy/mdPress/actions/workflows/desktop.yml?query=branch%3Amain+is%3Asuccess)，登录 GitHub，点进最新一次成功的构建，在 **Artifacts** 里选你的安装包。编辑器、出版引擎和 PDF 排版工具都已内置。

| 系统 | 安装 |
| --- | --- |
| Windows x64 | 双击 `.exe` |
| macOS | Apple 芯片选 `mac-arm64.dmg`，Intel 选 `mac-x64.dmg`。打开后把 **mdPress Desktop** 拖到「应用程序」 |
| Linux x64 | Debian 或 Ubuntu 可安装 `.deb`。也可以给 `.AppImage` 添加执行权限后打开 |

预览版保留 30 天。Mac 版尚未公证，Windows 版尚未签名，首次打开时系统可能提示或阻止运行。[安装帮助](docs/manual/zh/getting-started/installation.md)

打开 **mdPress Desktop**，选「试读一篇示例」。改一句话，按 Ctrl+S（Mac 上按 ⌘S）保存，点「导出 → HTML」。现在就可以把这个文件发给朋友了。

有自己的资料？选「导入文档」把 PDF 变成可编辑的书稿，或选「搜索资料」，直接在文件夹里查找原文。[桌面版指南](docs/manual/zh/guide/cross-platform-desktop.md)

<a name="试用命令行"></a>

## 命令行与浏览器

也可以在浏览器里编辑样书。[查看界面](docs/assets/screenshots/writing-zh.png) · [Windows](#windows) · [macOS](#macos) · [Linux](#linux)

### Windows

在[最新发布页](https://github.com/yeasy/mdPress/releases/latest)的 **Assets** 中下载以 `windows_amd64.zip` 结尾的文件（ARM 电脑选 `windows_arm64.zip`）。右键选「全部解压缩」。打开含有 `mdpress.exe` 的文件夹，在地址栏输入 `powershell`，按回车，然后粘贴下面两行。

```powershell
.\mdpress.exe quickstart my-book --lang zh-CN
.\mdpress.exe serve --edit --open my-book
```

<a name="homebrewmacos"></a><a name="使用-mac-桌面版"></a>

### macOS

要使用独立的原生 Mac 版（macOS 13 或更高版本），从[最新发布页](https://github.com/yeasy/mdPress/releases/latest)下载以 `mdPress-macOS-` 开头的 ZIP，解压后把 **mdPress** 拖到「应用程序」并打开。选「文件 → 从示例创建书稿…」，选好位置，点「创建」。[首次打开遇到提示](docs/manual/zh/getting-started/installation.md#macos-桌面版)

也可以用 Homebrew 安装命令行版，在浏览器里打开样书。

```sh
brew install --cask yeasy/tap/mdpress-cli
mdpress quickstart my-book --lang zh-CN
mdpress serve --edit --open my-book
```

### Linux

在[最新发布页](https://github.com/yeasy/mdPress/releases/latest)的 **Assets** 中下载以 `linux_amd64.tar.gz` 结尾的文件（ARM64 选 `linux_arm64.tar.gz`）。解压后，在含有 `mdpress` 的目录打开终端。

```sh
./mdpress quickstart my-book --lang zh-CN
./mdpress serve --edit --open my-book
```

### 改一句话，分享整本书

浏览器会自动打开样书。如果没有打开，访问终端里显示的网址。单击前言中的文字，改一句话。停笔片刻，改动就会自动保存到 `my-book/preface.md`。

回到终端，按 Ctrl+C 停止预览。运行对应的命令，就能把整本书做成一个可以发给朋友的文件 **`my-book/my-book.html`**。

| 系统 | 导出命令 |
| --- | --- |
| Windows PowerShell | `.\mdpress.exe build my-book --format html` |
| macOS（Homebrew） | `mdpress build my-book --format html` |
| Linux | `./mdpress build my-book --format html` |

原生 Mac 版用户只需在样书里改一句话，选「文件 → 导出… → 单文件网页」即可。[其他安装方式](docs/manual/zh/getting-started/installation.md) · [从空白文稿开始](docs/manual/zh/getting-started/quickstart.md)

<a name="已有项目"></a>

## 用自己的资料写作

**已有 Markdown 文稿**　把预览命令里的 `my-book` 换成你的书稿目录。有 GitBook 的 `SUMMARY.md` 或 MkDocs 导航时，mdPress 会沿用原来的章节顺序。[迁移指南](docs/MIGRATION_FROM_GITBOOK_zh.md)

**从网页和电子书开始**　用 [`mdpress import`](docs/manual/zh/reference/cli-commands.md#import) 把网页、HTML 和 EPUB 变成可编辑的 Markdown。比如将两篇存好的网页排成两章，再导出电子书。若直接从解压目录运行，沿用上面的 `.\mdpress.exe` 或 `./mdpress`。

```sh
mdpress import spring.html summer.html -o seasons
mdpress build seasons --format epub
```

### 把 PDF 变成可以改的稿子

> **使用命令行**　命令行导入 PDF 和文件夹建库已加入 `main`，v0.28.0 尚未包含。装有 Go 1.26 或更高版本时，运行 `go install github.com/yeasy/mdpress@main`，确保 Go 的 `bin` 目录在 PATH 中。

把下面的 `report.pdf` 换成你的文件。第一条命令按页生成 Markdown，第二条在浏览器中打开新稿。原 PDF 保持不变。

```sh
mdpress import report.pdf -o draft
mdpress serve --edit --open draft
```

文字版 PDF 可以直接导入。扫描件需要本机安装 Tesseract 和相应语言包。图片、表格和公式请对照原件检查。[PDF 导入说明](docs/commands/import_zh.md#导入-pdf)

<a name="文件夹知识库"></a><a name="把任意文件夹变成知识库"></a>

### 在资料里找到原文

忘了哪篇论文提到过这个观点？打开 mdPress Desktop，选「搜索资料」，选中存放论文的文件夹，输入记得的几个词。

用[开发版命令行](#把-pdf-变成可以改的稿子)也能搜索。在资料文件夹里打开终端，运行下面的命令。

```sh
mdpress kb index --open
```

在浏览器里输入几个词，一起搜 PDF、Markdown、TXT、DOCX、EPUB、HTML 和 RTF。结果会标出文件名、PDF 页码或小节标题。搜索在本机完成，无需账号或 AI。资料有变化时，再运行一次即可。

也可以在终端运行 `mdpress kb search . "关键词"`，或用 [`kb ask`](docs/commands/kb_zh.md) 向本机的 Ollama 模型提问，带着引文核对答案。原生 Mac 版还可以自动整理资料卡、概念页和知识图谱。[知识库指南](docs/manual/zh/guide/knowledge-base.md)

<a name="场景展示"></a><a name="能生成什么"></a>

## 一份稿子，四种读法

这本[中文手册](docs/manual/zh/SUMMARY.md)就是用 mdPress 做的。**[下载成品](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip)**，解压后打开 `manual/zh/`，无需安装 mdPress。

| 想怎么读 | 打开哪个文件 |
| --- | --- |
| 像逛网站一样逐章浏览，搜索全书 | `index.html`，分享网站时保留整个目录 |
| 把全文作为一个附件发给朋友 | `mdPress-用户手册.html` |
| 看排版，打印成册 | `mdPress-用户手册.pdf` |
| 用电子书阅读器看，自己调字号 | `mdPress-用户手册.epub` |

在样书的导出命令里，把 `--format html` 换成 `--format all` 就能一次生成四种格式。命令行默认用 Chrome 或 Chromium 排版 PDF，mdPress Desktop 内置 Chromium，原生 Mac 版也能用 WebKit。

[查看网站截图](docs/assets/screenshots/site-preview-zh.png) · [输出格式与阅读工具](docs/manual/zh/guide/output-formats.md)

## 和其他工具怎么选

| 工具 | 擅长的事 | 什么时候试试 mdPress |
| --- | --- | --- |
| [Typora](https://typora.io/) | 实时排版，专注写作 | 想把多篇 Markdown 编成一本书，检查跨章链接和术语 |
| [Obsidian](https://obsidian.md/) | 用链接和图谱组织笔记 | 想在 PDF 和笔记里一起找原文，把带出处的笔记写成文章 |
| [Pandoc](https://pandoc.org/) | 在多种文档格式之间转换 | 想把几篇网页和 EPUB 合成一份可编辑的 Markdown 书稿 |
| [mdBook](https://rust-lang.github.io/mdBook/) | 用 Markdown 制作可搜索的文档站 | 还要用同一份稿子生成单文件 HTML、PDF 和 EPUB |
| [Quarto](https://quarto.org/docs/books/) | 结合代码、数据和正文出版研究成果 | 想直接打开已有的 Markdown 文件夹，边读边改，导出整本书 |
| [Zettlr](https://www.zettlr.com/) | 学术写作、文献引用和投稿 | 想从本地资料检索和批注开始，最后交给读者一个网站或一本电子书 |

## 深入了解

| 想做什么 | 去哪里看 |
| --- | --- |
| 给段落加批注、检查全书用词或并排阅读 | [原生 Mac 版指南](docs/manual/zh/guide/desktop.md) · [常见问答](docs/manual/zh/troubleshooting/faq.md) |
| <a name="内置主题"></a>调整章节顺序、主题或版式 | [配置书稿](docs/manual/zh/getting-started/configuration.md) · [内置主题](docs/manual/zh/themes/builtin-themes.md) |
| 发布一本书的多个语言版本 | [多语言书籍](docs/manual/zh/guide/multi-language.md) |
| 从 GitHub 仓库生成文档，或自动发布 | [构建命令](docs/commands/build_zh.md) · [持续集成与部署](docs/manual/zh/best-practices/ci-cd.md) |
| <a name="docker"></a><a name="从源码构建"></a>使用 Docker 或从源码安装 | [Docker](docs/manual/zh/getting-started/installation.md#docker) · [从源码构建](docs/manual/zh/getting-started/installation.md#从本地源码构建) |
| 排查缺图、章节链接失效或 PDF 导出失败 | [故障排查](docs/manual/zh/troubleshooting/common-issues.md) |
| <a name="环境要求"></a><a name="所有命令"></a>检查运行环境或查询命令参数 | [环境检查](docs/manual/zh/troubleshooting/doctor.md) · [命令手册](docs/COMMANDS_zh.md) |

<a name="贡献"></a><a name="许可证"></a>

[用户手册](docs/manual/zh/SUMMARY.md) · [架构设计](docs/ARCHITECTURE_zh.md) · [路线图](docs/ROADMAP_zh.md) · [版本记录](CHANGELOG.md) · [参与贡献](CONTRIBUTING_zh.md) · [MIT 许可证](LICENSE)

<a name="校验下载内容可选"></a>

<details>
<summary>使用 Cosign 和 SHA-256 校验命令行下载包</summary>

以下以最新发布的 Linux x86-64 包为例。在空目录中运行，确认 Cosign 验证通过，再按系统选择最后一条校验命令。

```bash
RELEASES=https://github.com/yeasy/mdPress/releases
URL=$(curl -fsSL -o /dev/null -w '%{url_effective}' "$RELEASES/latest")
TAG=${URL##*/}
BASE="$RELEASES/download/$TAG"

curl -fsSLO "${BASE}/mdpress_${TAG#v}_linux_amd64.tar.gz"
curl -fsSLO "${BASE}/checksums.txt"
curl -fsSLO "${BASE}/checksums.txt.pem"
curl -fsSLO "${BASE}/checksums.txt.sig"

cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity "https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/${TAG}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
# macOS
shasum -a 256 --ignore-missing -c checksums.txt
```

对你下载的文件，命令必须输出 `OK`。`--ignore-missing` 让你只用清单中的一条记录校验单个产物。

</details>
