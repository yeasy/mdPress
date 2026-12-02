# 安装

**使用预编译的命令行版无需安装 Go。** 下载适合你电脑的版本、解压，然后在终端中运行即可。

## 下载并生成第一本书

打开[最新发布页](https://github.com/yeasy/mdpress/releases/latest)。在 **Assets** 中，按电脑型号选择以对应名称结尾的文件。

| 电脑 | 文件名结尾 |
| --- | --- |
| Apple 芯片的 Mac | `darwin_arm64.tar.gz` |
| Intel 芯片的 Mac | `darwin_amd64.tar.gz` |
| x64 的 Windows 电脑 | `windows_amd64.zip` |
| ARM64 的 Windows 电脑 | `windows_arm64.zip` |
| x86-64 的 Linux 电脑 | `linux_amd64.tar.gz` |
| ARM64 的 Linux 电脑 | `linux_arm64.tar.gz` |

不确定型号时，Mac 可查看「关于本机」，Windows 可查看「设置 → 系统 → 关于 → 系统类型」。

### Windows

右键点击 ZIP 文件，选择「全部解压缩」。在文件资源管理器中打开包含 `mdpress.exe` 的文件夹，在地址栏输入 `powershell` 并按回车。在打开的窗口中运行以下命令，确认版本并生成一本示例书。

```powershell
.\mdpress.exe --version
.\mdpress.exe quickstart my-book --lang zh-CN
.\mdpress.exe build .\my-book --format html
```

### macOS 和 Linux

解压后，在包含 `mdpress` 的文件夹中打开终端。Mac 上可以先打开「终端」，输入 `cd` 和一个空格，把访达中的解压文件夹拖进终端窗口，再按回车。

```bash
./mdpress --version
./mdpress quickstart my-book --lang zh-CN
./mdpress build ./my-book --format html
```

#### macOS 首次打开提示

- 如果提示文件从互联网下载，确认来源是 [mdPress 官方发布页](https://github.com/yeasy/mdpress/releases/latest)后，可以点「打开」。
- 如果 macOS 提示无法验证开发者、无法检查是否含有恶意软件，或报告文件已损坏，先从官方发布页重新下载。仍有提示时，可联系项目维护者。已经使用 Homebrew 的用户也可以按下文安装命令行版。

这些提示的含义见 [Apple 安全打开 App 指南](https://support.apple.com/zh-cn/102445)。

### 打开成品

用浏览器打开 `my-book/my-book.html`。编辑 `my-book` 里的 Markdown 文件，再运行导出命令、刷新浏览器即可看到变化。导出 EPUB 时把 `--format html` 改成 `--format epub`。导出 PDF 时，先安装 [Chrome](https://www.google.com/chrome/) 或 Chromium，再使用 `--format pdf`。

## Homebrew（macOS）

```bash
# 桌面应用
brew install --formula yeasy/tap/mdpress
mdpress-desktop

# 命令行工具
brew install --cask yeasy/tap/mdpress-cli
mdpress-cli --version
```

桌面版需要 macOS 13 或更高版本和 Xcode 命令行工具。Homebrew 会下载并校验正式版本的源码，安装构建所需的 Go，然后在本机编译应用。运行 `mdpress-desktop` 打开窗口；运行 `open -R "$(brew --prefix yeasy/tap/mdpress)/mdPress.app"` 可在访达中找到应用。两个包可以同时安装。命令行版同时提供 `mdpress-cli` 和 `mdpress`，已有脚本可以继续使用原命令。

如果以前通过 Homebrew 安装过旧包名的命令行版，先运行 `brew update`，再运行 `brew upgrade --cask yeasy/tap/mdpress-cli`。

### 更新桌面版

随时可以从「mdPress → 检查更新…」查询新版本。应用打开时默认每天检查一次，发现新版会在应用内提示。你可以在「mdPress → 设置… → 通用」关闭「自动检查更新」。

从更新提示中复制 Homebrew 命令。保存书稿并退出 mdPress，然后在「终端」运行命令。

```sh
brew update && brew upgrade --formula yeasy/tap/mdpress
```

Homebrew 升级完成后，重新打开 mdPress。

## 在 Mac 上阅读书稿

**打开或新建书稿。** 选「打开…」（⌘O）可打开文件夹或单篇 Markdown。选「新建空白书稿…」（⌘N）可创建含一个空白章节的项目，选「从示例创建书稿…」可生成可编辑的示例副本。若要先看样稿，选「试用示例书」。普通文件夹先显示可搜索的文件树，Markdown、纯文本和 PDF 可在应用内阅读，其他文件可用默认应用打开。正文索引在后台生成。有有效目录的书按作者安排的顺序打开，可用工具栏上的「阅读」和「项目文件」在书稿目录与文件树之间切换。「文件 → 最近打开」可以切换项目。应用启动时会回到上次的文件或章节及阅读位置，可在「mdPress → 设置…」中调整。

也可以在访达中对 Markdown 文件选择「打开方式 → mdPress」，或将书稿文件夹拖到应用图标。用其他编辑器保存后，在 mdPress 选「文件 → 重新载入书稿」（⌘R）查看修改。

在「项目文件」中打开 Markdown 即可进入实时预览，也可在「阅读」视图的章节上方选择「在实时预览中打开」。点正文即可就地编辑，光标移开后恢复排版。按住 ⌘ 点击链接，或在光标位于链接上时按 ⌘回车，可打开目标。使用「源码」和「实时预览」（⌘E）切换同一份草稿的显示方式。阅读示例书时，先点「创建可编辑的副本」。点击文件树上方的「新建 Markdown 文件」可创建草稿。在章节标签之间切换时，各章保留草稿和光标位置。「保存」（⌘S）写回当前章节并更新索引。「文件 → 保存全部章节」可一次写回所有章节草稿。mdPress 会在本机保留恢复副本。磁盘上的文件有变动时，可以比较版本，或将草稿另存为新文件。

点击「快速打开」（⌘P），可按「全部」「文件」「章节」或「正文」搜索。用方向键选择结果，按 **回车**打开，按 **⌘回车**进入 Markdown 源码模式。拖动文件树与正文之间的分隔线可调整侧栏宽度。在 Markdown 编辑器中，⌘F 打开查找替换，⌘G 和 ⇧⌘G 跳到下一处或上一处。在编辑器中选中一段后，可选择「AI 润色选中文本」。先确认服务商和将发送的文字，再对照原文与润色建议。应用后可在编辑器里撤销。

每份 Markdown、纯文本和 PDF 各自记住阅读位置。点选 Markdown 或纯文本的正文搜索结果会跳到命中段落，选中 CSV 或 TSV 搜索结果，会显示表格原文并选中命中内容。需要电子表格视图或文件较大时，可点「用默认应用打开」。项目搜索可按 PDF 文件名筛选。打开 PDF 后，按 ⌘F 查找文内文本，用 ⌘G 和 ⇧⌘G 跳转匹配。GitBook 项目会使用 `.gitbook.yaml` 声明的内容目录、首页和目录文件。项目笔记支持 Obsidian 双链，例如 `[[文件夹/笔记#标题|显示名称]]`。

阅读时点按工具栏上的**书签图标**，或按 **⌘D**，即可收藏当前阅读位置。打开右侧书签栏，点按条目可跳回原文，通过条目菜单可以移除书签。书签保存在这台 Mac 上，也可以在示例书里试用本次会话的书签。选中正文后，可通过「编辑」菜单或「阅读笔记」侧栏高亮文字、写旁注。侧栏可跳回原文、修改旁注，并将笔记导出为 Markdown。阅读笔记保存在这台 Mac 上。

在工具栏选择「图谱」（⌥⌘G）。「概念知识」展示正文概念与出处，「文件链接」展示文稿之间的实际链接。mdPress 在本机生成图谱。悬停可高亮节点的直接连接，点击可查看链接和原文，也可切换至局部图谱。拖动画布空白处可平移，拖动节点可查看连线变化，滚动可缩放。点选原文条目可打开对应文件或小节。

选择「AI 关系」可先查看将发送给所选服务商与模型的原文，再确认分析。提取出的关系附有可跳转的原文引文。AI 结果保留在当前项目会话中，重新生成图谱时会清除。

从「文件 → 发布检查」可检查已保存项目的断链、缺失资源和目录问题。「整理项目」可把未收录的章节加入目录，确认前可以预览目录改动。从 Markdown 文件的右键菜单选择「移动或重命名」，查看受影响的链接与目录后执行。「整理项目」可撤销当前项目会话中的上一次移动。双链和生成的引用需要另行核对。

需要保存成品时，选「文件 → 导出…」（⇧⌘E）。在导出面板选整本书或当前文稿。面板会检查所选内容，提示链接和资源问题，整本书导出还会提示尚未收录的章节。可跳到原文修复，也可明确选择导出草稿。mdPress 按项目记住上一次成功导出的范围、格式和位置。若资源存放在文稿上一级目录，可先打开包含两者的文件夹，再从文件树选择文稿。单文件网页适合离线发送，PDF 适合打印，EPUB 适合电子阅读器，多页网站适合部署。导出多页网站时，先选放置网站文件夹的位置，完成后点「预览网站」打开其中的 `index.html`。同时导出多个格式时，可在确认前查看每份文件和网站首页的完整路径，点「更改位置」可另选目录。选择 PDF 后，面板会检查 Chrome 或 Chromium 是否可用。在「mdPress → 设置…」里可以选择界面语言、明暗外观、强调色、阅读缩放和默认导出格式。重新打开 mdPress 后，新的界面语言会生效。

在「设置 → AI」可选择 OpenAI、Anthropic、Google Gemini，或填写兼容 OpenAI 接口的自定义地址，并设置模型 ID。本机运行 Ollama 时可使用 `http://localhost:11434/v1`，并填入已安装的模型 ID。需要 API Key 时可将其保存到 macOS 钥匙串。「测试连接」只查询模型列表，不发送书稿正文。

## macOS 桌面预览版

桌面预览版需要 macOS 13 或更新版本。请从你信任的项目维护者取得试用包。

1. **打开应用。** 在访达中双击 ZIP 解压，找到 `mdPress.app` 并双击。如果解压后看到 `mdPress Preview` 文件夹，应用和离线说明「打开 mdPress.html」都在里面。
2. **按需确认首次打开。** 如果 macOS 拦截，请先核对试用包的来源和完整性，再到「系统设置 → 隐私与安全性」。如果出现「仍要打开」，点按后确认打开。[Apple 首次打开说明](https://support.apple.com/zh-cn/102445)
### 核对下载的文件

要核对 SHA-256，请在「终端」输入 `shasum -a 256` 加一个空格，把 ZIP 拖进窗口后按回车。将显示的值与维护者提供的值比较。如果校验不符，或 macOS 提示应用已损坏，请向维护者重新取得试用包。

### 下载隔离的终端备用方法

如果系统没有显示「仍要打开」，且已确认试用包可信、校验一致，并且拦截来自下载隔离，可以在「终端」输入 `xattr -dr com.apple.quarantine` 加一个空格。把访达里的 `mdPress.app` 拖进窗口，按回车，然后回到访达双击应用。这个操作只作用于你拖入的这一份应用。[Apple 对下载隔离的说明](https://developer.apple.com/forums/thread/813858)

## Docker

```bash
# 精简镜像（~15 MB）——不含 Chromium，请选择不依赖它的格式
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/book" \
  ghcr.io/yeasy/mdpress build --format site

# 完整镜像（~300 MB）——内置 Chromium，可生成 PDF
docker run --rm --user "$(id -u):$(id -g)" -v "$(pwd):/book" \
  ghcr.io/yeasy/mdpress:full build --format pdf
```

`build` 默认输出 PDF，而精简镜像生成不了 PDF。在精简镜像里请使用 `site`、`html` 或 `epub`，或改用 `:full` 标签。

两个镜像都以镜像内的 `mdpress` 用户运行，该 UID 在宿主机上并不存在。因此不加 `--user` 时，容器要么根本无法写入挂载目录，要么生成的文件属于一个无关的 UID。`--user "$(id -u):$(id -g)"` 可以让产物归你所有。macOS 与 Windows 上的 Docker Desktop 已代为处理该映射，可以省略 `--user`。

## 用 Go 安装或构建（开发者）

已安装 Go 1.26 或更新版本的用户可以从源码安装。

```bash
go install github.com/yeasy/mdpress@latest
mdpress --version
```

除非设置了 `GOBIN`，否则 `go install` 会将二进制文件放入 `$GOPATH/bin`。如果找不到 `mdpress`，请将该目录加入你的 `PATH`。

### 从本地源码构建

```bash
git clone https://github.com/yeasy/mdpress.git
cd mdpress
go build -o mdpress .
./mdpress --version
```

## 升级

如果你之前用二进制方式安装（如直接下载或某些包管理器），可以用内置命令自更新：

```bash
mdpress upgrade          # 检查并安装最新版本
mdpress upgrade --check  # 仅检查是否有新版本，不安装
```

归包管理器（Homebrew、`go install`、`.deb`/`.rpm`/`.apk` 包）或容器镜像所有的安装会交由其所有者
更新：`mdpress upgrade` 会打印应当执行的命令，例如 `brew upgrade --cask yeasy/tap/mdpress-cli`。

## 环境变量

- `GITHUB_TOKEN` —— 用于私有 GitHub 源以及规避 API 速率限制。
- `MDPRESS_CHROME_PATH` —— 指向特定的 Chrome 或 Chromium 可执行文件。
- `MDPRESS_CACHE_DIR` —— 移动缓存目录。
- `MDPRESS_DISABLE_CACHE` —— 禁用缓存（设置为 `1`、`true`、`yes` 或 `on`）。

## 验证安装

```bash
mdpress --help
mdpress doctor
```
