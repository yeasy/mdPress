# `mdpress import`

[English](import.md)

把网页、保存的 HTML 文件或 EPUB 转成可编辑的 Markdown 书稿，再按需构建为 PDF、EPUB 或网站。Markdown 是可编辑的中间环节，任何来源都能借此转成任何输出格式。

## 用法

```sh
mdpress import <source>... [flags]
```

来源可以是网页地址（`https://…`）、保存的 HTML 网页或 `.epub` 文件。传入多个来源时按给出的顺序合成一本书：每个网页或 HTML 文件成为一章；与其他来源一起导入的 EPUB 成为书中的一部分，放在单独的文件夹中。

| 参数 | 作用 |
| --- | --- |
| `-o`、`--output` | 为书稿新建的文件夹。默认在当前目录下以书名命名。该文件夹必须尚不存在或为空。 |
| `--title` | 书名。默认使用网页或 EPUB 的标题。 |
| `--author` | 作者。默认使用网页或 EPUB 中的作者。 |
| `--no-images` | 图片保留网络链接，不在书稿中保存副本。 |
| `--json` | 以 JSON 输出结果：文件夹、书名、章节数、图片数和警告。 |

## 示例

```sh
mdpress import https://go.dev/blog/go1.22
mdpress import https://example.com/part-1 https://example.com/part-2 -o series
mdpress import saved-page.html -o notes
mdpress import novel.epub -o novel
mdpress import guide.epub notes.html https://example.com/faq -o reading
```

导入后可预览或导出书稿。对于来源可信的本地书稿，给预览命令加上 `--edit` 即可在浏览器中编辑。

```sh
mdpress serve novel
mdpress build novel --format pdf,epub
```

## 导入结果

- **书稿文件。**文件夹中包含 `book.yaml`、`SUMMARY.md`、每章一个 Markdown 文件和 `images` 文件夹。来自网页的章节会在 front matter 的 `source` 中记录原地址。
- **只保留正文。**对于网页，mdPress 保留正文，去掉导航、侧栏、评论、分享链接和相关文章列表。标题、列表、表格、带语言标记的代码块、带说明的图片，以及 KaTeX、MathML 和维基百科中以 TeX 书写的公式都会保留。
- **图片。**图片（包括延迟加载的图片）下载到 `images/`，按内容命名，同一张图只保存一次。无法下载的图片保留网络地址，并在警告中列出。使用 `--no-images` 可让所有图片都保留网络链接。
- **EPUB 结构。**EPUB 会保留阅读顺序、目录中的分部、封面和章节之间的链接。带 DRM 保护的书无法导入。
- **安全的 Markdown。**导入的书稿设置 `markdown.allow_html: false`，网页中的标记不会在读者的浏览器中运行。看起来像 Markdown 语法、模板变量或公式的文字会被转义。

此命令不接受 PDF。PDF 记录的是文字画在哪里，而不是文档结构，从中重建书稿后需要对照检查。macOS 版 mdPress 可以用 **文件 › 导入为 Markdown…** 导入 PDF（包括扫描页），可单独导入，也可与其他文档一起导入。

[构建书籍](build_zh.md) · [检查项目](validate_zh.md) · [预览书籍](serve_zh.md)
