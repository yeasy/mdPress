# mdPress

<p align="center">
  <img src="docs/assets/logo.png" alt="mdPress Logo" width="200" />
</p>

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Platform](https://img.shields.io/badge/platform-macOS%20%7C%20Linux%20%7C%20Windows-informational)](https://github.com/yeasy/mdpress)

[English](README.md)

**把 Markdown 发布成精致文档站、可打印 PDF、便携 HTML 和 ePub**。

```
$ mdpress build --format site,pdf,html,epub

  [1/5] Initializing theme system ... ✓ technical
  [2/5] Parsing chapters (4 top-level) ... ✓ 4 chapters
  [3/5] Generating cover and TOC ... ✓
  [4/5] Assembling HTML ... ✓
  [5/5] Generating output (site, pdf, html, epub) ... ✓

  ✅ Build completed (elapsed 845ms)
  ✓ Generated pdf   → /home/you/my-book/my-book.pdf
  ✓ Generated html  → /home/you/my-book/my-book.html
  ✓ Generated site  → /home/you/my-book/_book/index.html
  ✓ Generated epub  → /home/you/my-book/my-book.epub
```

需要完全控制时用 `book.yaml`，迁移 GitBook 风格项目时用 `SUMMARY.md`，想快速开始时可对一个聚焦的文档目录启用零配置发现。对于大型仓库，请把 mdPress 指向具体文档目录，而不是仓库根目录。

## 为什么会选 mdPress

- **一份 Markdown，多种产物**：同一套内容可同时生成站点、HTML、PDF 和 ePub。
- **写作反馈快**：`mdpress serve` 提供实时预览、搜索、侧边栏导航和深色模式。
- **兼容现有项目**：支持 `book.yaml`、`SUMMARY.md` 和整洁目录下的 Markdown 自动发现。
- **适合发布流程**：可迁移 GitBook/HonKit，可导出审阅文件，也能把生成站点部署到任意静态托管。

## 适合的场景

- 既要在线文档站，也要打印版 PDF 的技术文档
- 使用 Git 维护的内部手册和团队规范
- 需要同时发布 HTML、PDF、ePub 的指南或书籍

## 场景展示

### 用同一本手册对照四种成品

mdPress 用户手册提供[中文书稿](docs/manual/zh/SUMMARY.md)和[英文书稿](docs/manual/en/SUMMARY.md)。从启用手册打包的首个版本起，可在[发布页](https://github.com/yeasy/mdPress/releases)的 **Assets** 下载 `mdpress-user-manual.zip`，两种语言的四种成品都在包内。

解压后进入 `manual/zh/` 或 `manual/en/`。打开 PDF 检查打印分页，用电子书阅读器打开 `.epub` 看字号调整后的排版，或用浏览器打开单文件 `mdPress-*.html`。要体验多页站点的全文搜索，在解压目录运行 `python3 -m http.server 8000 --bind 127.0.0.1 --directory manual`，然后打开 `http://127.0.0.1:8000/zh/`。

本地已安装 mdPress 和 Chrome 时，在仓库根目录运行以下命令即可生成同样的四种成品。

```bash
mdpress build docs/manual --format site,pdf,html,epub --output "$PWD/_output/manual"
```

### 技术文档

- 主题：`technical`
- 推荐输出：`site` + `pdf`
- 适合产品文档、API 指南、运维手册

### 团队手册

- 主题：`minimal`
- 推荐输出：`site` + `html`
- 适合入职手册、内部标准、流程文档

### 书籍或长文

- 主题：`elegant`
- 推荐输出：`pdf` + `epub`
- 适合长篇写作、文集、叙述型文档

### 渲染效果预览

`mdpress serve` 生成带侧边栏导航、章节结构和内置主题的文档站点：

![mdPress 站点预览 — 侧边栏导航和内容区域](docs/assets/screenshots/site-preview.png)

`mdpress build --format site` 生成精美的多页站点，可直接部署：

![mdPress 站点 — 命令手册页面，含表格和导航](docs/assets/screenshots/site-chapter.png)

生成站点默认包含：

- `Cmd/Ctrl+K` 全文搜索
- 侧边栏导航和本页目录
- 深色模式
- 读者可高亮原文、写旁注、收藏整章，记录保存在自己的浏览器中
- 可选用读者电脑上的模型问书，并从回答跳回引用原文。[阅读工具使用说明](docs/manual/zh/guide/output-formats.md#阅读工具)

## 安装

**使用 mdPress 无需安装 Go。** 从[最新发布页](https://github.com/yeasy/mdpress/releases/latest)的 **Assets** 下载与你电脑匹配的版本，解压即可运行。已经使用 Homebrew 的 macOS 用户也可以用下面的命令安装。

| 系统 | 在发布页选择 |
| --- | --- |
| macOS | Apple 芯片选 `darwin_arm64.tar.gz`，Intel 芯片选 `darwin_amd64.tar.gz` |
| Windows | x64 选 `windows_amd64.zip`，ARM64 选 `windows_arm64.zip` |
| Linux | 按架构选 `linux_amd64.tar.gz` 或 `linux_arm64.tar.gz`，也可使用发行版对应的 `.deb`、`.rpm` 或 `.apk` 安装包 |

解压后可直接用终端生成第一本书。[逐步安装与使用指南](docs/manual/zh/getting-started/installation.md)

### Homebrew（macOS）

```bash
brew tap yeasy/tap
brew install --cask mdpress
```

当前 mdPress cask 安装的是命令行版。它的安装步骤会处理下载文件的隔离标记，使用者无需自行签名。公开分发的桌面应用仍由发布者完成 Developer ID 签名和 Apple 公证。[查看 cask 配置](https://github.com/yeasy/homebrew-tap/blob/master/Casks/mdpress.rb)

收到桌面试用包后，可按[桌面预览版指南](docs/manual/zh/getting-started/installation.md#macos-桌面预览版)核对并打开应用。

### Docker

```bash
# 精简镜像（~15 MB）——不含 Chromium，请选择不依赖它的格式
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/book" \
  ghcr.io/yeasy/mdpress build --format site

# 完整镜像（~300 MB）——内置 Chromium，可生成 PDF
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/book" \
  ghcr.io/yeasy/mdpress:full build --format pdf
```

`build` 默认输出 PDF，而精简镜像生成不了 PDF。在精简镜像里请使用 `site`、`html` 或 `epub`，或改用 `:full` 标签。

两个镜像都以镜像内的 `mdpress` 用户运行，该 UID 在宿主机上并不存在。因此不加 `--user` 时，容器要么根本无法写入挂载目录，要么生成的文件属于一个无关的 UID。`--user "$(id -u):$(id -g)"` 可以让产物归你所有。macOS 与 Windows 上的 Docker Desktop 已代为处理该映射，可以省略 `--user`。

### 校验下载内容（可选）

使用 Cosign 验证发布工作流对校验清单的签名，然后核对下载文件的 SHA-256。两个步骤都通过才算校验成功。

```bash
VERSION=0.12.0
BASE=https://github.com/yeasy/mdPress/releases/download/v${VERSION}

curl -fsSLO "${BASE}/mdpress_${VERSION}_linux_amd64.tar.gz"
curl -fsSLO "${BASE}/checksums.txt"
curl -fsSLO "${BASE}/checksums.txt.pem"
curl -fsSLO "${BASE}/checksums.txt.sig"

cosign verify-blob --certificate checksums.txt.pem --signature checksums.txt.sig \
  --certificate-identity "https://github.com/yeasy/mdPress/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com checksums.txt

# Linux
sha256sum --ignore-missing -c checksums.txt
# macOS
shasum -a 256 --ignore-missing -c checksums.txt
```

对你下载的文件，命令必须输出 `OK`。`--ignore-missing` 让你只用清单中的一条记录校验单个产物。

### 用 Go 安装（开发者）

如果你已经有 Go 1.26 或更新版本，也可以从源码安装。

```bash
go install github.com/yeasy/mdpress@latest
```

## 60 秒上手

```bash
# 1. 安装 mdpress（见上方安装章节）

# 2. 创建中文示例书并预览
mdpress quickstart my-book --lang zh-CN
cd my-book
mdpress serve
```

在浏览器中打开 `http://127.0.0.1:9000`，编辑 `preface.md` 即可看到预览更新。也可以用 `mdpress serve --open` 自动打开浏览器。

运行 `mdpress serve --edit --open` 后可以在本机预览中编辑当前小节。[预览中编辑](docs/manual/zh/guide/live-preview.md#在预览中编辑小节)

要加入自己的章节，在 `book.yaml` 同目录新建 `field-notes.md`，首行写 `# 现场笔记`，下面写正文。在 `book.yaml` 现有的 `chapters` 列表末尾加入以下两行，保留缩进：

```yaml
  - title: "现场笔记"
    file: field-notes.md
```

保存配置后，在预览侧栏打开「现场笔记」。点击页面顶部的 **发布检查**，查看是否有漏登的章节、缺失的图片或失效的章节链接。修复后可在预览中复查，再导出单文件 HTML。[发布检查用法](docs/manual/zh/guide/live-preview.md#发布前检查)

```bash
mdpress build --format html
```

打开 `my-book.html` 即可阅读或分享整本书。已安装 Chrome 或 Chromium 时，运行 `mdpress build --format pdf,html` 可同时生成可打印的 PDF。

## 已有项目

已经有 Markdown 书籍项目了？直接把 mdPress 指向它：

```bash
# 实时预览已有项目
mdpress serve ~/my-book/

# 只发布选中的文稿
mdpress build ~/my-book/notes.md --format html

# 构建 HTML 输出
mdpress build --format html ~/my-book/

# 从 GitHub 仓库构建
mdpress build https://github.com/user/repo

# 从 GitBook/HonKit 迁移
mdpress migrate ~/my-gitbook-project/
```

mdPress 自动识别 `book.yaml`、`book.json` 或 `SUMMARY.md`。对于 MkDocs 项目，请将命令指向包含 `mkdocs.yml` 的项目根目录，以保留本地章节的导航名称和顺序。零配置发现最适合一个目录只对应一套文档或一本书的场景。

## 能生成什么

| 格式 | 命令 | 结果 |
| --- | --- | --- |
| PDF | `mdpress build --format pdf` | 带封面、目录、页码、页边距和可选水印的可打印书籍 |
| HTML | `mdpress build --format html` | 单个自包含的 `.html` 文件，可邮件发送或上传 |
| 站点 | `mdpress build --format site` | 多页网站，可部署到 GitHub Pages 或 Netlify |
| ePub | `mdpress build --format epub` | 电子书，支持 Kindle、Apple Books 等 |
| Typst | `mdpress build --format typst` | 基于 Typst CLI 的 PDF 后端，作为 Chromium-free 替代方案 |
| 预览 | `mdpress serve` | 本地实时预览网站 |

### HTML 和 Site 有什么区别？

- **`html`** 生成单个 `.html` 文件，所有章节在同一页面上，带侧边栏导航，图片、样式和脚本均已内联。适用于通过邮件分享或上传到文件托管平台。

  公式在构建时排版完成，Mermaid 图表在构建时绘制成 SVG，因此公式和图表既不需要联网也不需要脚本，页面完全不发起网络请求。绘制图表使用 mdPress 打印 PDF 时本就使用的 Chrome；在没有 Chrome 的机器上，图表会回退为读者打开页面时从公网 CDN 加载 Mermaid（锁定版本并做完整性校验，访问不到 CDN 时显示图表源码），构建时也会给出提示。

- **`site`** 生成一个多页静态网站，每个章节一个 HTML 文件，带有首页和侧边栏导航。适合部署到 GitHub Pages、Netlify 或其他静态托管平台。

需要单个便携文件时用 `html`，需要正式文档网站时用 `site`。

## 如何选择输入方式

mdPress 自动识别你的项目结构：

```mermaid
flowchart TD
    A["你的项目文件夹"] --> B{"里面有什么？"}
    B -->|"有 book.yaml"| C["使用显式配置\n（完全控制）"]
    B -->|"有 SUMMARY.md"| D["使用 GitBook 风格目录\n（方便迁移）"]
    B -->|"只有 .md 文件"| E["自动发现章节\n（适合聚焦的文档目录）"]
    B -->|"MkDocs nav"| M["用现有目录顺序"]
    C --> F["构建任意格式"]
    D --> F
    M --> F
    E --> F
```

### 已有文档目录？

```bash
mdpress build ./docs --format html
mdpress serve ./docs
```

### 从 GitBook 迁移？

如果你的项目有 `SUMMARY.md`，mdPress 会自动识别：

```bash
mdpress build    # 读取 SUMMARY.md，直接可用
mdpress serve    # 实时预览
```

完整指南见 [GitBook 迁移手册](docs/MIGRATION_FROM_GITBOOK_zh.md)。

### 想要完全控制？

创建 `book.yaml`：

```yaml
book:
  title: "我的书"
  author: "作者名"

chapters:
  - title: "前言"
    file: "README.md"
  - title: "快速开始"
    file: "chapter01/README.md"

style:
  theme: "technical"    # 或 "elegant"、"minimal"

output:
  toc: true
  cover: true
```

然后 `mdpress build --format pdf` 就能生成一本有封面、目录和语法高亮的专业 PDF。

### 直接构建 GitHub 仓库

```bash
mdpress build https://github.com/yeasy/agentic_ai_guide --format html
mdpress serve https://github.com/yeasy/agentic_ai_guide
```

## 内置主题

mdPress 自带三款主题。用 `mdpress themes list` 查看：

```
$ mdpress themes list
Available themes:

1. Technical (technical) [default]
   Description: Clean, professional style for technical documentation and IT books
   Colors: #12344D (heading) / #1C5A9E (link) / #1C5A9E (accent) / #FFFFFF (background)
   Properties:
     - Font: -apple-system
     - Base size 11pt, line height 1.75
     - Code highlighting: github
     - Page A4, margins 20/20/20/20 mm (top/right/bottom/left)

2. Elegant (elegant)
   Description: Elegant serif-based style for fiction, essays, and publishing
   Colors: #1B0000 (heading) / #8B6914 (link) / #A87B3B (accent) / #FFFBF0 (background)
   Properties:
     - Font: Songti SC
     - Base size 12pt, line height 1.80
     - Code highlighting: github
     - Page A4, margins 25/25/25/25 mm (top/right/bottom/left)

3. Minimal (minimal)
   Description: Minimal style with generous whitespace and high readability
   Colors: #000000 (heading) / #0000EE (link) / #1A1A1A (accent) / #FFFFFF (background)
   Properties:
     - Font: -apple-system
     - Base size 10pt, line height 1.70
     - Code highlighting: bw
     - Page A4, margins 30/30/30/30 mm (top/right/bottom/left)

Run 'mdpress themes show <theme-name>' to view theme details.
Example: mdpress themes show elegant
```

（`themes` 子命令的输出目前只有英文。）

通过 `book.yaml` 中的 `style.theme` 切换主题。也支持自定义主题：在项目中放置 `themes/<name>.yaml` 文件即可定义（或覆盖）一个主题，或让 `style.theme` 直接指向一个 YAML 主题文件（如 `style.theme: mytheme.yaml`）。

## 所有命令

| 命令 | 作用 |
| --- | --- |
| `mdpress build [source]` | 构建 PDF、HTML、站点或 ePub |
| `mdpress serve [source]` | 启动实时预览（自动刷新） |
| `mdpress quickstart [directory]` | 创建完整示例项目 |
| `mdpress migrate [directory]` | 从 GitBook/HonKit 迁移到 mdPress |
| `mdpress init [directory]` | 从已有 Markdown 生成 `book.yaml` |
| `mdpress validate [directory]` | 检查配置和文件是否有错误（加 `--strict` 让告警也失败，可用作 CI 门禁） |
| `mdpress doctor [directory]` | 检查环境是否配置正确 |
| `mdpress config show [directory]` | 打印构建时实际生效的配置 |
| `mdpress cache info\|clear` | 查看或清空构建缓存 |
| `mdpress upgrade` | 检查并安装 mdpress 的新版本 |
| `mdpress completion <shell>` | 生成 Shell 补全脚本 |
| `mdpress themes list\|show\|preview` | 浏览内置主题 |
| `mdpress version` | 打印当前版本（加 `--json` 供脚本使用） |

## 环境要求

- **Chrome 或 Chromium** — 仅 PDF 默认后端需要。HTML、站点和 ePub 不依赖它。
- **Typst CLI**（可选） — 安装 Typst 后，可启用 `--format typst`，作为 Chromium-free 的 PDF 替代方案。

### Chrome/Chromium 安装

| 系统 | Chrome 安装方式 |
| --- | --- |
| macOS | `brew install chromium` 或安装 Chrome |
| Ubuntu/Debian | `sudo apt install chromium-browser` |
| Windows | 安装 [Google Chrome](https://www.google.com/chrome/) |

### Typst 安装（可选）

使用 Typst 后端替代方案，请从 [typst.app](https://typst.app) 安装 Typst。

运行 `mdpress doctor` 检查环境是否就绪。

## 深入了解

| 文档 | 说明 |
| --- | --- |
| [用户手册](docs/manual/zh/) | mdPress 完整使用指南 |
| [命令手册](docs/COMMANDS_zh.md) | 每个参数和选项的详细说明 |
| [GitBook 迁移](docs/MIGRATION_FROM_GITBOOK_zh.md) | 逐步迁移指南 |
| [架构设计](docs/ARCHITECTURE_zh.md) | mdPress 内部如何工作 |
| [路线图](docs/ROADMAP_zh.md) | 未来计划 |
| [变更日志](CHANGELOG.md) | 版本历史 |

## 从源码构建

```bash
git clone https://github.com/yeasy/mdpress.git
cd mdpress
make build        # 二进制文件在 bin/mdpress
make test         # 运行所有测试
```

## 贡献

参见 [CONTRIBUTING_zh.md](CONTRIBUTING_zh.md)。

## 许可证

[MIT License](LICENSE)
