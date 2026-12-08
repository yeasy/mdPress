# mdPress <img src="docs/assets/logo.png" alt="" width="40" />

[English](README.md)

**用 Markdown 写作、一稿多端发布，并把任意文件夹变成你的本地优先知识库。**

用 Mac 桌面版阅读和就地编辑书稿、把装满 PDF 与笔记的文件夹变成可秒搜可提问的知识库，或在 macOS、Windows、Linux 上用命令行生成网站、可打印 PDF、单文件 HTML 和 EPUB。

[安装 Mac 版](#使用-mac-桌面版) · [文件夹知识库](#文件夹知识库) · [查看发布成品](#场景展示) · [使用命令行](#试用命令行)

![在 mdPress Mac 桌面版阅读中文用户手册，左侧显示章节目录](docs/assets/screenshots/mac-reader-zh.png)

<a name="homebrewmacos"></a>

## 使用 Mac 桌面版

在 macOS 13 或更高版本上，可从[发布页](https://github.com/yeasy/mdPress/releases/latest)下载通用 Mac 安装包，或用 Homebrew 7 及以上版本直接安装成品。

```sh
brew install --cask yeasy/tap/mdpress-desktop
```

在访达的「应用程序」中打开 **mdPress**，也可以在终端运行 `mdpress-desktop`。
[首次打开与旧版 Homebrew 升级](docs/manual/zh/getting-started/installation.md#macos-桌面版)

1. **打开一本书。** 选「文件 → 从示例创建书稿…」，或按 ⌘O 打开自己的 Markdown 文件或书稿文件夹。打开其他文档时，会在当前窗口新增标签。
2. **在正文读写。** 通过图书目录跳到想读的位置。单击自己书稿里的文字即可就地编辑，默认自动保存。
3. **发布成品。** 从「文件 → 导出…」选择网站、单文件 HTML、PDF 或 EPUB。

[桌面版使用指南](docs/manual/zh/guide/desktop.md) · [常见问答](docs/manual/zh/troubleshooting/faq.md)

![在 mdPress Mac 桌面版就地编辑中文用户手册的 Markdown 正文](docs/assets/screenshots/mac-inline-edit-zh.png)

<a name="文件夹知识库"></a>

## 把任意文件夹变成知识库

在 Mac 版中打开任意一个包含 PDF、Markdown 笔记、DOCX、EPUB、HTML 或 RTF 的文件夹，点击侧栏「设为知识库…」即可开始。原文件零改动，无需迁移格式，也不用手工打标签。

![mdPress 文件夹知识库本地优先工作流](docs/assets/diagrams/kb-workflow-zh.png)

1. **三档模式自由掌控隐私与成本。** 按需选择 **只搜索**（100% 离线、0 AI 消耗）、**问答**（只在提问时发送命中的几段原文）或 **自动整理**（在每日 token 预算内后台生成资料卡、概念页、主题与交互式分层图谱）。
2. **有出处的提问，直跳原文页码。** 回答中的每条结论都带编号出处，点击直达 PDF 具体页码或 Markdown 标题；查不到时诚实说明「知识库里没有」，绝不编造。
3. **多机共享，Claude Code 与命令行直接接入。** 整理产物全部以纯 Markdown 存放在 `.mdpress/knowledge/`（含 `_index.md`、`SKILL.md`、`sources/`、`concepts/`、`topics/`），支持多台 Mac 经 iCloud / Git 自动复用卡片与 OCR 文本，也支持用跨平台命令行直接查询：

```sh
mdpress kb search ./research "注意力机制" --limit 8 --json
mdpress kb path ./research "Transformer" "KV Cache" --json
```

[文件夹知识库指南](docs/manual/zh/guide/knowledge-base.md) · [`mdpress kb` 命令参考](docs/COMMANDS_zh.md#kb)

## 场景展示

同一份 Markdown 做成网站、HTML、PDF 和电子书，读起来有什么区别？可以[下载 mdPress 用户手册](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip)，解压后打开 `manual/zh/` 文件夹，自己试一试。

- 用浏览器打开 `index.html` 就能浏览文档站。Mac 上按 ⌘K，Windows 或 Linux 上按 Ctrl+K，可以搜索全书。复制文档站时请保留整个文件夹。
- 打开 `mdPress-用户手册.html` 可以通读全书，分享时只需发这一个文件。想看打印分页，就打开 PDF。想调整字号看排版效果，可以用电子书阅读器打开 EPUB。

这些成品都来自同一套[中文 Markdown 书稿](docs/manual/zh/SUMMARY.md)。

![mdPress 生成的中文用户手册网站，左侧为章节目录，右侧为正文](docs/assets/screenshots/site-preview-zh.png)

## 能生成什么

| 用途 | 格式 | 读者拿到什么 |
| --- | --- | --- |
| 在线查阅 | `site` | 每章一页的静态网站，带目录、全文搜索和深色模式，可部署到静态网站服务器。 |
| 作为附件分享 | `html` | 一个 HTML 文件，用浏览器就能读完整本书。 |
| 打印分发 | `pdf` | 分好页的 PDF，含封面和目录。默认使用 Chrome 或 Chromium 排版；Mac App 在没有它们时用 macOS 自带的 WebKit 排版。 |
| 在电子书阅读器上阅读 | `epub` | 可调整字号、随屏幕宽度重新排版的 EPUB 电子书。 |

读者可以在网站上收藏章节、给段落加批注，也可以连接本机的模型提问，并从回答跳回原文。如果要离线分享含 Mermaid 图表的单文件 HTML，请在生成前安装 Chrome 或 Chromium，让 mdPress 把图表嵌入文件；Mac App 不装 Chrome 也能嵌入。[输出格式与阅读工具](docs/manual/zh/guide/output-formats.md)

<a name="60-秒上手"></a><a name="安装"></a><a name="已有项目"></a>

## 试用命令行

CLI 适合在 macOS、Windows 和 Linux 上批量构建或自动发布。安装方法、中文示例书和本地预览命令都在手册里。[安装命令行版](docs/manual/zh/getting-started/installation.md) · [命令行上手](docs/manual/zh/getting-started/quickstart.md) · [迁移已有项目](docs/MIGRATION_FROM_GITBOOK_zh.md)

## 深入了解

| 想做什么 | 去哪里看 |
| --- | --- |
| 把 PDF 与笔记文件夹变成知识库 | [文件夹知识库指南](docs/manual/zh/guide/knowledge-base.md) · [`mdpress kb` 命令行](docs/COMMANDS_zh.md#kb) |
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

使用 Cosign 验证发布工作流对校验清单的签名，然后核对下载文件的 SHA-256。两个步骤都通过才算校验成功。

```bash
VERSION=0.17.17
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

</details>
