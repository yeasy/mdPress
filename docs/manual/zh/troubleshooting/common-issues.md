# 故障排查

请在书稿目录中运行以下命令。缺少工具或字体时，用 `mdpress doctor` 检查构建环境。章节、图片或链接有问题时，用 `mdpress validate` 检查书稿。配置似乎没生效时，用 `mdpress config show` 查看实际采用的设置。[环境检查说明](doctor.md)

## 找不到 Chrome

`mdpress build` 默认导出 PDF，需要 Chrome 或 Chromium。如果只是想先读到书，可以运行 `mdpress build --format html`，然后打开终端列出的文件。要生成 PDF，在构建书稿的电脑上安装 Chrome 或 Chromium，再运行 `mdpress doctor`。如果在 Docker 里构建，用 `ghcr.io/yeasy/mdpress:full` 镜像生成 Chromium 版 PDF。[安装指南](../getting-started/installation.md)

已经装好浏览器仍提示找不到时，把 `MDPRESS_CHROME_PATH` 设为浏览器可执行文件的路径。下面的命令适用于把 Chrome 安装在「应用程序」目录的 Mac。

```sh
export MDPRESS_CHROME_PATH="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
mdpress build --format pdf
```

如果已经安装 Typst，也可以运行 `mdpress build --format typst`，用 Typst 生成 PDF。[输出格式](../guide/output-formats.md)

## PDF 中的汉字、日文或韩文显示为方框

检查**生成 PDF 的机器**上有哪些字体。即使自己的电脑能显示这些字，构建容器里也可能缺少相应的字体。使用内置 `technical` 或 `elegant` 主题时，Chromium 生成的 PDF 会嵌入含简体中文的印刷字体。自行指定的字体或样式表会影响最终排版。[PDF 字体与排版](../guide/output-formats.md)

如果使用自定义字体，在构建机器上安装包含缺失字符的字体，然后在 `book.yaml` 中填写字族名称。例如，已安装 Noto Sans CJK SC 时，可在 `style` 下写 `font_family: "Noto Sans CJK SC, sans-serif"`。重新生成 PDF，再检查原来显示方框的位置。

## 目录里少了一章，或章节顺序不对

运行 `mdpress config show`，找到 `chapters` 列表。如果缺少目标文件，把它加到 `book.yaml` 的章节列表或当前用作目录的 `SUMMARY.md` 中。目录中的路径相对于书稿目录。如果依靠 mdPress 自动查找章节，检查命令是否指向这本书所在的文件夹。发布前可以运行 `mdpress validate --strict` 检查遗漏的章节。[项目结构](../getting-started/project-structure.md)

## 章节链接打不开

运行 `mdpress validate`，打开提示中指明的章节。从该章节所在的文件夹开始核对链接路径，文件名的大小写也要一致。例如，`[安装](../setup.md#requirements)` 指向上一级目录中的 `setup.md`。确认这个文件已收录为章节，目标标题的锚点仍是 `requirements`，改好后再运行一次检查。[编写章节链接](../guide/writing-content.md)

## 图像不显示

先看 Markdown 中写的相对路径。例如，章节文件是 `chapters/start.md`，图片是书稿根目录下的 `assets/setup.png`，章节中应写 `![安装界面](../assets/setup.png)`。运行 `mdpress validate` 可以检查本地图片引用。如果图片只在断网构建时缺失，把远程图片保存到项目里，再把章节里的链接改成本地路径。[在章节中插图](../guide/writing-content.md)

## Mermaid 图表错误

先看构建提示中的规则名称。`mermaid-not-prerendered` 表示 mdPress 未能通过 Chrome 预先画好图表。如果需要离线阅读 HTML 或 EPUB，请运行 `mdpress doctor` 检查浏览器，然后重新构建。`mermaid-render-failed` 表示有一张图无法绘制。打开提示中指明的章节，修正对应的图表后重新构建。也可以先用下面这张只有两个节点的流程图检查能否正常画图。[图表写法](../guide/markdown-extensions.md)

