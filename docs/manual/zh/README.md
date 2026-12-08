# mdPress 用户手册

写书、做技术文档或编团队手册，都可以用 mdPress 发布同一套 Markdown 书稿。读者可以在网站上搜索章节，你也可以把整本书作为一个 HTML 文件发给同事，导出 PDF 打印成册，或生成 EPUB 在电子书阅读器上阅读。

## 发布第一本书

喜欢用图形界面的 Mac 用户，可以按[桌面版指南](guide/desktop.md)打开样书，试着改一段文字，再导出成品。在 macOS、Windows 或 Linux 上使用命令行，请从[安装指南](getting-started/installation.md)开始。指南里有直接在下载目录运行的步骤。

如果已经能在终端运行 `mdpress`，用下面两条命令就能生成一本中文样书。

```sh
mdpress quickstart my-book --lang zh-CN
mdpress build my-book --format html
```

在浏览器中打开 `my-book/my-book.html` 即可阅读。要修改前言，编辑 `my-book/preface.md` 后再运行一次导出命令。想在写作时随时看到效果，可按[快速入门](getting-started/quickstart.md)打开实时预览。

## 发布自己的书稿

- **已有 Markdown 文件。** 传入一个文件可以单独发布一篇文章，传入书稿文件夹可以发布整本书。mdPress 如何查找章节，见[项目结构](getting-started/project-structure.md)。
- **已有章节目录。** 可以沿用 GitBook 的目录或 MkDocs 的导航。要调整章节顺序、书名或主题，见[配置说明](getting-started/configuration.md)。
- **搭建文件夹知识库。** 把装满 PDF、Markdown、DOCX、EPUB 和网页的文件夹直接变成可秒搜、可提问、支持 Claude Code 与 `mdpress kb` 检索的个人知识库，见[文件夹知识库](guide/knowledge-base.md)。
- **准备交给读者。** 先选[输出格式](guide/output-formats.md)，在[实时预览](guide/live-preview.md)中检查书稿，也可以[设置自动发布](best-practices/ci-cd.md)。
- **遇到问题。** 使用上的疑问见[常见问答](troubleshooting/faq.md)，构建报错见[故障排查](troubleshooting/common-issues.md)。要查某个命令的参数，请看[命令参考](reference/cli-commands.md)。
