# 快速入门

下面用命令行做一本中文样书。如果你刚解压下载包，终端还找不到 `mdpress`，请先按[安装指南](installation.md)中对应系统的步骤操作。想在 Mac 窗口中编辑和导出，可以看[桌面版指南](../guide/desktop.md)。

## 创建样书，直接试写

在准备存放书稿的文件夹中运行以下命令。如果已有名为 `my-book` 的非空文件夹，请换一个项目名。

```sh
mdpress quickstart my-book --lang zh-CN
mdpress serve --edit --open my-book
```

让终端保持运行。如果浏览器没有自动打开，访问终端里显示的网址。点击前言中的一句话，试着改写。停笔片刻，改动会自动保存到 `preface.md`。

想从空白书稿开始，可以在第一条命令末尾加上 `--blank`。打开书稿后，点击 **开始写作**，在标题下面输入正文。文字会自动保存到 `chapter.md`。点击 **返回预览** 即可查看排版。

要添加章节，在 `book.yaml` 同级目录新建一个 Markdown 文件。打开[发布检查](../guide/live-preview.md)，点击新文件旁的 **加入目录…**，选择位置并确认。书名和作者可在 `book.yaml` 中修改。

## 导出改好的书

在浏览器中选 **更多 → 发布检查**，核对章节和随书文件，然后点 **下载单文件网页**。打开下载的文件，搜前言中刚改的那句话，再从目录跳到下一章。

也可以在终端按 Ctrl+C 停止预览，运行以下命令。

```sh
mdpress validate my-book --strict
mdpress build my-book --format html
```

用浏览器打开 `my-book/my-book.html` 即可阅读。这一个文件就包含整本书，可以直接发给别人。要发布为网站，运行 `mdpress build my-book --format site`，把生成的 `my-book/_book/` 目录中的文件上传到静态网站托管平台。导出 PDF 和 EPUB 的方法见[输出格式](../guide/output-formats.md)。
