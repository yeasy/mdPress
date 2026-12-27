# 输出格式

`mdpress build` 可以在一次运行中生成一种或多种格式。

## 格式

| 格式 | 你会得到什么 | 说明 |
| --- | --- | --- |
| `pdf` | `book.pdf` | 适合打印或分发，保留分页。构建时需要 Chrome 或 Chromium，Mac App 除外。 |
| `html` | `book.html` | 整本书放在一个文件中，用浏览器即可打开。 |
| `site` | `_book/` | 用来部署网站，每章一页，带搜索和侧栏导航。 |
| `epub` | `book.epub` | 适合在电子书阅读器中阅读，可调整字号。 |
| `typst` | `book-typst.pdf` | 用 Typst 排版 PDF。构建时须能在终端运行 `typst` 命令。 |

离线阅读时，单文件 HTML 和 EPUB 都能显示已经排好版的公式。构建时，mdPress 也会将成功绘制的 Mermaid 图嵌入书中：命令行用 Chrome 或 Chromium 绘制，Mac App 用 macOS 自带的 WebKit 绘制。若某张图无法嵌入（例如用户旅程图），打开 HTML 时浏览器会尝试从公共 CDN 加载 Mermaid 来绘图，EPUB 则显示图表源码。访问指向外部资源的链接仍需联网。[公式与图表用法](markdown-extensions.md)

## 过长的代码和图

在站点和单文件 HTML 中，一块内容不会占满好几屏：

- 超过 60 行的代码块先显示开头约 20 行，点「展开全部」查看其余部分，看完可在末尾收起。复制按钮始终复制全部代码。
- 比一屏高的图会缩小显示，最多缩到原来的七成，保证文字能看清。缩小后仍过高的 Mermaid 和 PlantUML 图先显示上半部分，点「展开全图」按原大小查看整张图。

在页面中查找、跳转到某处或打开笔记时，如果目标在收起的部分，会自动展开。刷新页面后，展开过的内容保持展开，阅读位置不变。打印时始终完整显示，PDF 和 EPUB 不受影响。

## 构建多种格式

```bash
mdpress build --format pdf,html,epub
mdpress build --format all
```

用 `--format all` 可同时生成站点、单文件 HTML、EPUB 和 PDF。其中的 PDF 需要 Chrome 或 Chromium，Mac App 除外。要比较两种 PDF 排版效果，请同时安装 Typst，再运行 `mdpress build --format pdf,typst`。以 `book` 为文件名的书稿会生成 `book.pdf` 和 `book-typst.pdf`。

### 用 Typst 生成 PDF

`typst` 后端使用与其他格式相同的 Markdown 解析器（支持 GFM 表格、任务列表、删除线和脚注），并把所有正文按字面交给 Typst，因此 `//`、`~`、`--`、`[`、`#`、`$` 等在 Typst 中有特殊含义的字符都会原样输出。远程图片会被下载、`data:` 图片会被解码后嵌入（无法获取或不存在的图片以其替代文本代替，并给出警告）。每个标题都带有与网站输出相同的 id，因此指向标题（`#setup`）、其他章节（`install.md`）以及其他章节中标题（`install.md#setup`）的链接都会在 PDF 内跳转；目标不存在的链接只保留文字，并给出警告。

数学公式会被原生排版（离线完成，不依赖网络），识别规则与 HTML 输出相同（`$…$` 为行内公式，独占一行的 `$$…$$` 为独立公式）。支持常用的 LaTeX 子集：上下标、`\frac`、`\sqrt`、希腊字母、运算符、关系符与箭头、带上下限的求和、求积、积分与 `\lim`、`\left…\right`、`\mathbf`/`\mathrm`/`\mathbb`/`\mathcal`、`\text`、`\hat`、`\vec` 等重音符号，以及 `matrix`/`pmatrix`/`bmatrix`/`vmatrix`、`cases`、`aligned`/`align` 和 `equation` 环境。使用了其他命令的公式会以 LaTeX 源码显示，并给出指明不支持命令的警告。