````markdown
```mermaid
flowchart LR
  A[起草] --> B[审阅]
```
````

## 网站能打开，但无法搜索

导出并复制整个网站目录。从磁盘打开网站时，搜索会读取 `index.html` 旁边的 `search-index.js`。部署到服务器后，检查同一目录下的 `search-index.json` 能否访问。打开网站，按 **⌘K** 或 **Ctrl+K**，用某一章中特有的词试搜。单文件 HTML 会直接搜索文件中的正文，单独发送这个文件即可。[书内搜索](../guide/search.md)

## PDF 中有空白或缺失的页面

先导出单文件 HTML，找到出问题的段落。如果 HTML 也缺少整章，运行 `mdpress config show` 核对目录。如果只有 PDF 分页不对，检查自定义打印样式是否在该位置强制分页。若命令明确提示生成 PDF 超时，可以调大 `book.yaml` 中 `output.pdf_timeout` 的值后重试。例如，在 `output` 下写 `pdf_timeout: 300`，就允许构建运行五分钟。[PDF 配置](../reference/configuration.md)

## 构建缓慢

写作时可用 `mdpress serve --open` 预览，每次保存后即可看到修改。导出耗时较长时，先只生成需要的格式，例如运行 `mdpress build --format pdf --verbose`，查看时间花在哪个阶段。`mdpress cache info` 可显示缓存的位置和大小。需要比较停用缓存后的一次构建时，在该命令中加上 `--no-cache`。[构建性能](../best-practices/performance.md)

## 插件无法加载，构建停止

`book.yaml` 中声明的插件只要有一个加载不了，`mdpress build` 和 `mdpress serve` 就会停止，避免发布一本缺了插件效果的书。按错误信息中的插件名检查 `path` 是否正确、文件是否在书稿目录内。在 macOS 和 Linux 上，还要用 `chmod +x` 给文件加上可执行权限。想先导出书稿，可以运行 `mdpress build --no-plugins`。[插件加载失败的原因](../plugins/building-a-plugin.md)

## 升级问题

运行 `mdpress upgrade --check` 可以检查是否有新版本。如果 `mdpress upgrade` 提示当前版本由 Homebrew 等包管理器安装，请使用它给出的升级命令。

如果提示无法用第二个来源确认校验和，说明电脑上没有 cosign，Homebrew tap 也无法核对这次下载。Windows 上，或新版刚发布的几分钟内会出现这种情况。安装 [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 后重试，或直接从[发布页](https://github.com/yeasy/mdPress/releases/latest)下载新版。如果提示两处校验和不一致，请不要安装这份文件。[升级时的校验](../reference/cli-commands.md#upgrade)

更新后回到平常使用的终端，运行 `mdpress --version` 确认版本。[安装与更新](../getting-started/installation.md)

## 其他帮助

反馈时请附上 mdPress 版本、操作系统、完整命令和错误信息。若构建失败，可以给原命令加上 `--verbose` 再运行一次。若是排版问题，附上一小段能重现问题的书稿和相关 `book.yaml` 配置，维护者就能按相同条件检查。[提交问题](https://github.com/yeasy/mdPress/issues)

使用 macOS 应用时，先打开「设置 → 诊断 → 详细日志」，重现一次问题，再选「帮助 → 导出诊断信息…」。检查报告内容后保存，附在问题反馈中。报告列出应用和 macOS 版本，以及本次运行中应用做了什么，例如引擎运行、导入、AI 请求耗时和阅读页面中的脚本错误。报告不包含你的文字、选中的内容和 AI 对话，网址只保留网站名，个人主目录显示为 `~`。详细日志 24 小时后自动关闭。开发者可以实时查看同样的事件：

```sh
/usr/bin/log stream --level debug --predicate 'subsystem == "io.github.yeasy.mdpress.desktop"'
```
