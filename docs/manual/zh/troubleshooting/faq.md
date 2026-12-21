# 常见问答

## 没装 Go，可以用 mdPress 吗？

可以。下载与你的系统和处理器匹配的命令行工具，解压后即可在终端运行。如果习惯用图形界面编辑和导出，Mac 桌面版也能打开同一套 Markdown 书稿。Windows 和 Linux 用户可以试用 [mdPress Desktop 预览版](../guide/cross-platform-desktop.md)。[安装指南](../getting-started/installation.md) · [Mac 桌面版指南](../guide/desktop.md)

## 可以在 Docker 里构建吗？

可以。把书稿目录挂载到容器内的 `/book`，然后指定导出格式。`ghcr.io/yeasy/mdpress` 镜像可以生成 HTML、网站和 EPUB。要生成 PDF，使用内置 Chromium 的 `ghcr.io/yeasy/mdpress:full`。安装指南中有完整命令。[使用 Docker](../getting-started/installation.md#docker)

## 已有 Markdown 文档，怎么做成书？

假设章节都在 `docs/` 里，从项目根目录运行 `mdpress serve docs --open` 即可预览。mdPress 可以自动查找目录中的章节，也可以沿用 GitBook 的 `SUMMARY.md`。如果是 MkDocs 项目，请指定 `mkdocs.yml` 所在的目录，让 mdPress 读取原有的章节顺序。一个仓库有多本书时，每次指定其中一本的目录。[项目结构](../getting-started/project-structure.md)

## 怎么添加章节、调整顺序？

如果 `book.yaml` 中有 `chapters` 列表，它的顺序就是阅读顺序。新建 Markdown 文件后，在列表中的相应位置填上章节标题和路径。如果书稿用 `SUMMARY.md` 编排目录，就在那里添加一条链接。例如，根目录的 `SUMMARY.md` 可以用 `[安装](guide/install.md)` 指向 `guide/install.md`。[组织大型图书](../best-practices/organizing-large-books.md)

## 能把另一份 Markdown 的正文插入当前章节吗？

mdPress 没有通用的 Markdown 文件包含指令。如果这段文字可以独立成章，就把文件加入目录，再从其他章节链接过去。如果需要把同一段正文插入多份文件，可以在运行 `mdpress build` 之前用脚本展开内容。

## 应该导出单文件 HTML，还是网站？

把整本书发给同事，选 `html`，对方收到一个文件就能打开。要发布文档网站，选 `site`，每章各有一个网页。在书稿目录运行下面的命令可以同时生成两种成品，终端会列出 HTML 文件和网站首页 `index.html` 的路径。

```sh
mdpress build --format html,site
```

发布到 GitHub Pages 等静态托管平台时，上传整个网站目录，包括搜索索引和资源文件。需要打印时，安装 Chrome 或 Chromium 后使用 `--format pdf`。如果已安装 Typst 命令行工具，也可以用 `--format typst` 生成 PDF。供电子阅读器阅读时，选 `--format epub`。[输出格式](../guide/output-formats.md) · [自动构建与发布](../best-practices/ci-cd.md)

## mdPress 需要网络吗？

安装好所需工具后，本地的 Markdown 和图片可以离线构建。从 GitHub 地址读取书稿、下载远程图片时需要联网。要制作离线版，可以把图片放进项目，在章节中用相对路径引用。

公式会在构建时排好版。如果书里有 Mermaid 图表，请在构建的电脑上安装 Chrome 或 Chromium，以便把能够绘制的图嵌入成品。未能嵌入的图表，HTML 和网站会在阅读时联网加载 Mermaid 来绘制，EPUB 中则会显示图表源码。[公式与图表](../guide/markdown-extensions.md)

## 可以直接写 LaTeX 公式吗？

可以。行内公式用 `$…$`，独立成行的公式用 `$$…$$`，也可以用语言标为 `math` 的代码块。试着把下面这段直接写进 Markdown 章节。

```markdown
半径为 $r$ 的圆，其面积为

$$A = \pi r^2$$
```

网站、单文件 HTML、EPUB 和 Chromium 生成的 PDF 都使用 mdPress 自带的 KaTeX 排版公式。用 Typst 生成 PDF 时，它支持一部分 LaTeX 命令，遇到不支持的命令会给出提示。[Markdown 扩展](../guide/markdown-extensions.md) · [输出格式](../guide/output-formats.md)

## 怎么添加脚注？

在句末加上脚注标记，再在同一章写出注释。两处 `^` 后的名称须一致。

```markdown
这次调研覆盖了三个团队。[^survey]

[^survey]: 访谈于二月进行。
```

## 读者怎么搜索全书？

在网站或单文件 HTML 中，Mac 用户按 **⌘K**，Windows 和 Linux 用户按 **Ctrl+K**。输入关键词，选择结果就能跳到原文。搜索在读者自己的浏览器中完成。阅读 PDF 或 EPUB 时，使用阅读器的查找功能。[书内搜索](../guide/search.md)

## 怎么更换主题？

在 `book.yaml` 的 `style` 下指定主题，然后重新构建。下面的设置会启用内置的 `elegant` 主题。

```yaml
style:
  theme: elegant
```

运行 `mdpress themes list` 可以查看内置主题。要自定义主题，把主题定义保存为 `themes/<主题名>.yaml`，并把 `style.theme` 设为对应的主题名。要微调现有主题，把 `style.custom_css` 设为 CSS 文件的路径即可。[主题设置](../themes/builtin-themes.md) · [自定义 CSS](../themes/custom-css.md)

## 可以使用自己的字体吗？

可以。把 `style.font_family` 设为所需的字族名称或字体列表。用 Chromium 生成 PDF 时，如果选用系统字体，请把它安装在生成 PDF 的电脑上。需要加载网页字体，或给标题和正文设置不同字体时，可使用自定义样式表。[自定义 CSS](../themes/custom-css.md) · [PDF 字体与排版](../guide/output-formats.md)

## 怎么添加封面、页眉和页脚？

如果首章是 `README.md`，可在其中写入 `![图书封面](assets/cover.png)`。使用 Chromium 生成 PDF 时，这张图会移到封面页，正文中不再重复。也可在 `book.yaml` 中将 `book.cover.image` 设为图片的相对路径，例如 `assets/cover.png`。请保持 `output.cover` 开启。

如需更改默认页眉或页脚，可分别设置 `style.header` 和 `style.footer`。[配置参考](../reference/configuration.md) · [页眉与页脚](../themes/headers-footers.md)

## 可以使用插件吗？

可以。在 `book.yaml` 中登记插件的可执行文件。本地构建会运行书稿声明的插件，有插件加载不了时构建会停止并指出是哪一个。构建远程书稿时，只有显式传入 `--allow-plugins` 才会运行其中的插件。[编写插件](../plugins/building-a-plugin.md)

## 可以直接从 GitHub 仓库构建吗？

可以。把仓库地址传给 `mdpress build`。如果书稿在仓库的子目录，用 `--subdir` 指定位置。例如，下面的命令会把 mdPress 自己的双语手册导出为网站。打开 `manual-site/index.html` 即可选择阅读语言。

```sh
mdpress build https://github.com/yeasy/mdPress --subdir docs/manual --format site --output ./manual-site
```

## 可以销售用 mdPress 制作的书吗？

可以。mdPress 采用 MIT 许可证，允许商业使用。出版自己的书时，请确认你有权发布其中的文字、图片和其他第三方材料。[mdPress 许可证原文](https://github.com/yeasy/mdPress/blob/main/LICENSE)

## 能给 PDF 设置打开密码吗？

先导出 PDF，再用 PDF 编辑器或加密工具设置密码。mdPress 本身没有 PDF 密码选项。

## 遇到问题可以去哪里求助？

遇到章节缺失、导出失败、链接打不开等问题，可以先看[故障排查](common-issues.md)。需要维护者协助时，附上 `mdpress --version` 的输出、运行的命令、错误信息和能够重现问题的最小书稿，到 [GitHub 提交问题](https://github.com/yeasy/mdPress/issues)。