原始 HTML 中的 `<img>`（包括 `width`）、`<br>`、`<b>`/`<strong>`、`<i>`/`<em>`、`<sub>`/`<sup>`、`<kbd>`、`<code>`/`<pre>`、`<a href>` 以及 `align="center"` 会被渲染；其他标签被去掉而保留其文字，脚本、样式和注释不会输出。

Typst 是两种 PDF 引擎中较轻的一种：不需要浏览器，适合 CI 和服务器，但支持的样式较少。它与 Chromium PDF 一样，从主题和 `book.yaml` 读取页面尺寸、页边距、字体、字号、行高和语言；不支持 `style.custom_css`、主题配色、`code_theme`（代码块使用 Typst 自带的高亮）、水印、封面图和页眉页脚。书稿的样式以 Chromium PDF（`--format pdf`）为准，Typst 不追求与它逐项一致。

构建失败或超时时，之前的 `book-typst.pdf` 保持不变；大型书籍若需要超过默认 120 秒，请调大 `output.pdf_timeout`。

## 输出路径

多格式构建会先为每种格式列出一行 `Planned` 和最终绝对路径，站点列出入口 `index.html`。若只想核对路径，运行以下命令。

```bash
mdpress build --format html,epub,site --output release/manual --plan
```

`--plan` 读取书稿配置后退出，不渲染正文、不运行书稿插件，也不写入成品。远程书稿需要先获取仓库。含 `LANGS.md` 的书稿会列出各语言的成品和语言选择页。确认后去掉 `--plan` 即可构建。常规构建的 `--quiet` 只保留最后的生成结果和错误；显式指定 `--plan --quiet` 仍会列出计划。

对于文件类格式，`--output` 设置基础路径，mdPress 会追加格式后缀：

- `book.pdf`
- `book.html`
- `book.epub`
- `book-typst.pdf`（typst 格式）

如果传入的是一个目录——已存在的目录，或任何以斜杠结尾的路径——文件会写入该目录。若同时请求 `site` 和文件类格式，站点页面会就地写入，不清理已有文件。其他路径会被当作文件名基名处理：`--output release/manual.html` 会生成 `release/manual.html`、`release/manual.pdf`，站点则在 `release/manual_site/`。

当 `site` 是**唯一**请求的格式时，`--output <路径>` 就是站点目录本身——没有 `_site` 后缀，也不去猜这个路径是否已经存在：

```bash
mdpress build --format site --output ./dist   # -> dist/index.html
```

只有在 `site` 与文件类格式一起请求时才会出现 `_site` 后缀，因为那时两者共用同一个基名。

站点默认输出到项目下的 `_book/`，`mdpress serve` 也使用这个目录。构建成功后，mdPress 会整体替换独立站点目录，清理改名或删除章节留下的旧页面。请将原稿和附件放在站点目录之外。若站点与单文件 HTML 或 EPUB 一起导出，刷新预览会保留各语言的下载文件。要单独发布干净的站点，可用 `--output ./website` 指定新目录。

**多语言例外：**含 `LANGS.md` 的项目会在输出根目录下为每种语言构建一棵树——
`<输出目录>/en/`、`<输出目录>/zh/`——`<输出目录>/index.html` 会打开适合读者的语言。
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

设置 `site_url` 后，每个页面还带有供搜索引擎读取的结构化数据（schema.org 的 `Book`、`Chapter`，以及目录中的层级路径）。

### 托管图书

发布图书的网站可以加上自己的内容，不用改动书稿，也不用修改生成的页面。

**加入自己的内容。**`output.head_html`、`output.sidebar_html` 和 `output.menu_html` 分别把原始 HTML 加在每个页面的 `<head>` 末尾、侧边栏书名上方和**更多**（⋯）菜单里工具一组的开头。

