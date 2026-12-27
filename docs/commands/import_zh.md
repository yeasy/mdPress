# `mdpress import`

[English](import.md)

把网页和本地 HTML、PDF、EPUB 文件转成可编辑的 Markdown。比如，要在浏览器里修改一份 PDF 的正文，只需运行两条命令。

```sh
mdpress import report.pdf -o report
mdpress serve report --edit --open
```

修改会保存在新建的 `report` 文件夹里，原 PDF 保持不变。

## 用法

```sh
mdpress import <source>... [flags]
```

按阅读顺序传入一个或多个网页地址或本地文件。每个网页或 HTML 文件成为一章。合并多份资料时，每份 PDF 或 EPUB 的章节都放在单独的文件夹里。网上的 PDF 和 EPUB 需先下载到本地。

| 参数 | 作用 |
| --- | --- |
| `-o`、`--output` | 为书稿新建的文件夹。默认在当前目录下以书名命名。该文件夹必须尚不存在或为空。 |
| `--title` | 书名。单独导入时，默认使用网页或 EPUB 的标题，或去掉扩展名的 PDF 文件名。 |
| `--author` | 作者。默认使用网页或 EPUB 中的作者。 |
| `--no-images` | 图片保留网络链接，不在书稿中保存副本。 |
| `--json` | 以 JSON 输出结果：文件夹、书名、章节数、图片数和警告。 |

## 示例

```sh
mdpress import https://go.dev/blog/go1.22
mdpress import https://example.com/part-1 https://example.com/part-2 -o series
mdpress import saved-page.html -o notes
mdpress import novel.epub -o novel
mdpress import guide.epub notes.html report.pdf -o reading
```

改好正文后，回到终端按 Ctrl+C 停止预览。运行下面的命令，就能把修改后的报告导出成单文件网页和电子书。

```sh
mdpress build report --format html,epub
```

## 导入 PDF

mdPress 在本机读取 PDF 的文字层，每个有文字的页面生成一章。例如，一份十页的 PDF，第 3 页会存为 `03-page-3.md`。导入时会列出未能提取文字的页码，后续页面保留原来的编号。

要识别扫描件，请先安装 [Tesseract](https://tesseract-ocr.github.io/tessdoc/Installation.html) 和所需的语言包。终端能找到 `tesseract` 时，mdPress 会自动对没有文字的页面做文字识别（OCR）。默认识别英文和简体中文（`eng+chi_sim`）。可用环境变量 `MDPRESS_OCR_LANG` 指定语言，如 `chi_sim` 表示简体中文，`eng` 表示英文。

请对照原文检查文字和阅读顺序，尤其是分栏、表格和公式。有些 PDF 中，行末的断词符和编号中的连字符无法区分。为保留编号，mdPress 会保留连字符，请核对跨行的英文单词。PDF 内的图片不会复制到书稿中。请使用已解锁的 PDF，文件大小不超过 128 MiB，页数不超过 2,000 页。如果整份 PDF 都提取不到文字，导入会停止，不生成书稿。

## 导入结果

- **书稿文件。**文件夹中包含 `book.yaml`、`SUMMARY.md`、每章一个 Markdown 文件。需要保存图片时还会创建 `images` 文件夹。来自网页的章节会在 front matter 的 `source` 中记录原地址。
- **只保留正文。**对于网页，mdPress 保留正文，去掉导航、侧栏、评论、分享链接和相关文章列表。标题、列表、表格、带语言标记的代码块、带说明的图片，以及 KaTeX、MathML 和维基百科中以 TeX 书写的公式都会保留。
- **本地图片。**导入本地 HTML 时，mdPress 只复制网页所在文件夹及其子文件夹里的本地图片，跳过隐藏路径和符号链接。
- **网页图片。**图片（包括延迟加载的图片）下载到 `images/`，按内容命名，同一张图只保存一次。无法下载的图片保留网络地址，并在警告中列出。使用 `--no-images` 可让所有图片都保留网络链接。
- **EPUB 结构。**EPUB 会保留阅读顺序、目录中的分部、封面和章节之间的链接。带 DRM 保护的书无法导入。
- **安全的 Markdown。**导入的书稿设置 `markdown.allow_html: false`，网页中的标记不会在读者的浏览器中运行。看起来像 Markdown 语法、模板变量或公式的文字会被转义。

在 Mac 上也可以用[桌面版](../manual/zh/guide/desktop.md)的「文件 → 导入为 Markdown…」。桌面版使用 macOS 自带的文字识别功能处理扫描件。

[构建书籍](build_zh.md) · [检查项目](validate_zh.md) · [预览书籍](serve_zh.md)
