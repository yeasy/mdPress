# 快速入门

下面用命令行做一本中文样书。如果你刚解压下载包，终端还找不到 `mdpress`，请先按[安装指南](installation.md)中对应系统的步骤操作。想在 Mac 窗口中编辑和导出，可以看[桌面版指南](../guide/desktop.md)。

## 创建样书，打开成品

在准备存放书稿的文件夹中运行以下命令。如果已有名为 `my-book` 的非空文件夹，请换一个项目名。

```sh
mdpress quickstart my-book --lang zh-CN
cd my-book
mdpress build --format html
```

用浏览器打开当前文件夹里的 `my-book.html`。这一个文件就包含整本书，可以直接发给别人。要改正文，编辑项目里的 Markdown 文件即可。

## 改一句话，看看效果

```sh
mdpress serve --open
```

让终端保持运行。在编辑器中打开 `preface.md`，改一句话并保存，再到浏览器中打开前言查看变化。如果浏览器没有自动打开，访问终端里显示的网址即可。

要添加章节，先新建一个 Markdown 文件，再把路径加入 `book.yaml` 现有的 `chapters` 列表。项目生成的 README 中有可复制的例子。书名和作者也在 `book.yaml` 中设置。

## 导出改好的书

回到终端，按 Ctrl+C 停止预览，然后运行以下命令。

```sh
mdpress validate --strict
mdpress build --format html
```

重新打开 `my-book.html` 就能检查修改后的成品。要发布为网站，运行 `mdpress build --format site`，把生成的 `_book/` 目录中的文件上传到静态网站托管平台。导出 PDF 和 EPUB 的方法见[输出格式](../guide/output-formats.md)。
