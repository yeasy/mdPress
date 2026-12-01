# 输出格式

`mdpress build` 可以在一次运行中生成一种或多种格式。

## 格式

| 格式 | 你会得到什么 | 说明 |
| --- | --- | --- |
| `pdf` | `book.pdf` | 通过 Chromium 生成的默认 PDF 输出。遵循页面尺寸、页边距、目录、封面、页眉和页脚。 |
| `html` | `book.html` | 单个 HTML 文件，图片、样式和脚本都已内联。公式和图表在构建时渲染进文件，无需联网；只有构建时无法使用 Chrome 时，Mermaid 图才回退为阅读时从 CDN 加载。 |
| `site` | `_book/` | 多页面静态站点，包含 `index.html`、章节页面、搜索和侧边栏导航。 |
| `epub` | `book.epub` | 面向电子阅读器的 EPUB 3 包。自包含：公式在构建时排版完成，既不需要联网，也不需要阅读器支持脚本。 |
| `typst` | `book-typst.pdf` | 备选 PDF 后端，需要 `PATH` 中存在 Typst。 |

## 构建多种格式

```bash
mdpress build --format pdf,html,epub
mdpress build --format all
```

`all` 会展开为 `pdf,html,site,epub`，不包含 `typst`：它依赖可选的 Typst CLI，且产物与 `pdf` 相同，否则在未安装 Typst 的机器上 `--format all` 必然失败。需要时请用 `--format typst` 显式指定。

`typst` 后端使用与其他格式相同的 Markdown 解析器（支持 GFM 表格、任务列表、删除线和脚注），并把所有正文按字面交给 Typst，因此 `//`、`~`、`--`、`[`、`#`、`$` 等在 Typst 中有特殊含义的字符都会原样输出。远程图片会被下载、`data:` 图片会被解码后嵌入（无法获取或不存在的图片以其替代文本代替，并给出警告）。每个标题都带有与网站输出相同的 id，因此指向标题（`#setup`）、其他章节（`install.md`）以及其他章节中标题（`install.md#setup`）的链接都会在 PDF 内跳转；目标不存在的链接只保留文字，并给出警告。

数学公式会被原生排版（离线完成，不依赖网络），识别规则与 HTML 输出相同（`$…$` 为行内公式，独占一行的 `$$…$$` 为独立公式）。支持常用的 LaTeX 子集：上下标、`\frac`、`\sqrt`、希腊字母、运算符、关系符与箭头、带上下限的求和、求积、积分与 `\lim`、`\left…\right`、`\mathbf`/`\mathrm`/`\mathbb`/`\mathcal`、`\text`、`\hat`、`\vec` 等重音符号，以及 `matrix`/`pmatrix`/`bmatrix`/`vmatrix`、`cases`、`aligned`/`align` 和 `equation` 环境。使用了其他命令的公式会以 LaTeX 源码显示，并给出指明不支持命令的警告。

原始 HTML 中的 `<img>`（包括 `width`）、`<br>`、`<b>`/`<strong>`、`<i>`/`<em>`、`<sub>`/`<sup>`、`<kbd>`、`<code>`/`<pre>`、`<a href>` 以及 `align="center"` 会被渲染；其他标签被去掉而保留其文字，脚本、样式和注释不会输出。

构建失败或超时时，之前的 `book-typst.pdf` 保持不变；大型书籍若需要超过默认 120 秒，请调大 `output.pdf_timeout`。

## 输出路径

对于文件类格式，`--output` 设置基础路径，mdPress 会追加格式后缀：

- `book.pdf`
- `book.html`
- `book.epub`
- `book-typst.pdf`（typst 格式）

如果传入的是一个目录——已存在的目录，或任何以斜杠结尾的路径——文件会被写入该目录内，站点页面也会直接写入其中（就地写入，不会清理目录中已有的文件）。其他路径会被当作文件名基名处理：`--output release/manual.html` 会生成 `release/manual.html`、`release/manual.pdf`，站点则在 `release/manual_site/`。

当 `site` 是**唯一**请求的格式时，`--output <路径>` 就是站点目录本身——没有 `_site` 后缀，也不去猜这个路径是否已经存在：

```bash
mdpress build --format site --output ./dist   # -> dist/index.html
```

只有在 `site` 与文件类格式一起请求时才会出现 `_site` 后缀，因为那时两者共用同一个基名。

`site` 格式产出的是一个目录而非单个文件。默认写入项目目录下的 `_book/`——与
`mdpress serve` 使用的位置相同，也是各部署示例默认假设的目录。默认站点构建会先在
临时目录中完成，再原子地替换 `_book/`，因此改名或删除章节留下的旧页面会被清理；
如果目标目录非空且看起来不是生成产物（没有 `index.html`/`search-index.json`），
出于安全考虑会拒绝覆盖。

