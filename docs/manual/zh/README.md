# mdPress 用户手册

把一叠 PDF、网页和笔记整理成章节，写成自己的书。用原生 Mac 版编辑 Markdown，或在 Windows、macOS 和 Linux 上用浏览器写作、用命令行发布。

## 发布第一本书

[安装原生 Mac 版](getting-started/installation.md#macos-桌面版)，选「文件 → 从示例创建书稿…」，选好位置，点「创建」。改一句话，按 ⌘S 保存。选「文件 → 导出…」，选择「整本书」和「单文件网页」，就能把整本书发给朋友。[Mac 版指南](guide/desktop.md)

在 Windows、macOS 或 Linux 上，若已能在终端运行 `mdpress`，可用下面两条命令生成中文样书。直接解压使用的读者请参照[命令行安装步骤](getting-started/installation.md#命令行版)。

```sh
mdpress quickstart my-book --lang zh-CN
mdpress build my-book --format html
```

在浏览器中打开 `my-book/my-book.html` 即可阅读。要修改前言，编辑 `my-book/preface.md` 后再运行一次导出命令。想在写作时随时看到效果，可按[快速入门](getting-started/quickstart.md)打开实时预览。

## 发布自己的书稿

- **已有 Markdown 文件。** 传入一个文件可以单独发布一篇文章，传入书稿文件夹可以发布整本书。mdPress 如何查找章节，见[项目结构](getting-started/project-structure.md)。
- **已有章节目录。** 可以沿用 GitBook 的目录或 MkDocs 的导航。要调整章节顺序、书名或主题，见[配置说明](getting-started/configuration.md)。
- **从 PDF 开始。** 在 Mac 版选「文件 → 导入为 Markdown…」生成可编辑的书稿。开发版命令行也支持 [PDF 导入](reference/cli-commands.md#import)。
- **查找资料。** 在 Mac 版打开资料文件夹，点「设置知识库…」，即可在[文件夹知识库](guide/knowledge-base.md)中查找原文和出处。
- **准备交给读者。** 先选[输出格式](guide/output-formats.md)，在[实时预览](guide/live-preview.md)中检查书稿，也可以[设置自动发布](best-practices/ci-cd.md)。
- **遇到问题。** 使用上的疑问见[常见问答](troubleshooting/faq.md)，构建报错见[故障排查](troubleshooting/common-issues.md)。要查某个命令的参数，请看[命令参考](reference/cli-commands.md)。
