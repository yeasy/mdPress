# mdPress 用户手册

在 Windows、macOS 或 Linux 上，搜索资料文件夹，把 PDF、网页和 EPUB 整理成章节，在桌面应用或浏览器里编辑 Markdown，再导出网站、单文件 HTML、PDF 或 EPUB。

## 发布第一本书

按[安装指南](getting-started/installation.md)下载 **mdPress Desktop**。选「试读一篇示例」，改一句话，保存后点「导出」。[跨平台桌面版指南](guide/cross-platform-desktop.md)介绍了写作、查资料和出版的完整流程。Mac 用户也可以继续使用[原生 Mac 版](guide/desktop.md)。

如果已经能在终端运行 `mdpress`，用下面两条命令就能生成一本中文样书。

```sh
mdpress quickstart my-book --lang zh-CN
mdpress build my-book --format html
```

在浏览器中打开 `my-book/my-book.html` 即可阅读。要修改前言，编辑 `my-book/preface.md` 后再运行一次导出命令。想在写作时随时看到效果，可按[快速入门](getting-started/quickstart.md)打开实时预览。

## 发布自己的书稿

- **已有 Markdown 文件。** 传入一个文件可以单独发布一篇文章，传入书稿文件夹可以发布整本书。mdPress 如何查找章节，见[项目结构](getting-started/project-structure.md)。
- **已有章节目录。** 可以沿用 GitBook 的目录或 MkDocs 的导航。要调整章节顺序、书名或主题，见[配置说明](getting-started/configuration.md)。
- **从 PDF 开始。** 运行 [`mdpress import report.pdf -o draft`](reference/cli-commands.md#import)，再用 `mdpress serve --edit --open draft` 打开新稿。
- **查找资料。** 在资料文件夹中运行 `mdpress kb index --open`，打开[文件夹知识库](guide/knowledge-base.md)，按关键词查找原文和出处。
- **准备交给读者。** 先选[输出格式](guide/output-formats.md)，在[实时预览](guide/live-preview.md)中检查书稿，也可以[设置自动发布](best-practices/ci-cd.md)。
- **遇到问题。** 使用上的疑问见[常见问答](troubleshooting/faq.md)，构建报错见[故障排查](troubleshooting/common-issues.md)。要查某个命令的参数，请看[命令参考](reference/cli-commands.md)。