**多语言例外：**含 `LANGS.md` 的项目会在输出根目录下为每种语言构建一棵树——
`<输出目录>/en/`、`<输出目录>/zh/`——语言切换页位于 `<输出目录>/index.html`。
不传 `--output` 时，根目录就是 `_book/`。

远程 GitHub 构建（例如 `mdpress build https://github.com/user/repo`）在不传
`--output` 时会把产物写入当前工作目录：文件为 `./<书名>.pdf` 等，站点为 `./_book/`。

构建成功后，每种格式会打印一行 `✓ Generated <format> → <path>`（`--quiet` 下也会输出）。

## 站点选项

`site` 输出全程使用相对导航链接，因此可以部署在 GitHub Pages 项目站点
（`https://user.github.io/repo/`），甚至可以直接通过 `file://` 打开。
构建时会自动生成 `404.html` 页面。

两个 `output` 配置字段可扩展站点功能：

- `site_url`：部署站点的公开基础 URL。设置后会生成符合规范的 `sitemap.xml`
  （绝对 `<loc>` 加 `<lastmod>`）；不设置则不生成 sitemap。
- `edit_base`：形如 `https://github.com/user/repo/edit/main/` 的基础 URL。
  设置后每个章节页面都会带一个“编辑此页”链接。

## 可下载附件

章节可用普通 Markdown 链接引用文件，例如 `[应急核对表](../assets/checklist.csv)`。相对路径以章节所在目录为准。如果书稿目录和 `static/` 下有相同的相对路径，优先使用 `static/` 中的发布版本。也支持 GitBook 的 `.gitbook/assets/` 目录。

| 产物 | 读者如何获取附件 |
| --- | --- |
| 站点 | 附件随站点一起发布，`static/` 中的文件保留公开路径。`manual.pdf#page=2` 等链接保留页码片段。 |
| 单文件 HTML | 附件嵌入 HTML，离线打开也可按原文件名下载。 |
| EPUB | 电子书包含附件原件。若阅读器无法显示该格式，备用页面会给出原件在 EPUB 压缩包内的位置，并可显示较小 UTF-8 文本附件的内容。 |
| PDF 或 Typst PDF | 需要让 PDF 读者下载附件时，请使用 HTTPS 链接。 |

可嵌入的附件格式有 CSV、TSV、TXT、PDF、ZIP、DOCX、XLSX、PPTX、ODT、ODS 和 ODP。HTML 和 EPUB 每份附件最多可嵌入 50 MiB。更大文件或其他格式可使用 HTTPS 下载链接。站点也能通过 `static/` 发布其他类型或更大的文件。运行 `mdpress validate --strict` 检查源文件，再用 `mdpress build --format site,html,epub` 验证实际发布格式。

## PDF 选项

默认情况下 PDF 页脚是居中页码，且没有页眉；可通过 `style.header`/`style.footer`
自定义（见[配置参考](../reference/configuration.md)）。新的 `output.tagged_pdf`
选项默认 `true`（生成可访问的带标签 PDF）；设为 `false` 可显著减小文件体积。

## ePub 合规性

各大书店（Apple Books、Kobo、Google Play 图书）会对每次上传运行 W3C 校验器 [epubcheck](https://www.w3.org/publishing/epubcheck/)，而浏览器能接受的标记并不都是合法的 EPUB。mdPress 会改写 EPUB 3 拒绝的内容，让你为网页写的书同样能作为 ePub 通过校验：

- **过时的表现型 HTML 转为 CSS。** `<div align="center">`、`<img align="right" hspace="8">`、`<td valign="top" nowrap>`、`<table border="1" cellspacing="0" bgcolor="#eee">`、`<center>`、`<font color="red">`、`<tt>`、`<strike>` 和 `<a name="…">` 会被转换为等效的样式和元素。你自己写的 `style` 依然优先。
- **远程内容会被打包，或转为链接。** 远程图片会下载进书中。无法下载的图片会变成指向原地址的链接，因为 EPUB 禁止远程图片。EPUB 核心格式（MP3、AAC、Ogg、Opus、MP4、WebM）的远程 `<audio>`/`<video>` 会保留，并在 manifest 中声明。远程的 `<iframe>`、`<embed>`、`<object>` 以及其他媒体格式会转为链接。
- **链接不会指向不存在的锚点。** 如果链接指向目标章节中不存在的锚点（最常见的是该章自己的 `# 标题`，它会被书中的章节标题取代），会改为跳到该章开头。

项目 CI 会构建一本包含上述所有写法的测试书以及本手册，只要 epubcheck 报出任何错误或警告就判为失败。要检查你自己的书，运行 `epubcheck book.epub`。可以用 `brew install epubcheck` 安装，或从 [W3C 发布页](https://github.com/w3c/epubcheck/releases) 下载。