**设置放在书稿之外。**把设置写进自己的文件，构建时传入。无论书稿有没有 `book.yaml`，这些设置都优先于书稿自己的设置：

```yaml
# hosting.yaml
output:
  site_url: https://example.com/books/cooking/
  head_html: <script src="/statistics.js" defer></script>
  sidebar_html: <a href="/books/">← All books</a>
languages:            # 仅用于含 LANGS.md 的项目
  zh:
    output:
      sidebar_html: <a href="/zh/books/">← 书架</a>
```

```bash
mdpress build ./cooking --format site --overlay hosting.yaml --output public/books/cooking
```

文件中可以写 `book` 和 `output` 下的任何设置。对多语言项目，`site_url` 是整个项目的地址，mdPress 会为每种语言加上它的目录。

**供网站读取的图书信息。**站点中的 `site.json` 列出书名、副标题、简介、作者、语言、版本、封面，以及按阅读顺序排列的全部页面。多语言项目还会列出各种语言。在另一种语言的 `site.json` 中，`path` 相同的页面就是译文。各语言都在自己的目录里时，输出根目录也有一份 `site.json` 列出它们。路径都相对于该文件，设置了 `site_url` 时还有 `url` 字段：

```json
{
  "title": "烹饪",
  "language": "zh-CN",
  "cover": "assets/cover-1f0c….png",
  "languages": [
    { "name": "English", "language": "en-US", "path": "../en/" },
    { "name": "中文", "language": "zh-CN", "path": "./" }
  ],
  "pages": [
    { "path": "index.html", "title": "烹饪", "source": "README.md" },
    { "path": "01_knives.html", "title": "刀具", "number": "1", "source": "01_knives.md" }
  ]
}
```

### 字号

站点和单文件 HTML 的正文默认 18px，手机上 17px；`elegant` 主题大 1px，`minimal` 主题小 1px。要为整本书换一个字号，设置 `style.font_size`。

