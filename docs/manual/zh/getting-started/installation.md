# 安装

**使用 mdPress 无需安装 Go。** 下载适合你电脑的版本、解压，然后在终端中运行即可。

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
brew tap yeasy/tap
brew install --cask mdpress
mdpress --version
```

当前 mdPress cask 安装的是命令行版。它的安装步骤会处理下载文件的隔离标记，使用者无需自行签名。公开分发的桌面应用仍由发布者完成 Developer ID 签名和 Apple 公证。[查看 cask 配置](https://github.com/yeasy/homebrew-tap/blob/master/Casks/mdpress.rb)

## macOS 桌面预览版

桌面预览版需要 macOS 13 或更新版本。请从你信任的项目维护者取得试用包。

1. **打开应用。** 在访达中双击 ZIP 解压，找到 `mdPress.app` 并双击。如果解压后看到 `mdPress Preview` 文件夹，应用和离线说明「打开 mdPress.html」都在里面。
2. **按需确认首次打开。** 如果 macOS 拦截，请先核对试用包的来源和完整性，再到「系统设置 → 隐私与安全性」。如果出现「仍要打开」，点按后确认打开。[Apple 首次打开说明](https://support.apple.com/zh-cn/102445)
3. **打开或新建书稿。** 选「打开…」（⌘O）可打开文件夹或单篇 Markdown。选「创建书稿…」会将示例保存到你命名的新文件夹，并用默认 Markdown 应用打开第一章供你编辑。如果无法打开，mdPress 会在访达中选中该文件。若要先看样稿，选「试用示例书」。普通文件夹先显示可搜索的文件树，Markdown、纯文本和 PDF 可在应用内阅读，其他文件可用默认应用打开。正文索引在后台生成。有有效目录的书按作者安排的顺序打开，可通过「项目文件」查看同一文件夹，再选「按目录阅读」返回目录。「文件 → 最近打开」可以切换项目。应用启动时会回到上次的文件或章节及阅读位置，可在「mdPress → 设置…」中调整。

每份 Markdown、纯文本和 PDF 各自记住阅读位置。点选 Markdown 或纯文本的正文搜索结果会跳到命中段落，CSV 和 TSV 也支持正文搜索，选择结果后可查看命中片段，并用默认应用打开表格。PDF 可按文件名搜索。GitBook 项目会使用 `.gitbook.yaml` 声明的内容目录、首页和目录文件。项目笔记支持 Obsidian 双链，例如 `[[文件夹/笔记#标题|显示名称]]`。

阅读时点按工具栏上的**书签图标**，或按 **⌘D**，即可收藏当前阅读位置。打开右侧书签栏，点按条目可跳回原文，通过条目菜单可以移除书签。书签保存在这台 Mac 上，也可以在示例书里试用本次会话的书签。

从「显示 → 知识图谱…」可以查看书中的概念及它们在原文中共同出现的地方。打开书稿后，应用会在本机后台生成图谱。点选原文条目可打开对应章节或小节，点返回箭头可回到刚才的阅读位置。

需要保存成品时，选「文件 → 导出…」（⇧⌘E）。在项目文件视图中选择 Markdown 后，点「导出当前文稿…」只导出该篇和它引用的资源。若资源存放在文稿上一级目录，可先打开包含两者的文件夹，再从文件树选择文稿。单文件网页适合离线发送，PDF 适合打印，EPUB 适合电子阅读器，多页网站适合部署。导出多页网站时，先选放置网站文件夹的位置，完成后点「预览网站」打开其中的 `index.html`。导出 PDF 需要 Chrome 或 Chromium。在「mdPress → 设置…」里可以选择界面语言、明暗外观、强调色、阅读缩放和默认导出格式。重新打开 mdPress 后，新的界面语言会生效。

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
更新：`mdpress upgrade` 会打印应当执行的命令，例如 `brew upgrade --cask mdpress`。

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
