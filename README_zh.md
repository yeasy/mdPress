# mdPress <img src="docs/assets/logo.png" alt="" width="40" />

[English](README.md)

**用 Markdown 写作，一稿发布为网站、PDF 和电子书。**

用 Mac 桌面版阅读和就地编辑书稿，或在 macOS、Windows、Linux 上用命令行生成可搜索的网站、可打印的 PDF、单文件 HTML 和 EPUB。

[安装 Mac 版](#使用-mac-桌面版) · [查看发布成品](#场景展示) · [使用命令行](#试用命令行)

![mdPress Mac 桌面版。在同一窗口的两个标签页中打开书稿，正文居中显示](docs/assets/screenshots/mac-reader.png)

<a name="homebrewmacos"></a>

## 使用 Mac 桌面版

在 macOS 13 或更高版本上，安装好 Homebrew 和 Xcode 命令行工具后，运行以下命令安装并打开桌面版。

```sh
brew install --formula yeasy/tap/mdpress
mdpress-desktop
```

1. **打开一本书。** 点「试读示例」，或按 ⌘O 打开自己的 Markdown 文件或书稿文件夹。打开其他文档时，会在当前窗口新增标签。
2. **在正文读写。** 通过图书目录跳到想读的位置。单击自己书稿里的文字即可就地编辑，默认自动保存。
3. **发布成品。** 从「文件 → 导出…」选择网站、单文件 HTML、PDF 或 EPUB。

[桌面版使用指南](docs/manual/zh/guide/desktop.md) · [常见问答](docs/manual/zh/troubleshooting/faq.md)

![在 mdPress Mac 桌面版就地编辑 Markdown 段落](docs/assets/screenshots/mac-inline-edit.png)

## 场景展示

同一份 Markdown 做成网站、HTML、PDF 和电子书，读起来有什么区别？可以[下载 mdPress 用户手册](https://github.com/yeasy/mdPress/releases/latest/download/mdpress-user-manual.zip)，解压后打开 `manual/zh/` 文件夹，自己试一试。

- 用浏览器打开 `index.html` 就能浏览文档站。Mac 上按 ⌘K，Windows 或 Linux 上按 Ctrl+K，可以搜索全书。复制文档站时请保留整个文件夹。
- 打开 `mdPress-用户手册.html` 可以通读全书，分享时只需发这一个文件。想看打印分页，就打开 PDF。想调整字号看排版效果，可以用电子书阅读器打开 EPUB。

这些成品都来自同一套[中文 Markdown 书稿](docs/manual/zh/SUMMARY.md)。

![mdPress 生成的文档网站，左侧为章节目录，右侧为正文](docs/assets/screenshots/site-preview.png)

<a name="60-秒上手"></a>

## 试用命令行

<a name="安装"></a>

在[最新版本的发布页](https://github.com/yeasy/mdPress/releases/latest)找到 **Assets**，下载适合你电脑的压缩包并解压，无需安装 Go。在 Mac 上使用 Homebrew 的用户也可以运行 `brew install --cask yeasy/tap/mdpress-cli` 安装命令行版。[查看各系统对应的下载文件](docs/manual/zh/getting-started/installation.md)

如果终端里已经能运行 `mdpress`，可直接使用下面的命令。如果刚解压了下载包，请在可执行文件所在的目录打开终端。macOS 或 Linux 用户把命令开头的 `mdpress` 换成 `./mdpress`，Windows PowerShell 用户换成 `.\mdpress.exe`。

运行以下两条命令，创建一本中文示例书并导出为 HTML。

```sh
mdpress quickstart my-book --lang zh-CN
mdpress build my-book --format html
```

用浏览器打开 `my-book/my-book.html`，就能读到整本书。接下来可以启动本地预览，边写边看。

```sh
mdpress serve my-book --edit --open
```

在 `my-book/preface.md` 里改一句话并保存，浏览器就会显示修改后的内容。用完后，在终端按 Ctrl+C 停止预览。[添加章节和检查目录](docs/manual/zh/guide/live-preview.md#发布前检查)

## 已有项目

手头已经有 Markdown 文件的话，可以先发布一篇文章，也可以预览整套文档。

```sh
mdpress build notes.md --format html
mdpress serve ./docs --open
```

GitBook 和 HonKit 项目可以沿用 `SUMMARY.md` 的章节顺序。对于 MkDocs 项目，在含有 `mkdocs.yml` 的目录运行命令，可沿用导航中本地页面的名称和顺序。只有 Markdown 文件也可以直接生成一本书。如果文档与代码在同一仓库，请选择存放书稿的子目录，以免把测试资料或开发笔记也编进去。[书稿目录结构](docs/manual/zh/getting-started/project-structure.md) · [GitBook 迁移指南](docs/MIGRATION_FROM_GITBOOK_zh.md)

## 能生成什么

| 用途 | 格式 | 读者拿到什么 |
| --- | --- | --- |
| 在线查阅 | `site` | 每章一页的静态网站，带目录、全文搜索和深色模式，可部署到静态网站服务器。 |
| 作为附件分享 | `html` | 一个 HTML 文件，用浏览器就能读完整本书。 |
| 打印分发 | `pdf` | 分好页的 PDF，含封面和目录。默认使用 Chrome 或 Chromium 排版。 |
| 在电子书阅读器上阅读 | `epub` | 可调整字号、随屏幕宽度重新排版的 EPUB 电子书。 |

同一次构建可以生成多种格式。安装 Chrome 或 Chromium 后，运行以下命令即可生成示例书的全部四种版本。

```sh
mdpress build my-book --format site,pdf,html,epub
```

读者可以在网站上收藏章节、给段落加批注，也可以连接本机的模型提问，并从回答跳回原文。如果要离线分享含 Mermaid 图表的单文件 HTML，请在生成前安装 Chrome 或 Chromium，让 mdPress 把图表嵌入文件。[输出格式与阅读工具](docs/manual/zh/guide/output-formats.md)

## 深入了解

| 想做什么 | 去哪里看 |
| --- | --- |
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
VERSION=0.16.0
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