在站点中，按 ⌘+ / ⌘−（Windows 和 Linux 上是 Ctrl + / Ctrl −）放大或缩小正文，或打开页首的**更多**（⋯），在**字号**一栏调整，从 90% 到 140% 共六档。变的只有这一章的文字：标题、代码、表格和图注按同样的比例缩放，文字重新换行；栏宽、图片、侧栏和页首保持原样，双页仍是双页。调整后停在正在读的地方，浏览器会记住这个选择；在本机预览的几本书[共用同一个选择](live-preview.md#several-books-at-once)。

⌘0（Ctrl 0）恢复原字号，也会恢复浏览器自己的缩放。需要连图片一起放大整个页面时，用浏览器菜单里的缩放。单文件 HTML、PDF 和 EPUB 没有这个选项，打印也不受影响；Mac 应用见[在 Mac 上编辑和导出书稿](desktop.md)。

### 放大看图

点一下正文里的图片，就能单独看它，大小撑满窗口；在图上再点一下，点中的地方会放得更大，拖动或滚动可以看别处，再点一下缩回。按 Esc、点图片外面或右上角的 × 回到书页，位置不变。照片最多放大到原尺寸的两倍，免得发糊；SVG 没有这个限制。带链接的图片仍然打开链接。

站点、`mdpress serve` 和 Mac 应用都可以这样看图，编辑书稿时也一样。单文件 HTML 点图也会放大，按 ← / → 切换上一张、下一张。

### 行距

打开页首的**更多**（⋯），在**行距**一栏选择紧凑、标准或宽松。标准是书稿自己的行距（主题或 `style.line_height`），紧凑约为它的 0.9 倍，宽松约 1.15 倍，段落和列表的间距随之变化。切换后仍停在正在读的地方，浏览器会记住这个选择；在本机预览的几本书[共用同一个选择](live-preview.md#several-books-at-once)。单文件 HTML、PDF 和 EPUB 没有这个选项；Mac 应用在设置中选择行距。

### 触屏与高对比度

在手机和平板上，页首按钮、收藏按钮和菜单项的点击范围约为 44×44，图标大小不变；屏幕很窄时，页首按钮会略小。

系统开启“增强对比度”后，站点和 Mac 应用的实时编辑器会加深文字、图标和分隔线（深色模式下则调亮），并用这组颜色代替书稿主题的颜色。代码高亮和图片不变，打印也不受影响。

系统开启“减少动态效果”后，单文件 HTML 的目录会立即展开或收起。点击章节或返回页首时，页面直接跳到目标位置。

### 双页阅读

屏幕够宽时，一章可以像摊开的书一样，左右两页并排阅读。打开页首的**更多**（⋯），选择**双页阅读**；再选一次回到上下滚动。浏览器会记住这个选择；在本机预览的几本书[共用同一个选择](live-preview.md#several-books-at-once)。

窗口第一次宽到放得下双页时，页首会轻轻提示一次，点一下就切到双页。不理会的话，几秒后它自己消失，以后不再出现；它只占页首的空白处，不遮挡也不移动正文。

- 一章从序言到最后一节连着排，节与节之间不留空白页，只有新的一章另起一页。网址、目录和页首的名称跟着正在读的那一节；点击同一屏上另一节的文字，就转到那一节。
- 按 ← / →、空格、Page Up / Page Down，滚动滚轮，左右滑动，或点击左右页边，都会翻过两页。翻页时直接切换；滑动一次只翻一次，滑得再快也一样。在本章最后继续往后翻，进入下一章；在第一页往前翻，回到上一章的最后一页。Home 和 End 到整章的开头和末尾。
- 整章只有一页时居中显示，旁边不留空白页。章末留有余地时，正文下面给出下一章的链接。
- 页脚显示页码和整章总页数，只有一页时不显示。本页有站点页脚时，它在本章最后一页的底部，与页码同一行。当前这一节的目录在页首的名称菜单里。
- 标题不会单独留在页底，段落不会只剩一行在另一页；图片、短代码和小表格尽量不拆开，太长的代码和表格接到下一页。图表与图注、表注始终在同一页，也尽量紧跟提到它的段落。这一页剩下的地方放不下时，图片先略微缩小；还放不下，就像印刷书那样，后面的正文先补满这一页，图表移到对页或下一页。图表不会排到提到它的段落之前，也不会移出所在的节，最多越过一个小节标题；写着“上图”“下表”的段落不会越过图表。没有图注的图保持原位。一页放不下，或者不拆就会空出大半页时，表格才会拆开。表格只在两行之间拆开，表注跟着最后一行。折到下一行的代码向里缩进。列表后面空一行。左右两页的正文行对齐。
- 调整窗口、字号或行距会重新分页，仍停在正在读的地方。
- 在可以编辑的预览里，点击文字就在双页中编辑，光标移到别的页时自动翻页。编辑整章源码，或打开比一页长很多的代码块时，暂时变回一栏，编辑完恢复双页。

按原字号算，每页放不下约 23 个汉字宽、11 行高时，页面自动回到上下滚动，窗口变宽后再恢复双页。放大文字一般不影响双页，除非一行已放不下 16 个汉字。单文件 HTML、PDF 和 EPUB 没有这个选项。

各节按书的目录归入一章：目录里一个条目和它下面的条目算一章。如果下面大多还有自己的下级，这个条目算一篇，其中每个下级条目各成一章。超过 40 页网页的一章，以及直接从磁盘打开的站点，每节仍单独分页。

### 阅读工具

**本页目录**列出本页的各级标题，到四级为止。点击标题可跳到该处，点击“本页目录”四个字则回到页首。

在阅读站点中，鼠标在书内链接上停留约一秒，可预览目标小节的说明和示例。触屏上点链接旁的预览图标，使用键盘时用 Tab 聚焦预览按钮，再按 Enter。点击正文链接或预览中的标题可跳转，按 Esc 收起预览。问答出处也能预览。

通过 HTTP 打开站点，例如运行 `mdpress serve --open`。在正文中选中文字，松开鼠标后，旁边的页边会出现几个淡色图标，依次是复制、高亮和写笔记，鼠标移近时变清晰；启用阅读助手后还有“问这段”。高亮和笔记须在同一段内选择，列表和表格中的文字可以复制。点一下高亮，页边会出现同样的图标，可取消高亮或补写笔记。带笔记的文字下有虚线，末尾有一个小圆点，点一下就在原文旁的气泡里显示笔记，可编辑、复制或删除；写笔记也在气泡里完成。点别处或按 Esc 收起。取消高亮或删除笔记后，可在提示中点**撤销**。章标题旁的收藏按钮保存整章。打开**我的笔记**，选择**沿划线重读**，即可按章节和段落顺序逐条回到原文。点同一面板中的**导出 Markdown**，可将高亮、笔记和章节收藏存为一个以书名命名的文件，内容按章节和阅读顺序排列，标题可跳回站点原文。再点一次**我的笔记**即可收起面板。

已保存的笔记和收藏按书和版本保存在当前浏览器中，清除站点数据前请先导出。写了一半的笔记会留在**我的笔记**里，可以在同一标签页里跨章继续写。刷新页面或关闭标签页前，请点**保存笔记**。

在站内跳到另一章或小节后，点浏览器的后退或前进按钮，就能回到上次离开时读到的段落。

**问这本书**是可选功能。读者可以连接自己电脑上的 Ollama 模型，作者发布站点时无需安装模型。首次使用时，按以下步骤连接。

1. 在运行浏览器的电脑上启动 Ollama。可以打开 Ollama 桌面应用，也可以在终端运行 `ollama serve`。阅读站连接的地址为 `http://127.0.0.1:11434`。
2. 下载文本模型，例如运行 `ollama pull gemma3:1b`。点击顶栏的**更多**（⋯），选择**阅读助手设置**，点击**查找本地模型**，选中已下载的模型，再点击**启用本机问答**。Ollama 版本需支持 `:local` 本地模型选择器。[示例模型说明](https://ollama.com/library/gemma3:1b)
3. 针对全书提问，或选中一段原文后提问。浏览器会把问题及相关原文片段发送给 Ollama。点击回答中的引用可核对上下文，再返回回答继续阅读。

用 `mdpress serve` 预览可信书稿并打开本机地址时，「阅读助手设置」还可选 **ChatGPT 套餐**、**OpenRouter** 或 **API 密钥**。用符合条件的 ChatGPT 账号登录并授权套餐额度，或用 OpenRouter 账号登录并使用该账号余额，也可填入支持的服务商 API 密钥。选好模型后为本书启用。当前阅读会话首次向云端提问时，可先核对接收方和要发送的原文片段。凭据保存在本机用户配置中（不在生成的网站里），并用存放在系统钥匙串中的密钥加密（macOS 钥匙串、Windows 凭据管理器，或 Linux 上 GNOME Keyring 等 Secret Service）。没有可用钥匙串时（例如无图形界面的 Linux 机器或容器），凭据以未加密形式保存在仅当前用户可读的文件中。静态网站和通过网络共享的预览使用本机 Ollama。

全书提问使用站点搜索索引，每章最多收录前 50,000 个字符。阅读较长章节时，也可以直接选中后面的原文提问。

如果 Ollama 已运行，但浏览器拦截了来自已部署站点的连接，可在 Ollama 的环境变量 `OLLAMA_ORIGINS` 中添加阅读站的确切来源，例如 `https://docs.example.org`，然后重启 Ollama。来源包含协议和端口，部分浏览器还需允许访问本地网络。[Ollama 配置说明](https://docs.ollama.com/faq#how-can-i-allow-additional-web-origins-to-access-ollama)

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

使用 Chromium 生成 PDF 时，顶层章节另起一页，目录中隶属该章的文件接续排版。英文段落左对齐。目录按层级区分章和节，分页时尽量让章名与首个小节排在同一页。图注居中，尽量与图片同页。

打印时会展开折叠内容。对于过宽的 Mermaid 横向流程图，如果改为从上到下排列能明显放大文字，PDF 会采用纵向布局。网页和源文件保持原样。

默认页眉左侧显示书名，右侧显示当前章名，页脚居中显示页码。配置示例和页边距要求见[页眉和页脚](../themes/headers-footers.md)。

如果首章是书稿根目录下的 `README.md`，可以直接用其中的图片作封面。例如，在文件中写入 `![图书封面](cover.png)`。mdPress 会将这张图移到 PDF 首页，正文中不再重复，源文件保持不变。选图规则见[配置参考](../reference/configuration.md)。

`output.tagged_pdf` 默认为 `true`。设为 `false` 可减小文件体积，但会丢失辅助阅读所需的结构标签。

使用内置 `technical` 或 `elegant` 主题时，Chromium PDF 默认采用随程序分发的印刷字体。
章名和正文的西文用 Source Serif 4，简体中文用 Noto Serif SC。
章号、目录页码和表格使用 Noto Sans SC 与 Source Sans 3，代码里的西文字符保留等宽。
构建时无需在线下载字体，PDF 会嵌入用到的字形。内置字体未覆盖的汉字由系统字体补充。
选择其他主题或配置 `style.font_family`、`style.custom_css` 后，沿用你设置的排版。

## ePub 合规性

各大书店（Apple Books、Kobo、Google Play 图书）会对每次上传运行 W3C 校验器 [epubcheck](https://www.w3.org/publishing/epubcheck/)，而浏览器能接受的标记并不都是合法的 EPUB。mdPress 会改写 EPUB 3 拒绝的内容，让你为网页写的书同样能作为 ePub 通过校验：

- **过时的表现型 HTML 转为 CSS。** `<div align="center">`、`<img align="right" hspace="8">`、`<td valign="top" nowrap>`、`<table border="1" cellspacing="0" bgcolor="#eee">`、`<center>`、`<font color="red">`、`<tt>`、`<strike>` 和 `<a name="…">` 会被转换为等效的样式和元素。你自己写的 `style` 依然优先。
- **远程内容会被打包，或转为链接。** 远程图片会下载进书中。无法下载的图片会变成指向原地址的链接，因为 EPUB 禁止远程图片。EPUB 核心格式（MP3、AAC、Ogg、Opus、MP4、WebM）的远程 `<audio>`/`<video>` 会保留，并在 manifest 中声明。远程的 `<iframe>`、`<embed>`、`<object>` 以及其他媒体格式会转为链接。
- **链接不会指向不存在的锚点。** 如果链接指向目标章节中不存在的锚点（最常见的是该章自己的 `# 标题`，它会被书中的章节标题取代），会改为跳到该章开头。指向不属于本书的 Markdown 文件的链接只保留文字、去掉链接（与 PDF 相同），构建时会给出警告。
- **非 HTML 标签会被拆除。** HTML 未定义的标签（例如自定义元素，或 `<special>` 这样写在尖括号里的词）会被去掉并给出警告，其中的内容保留。
- **文件名保持简短。** 归档中的章节文件按顺序命名（`ch001.xhtml`、`ch002.xhtml`……）而不按标题命名，因此长标题或非拉丁文字标题不会产生解压工具和 Calibre 无法创建的文件名。
- **默认封面为 PNG。** 有 Chrome 或 Chromium 时，生成的封面会打包为 1600×2560 的 PNG，所有阅读系统和书库视图都能显示；没有浏览器时仍为 SVG。

项目 CI 会构建一本包含上述所有写法的测试书以及本手册，只要 epubcheck 报出任何错误或警告就判为失败。要检查你自己的书，运行 `epubcheck book.epub`。可以用 `brew install epubcheck` 安装，或从 [W3C 发布页](https://github.com/w3c/epubcheck/releases) 下载。
