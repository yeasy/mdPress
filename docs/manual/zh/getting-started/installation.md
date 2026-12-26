# 安装

[Mac 版](#macos-桌面版) · [Windows、macOS 和 Linux 命令行版](#命令行版) · [Homebrew](#homebrewmacos)

## macOS 桌面版

mdPress 需要 macOS 13 及以上版本。把下面这行粘贴到「终端」，按回车。

```sh
curl -fsSL https://github.com/yeasy/mdPress/releases/latest/download/install.sh | sh
```

它会下载适合本机芯片的最新版，核对校验和，把 **mdPress** 装进「应用程序」并打开。更新时再运行一次即可。运行前请先退出 mdPress。

也可以手动安装：下载[磁盘映像](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-macOS.dmg)，打开后把 **mdPress** 拖进「应用程序」。它适用于两种芯片的 Mac。[最新发布页](https://github.com/yeasy/mdPress/releases/latest)另有体积小一半的 ZIP：Apple 芯片选 `mdPress-macOS-<版本>-arm64.zip`，Intel 芯片选 `mdPress-macOS-<版本>-x86_64.zip`。

原生 Mac 版使用临时签名，未经 Apple 公证。用上面的命令或 Homebrew 安装，打开时 macOS 不会提示。手动下载安装时，如果首次打开提示无法验证开发者，请先核对下载来源和完整性。确认可信后，在「系统设置 → 隐私与安全性」点「仍要打开」并确认。发布页提供签名的 SHA-256 校验文件和 [GitHub 构建来源证明](https://github.com/yeasy/mdPress/attestations)。[Apple 首次打开说明](https://support.apple.com/zh-cn/102445)

### 在 Mac 上阅读书稿

选「文件 → 从示例创建书稿…」，选好位置，点「创建」。改一句话，按 ⌘S 保存。选「文件 → 导出…」，范围选「整本书」，格式只勾选「单文件网页」，选择保存位置。用浏览器打开生成的 HTML 文件即可阅读。[Mac 版指南](../guide/desktop.md)

## 命令行版

**使用预编译的命令行版无需安装 Go。** 下载适合你电脑的版本、解压，然后在终端中运行即可。

在 Linux 上，一行命令就能安装或更新 `mdpress`，装在 `~/.local/bin`。

```sh
curl -fsSL https://github.com/yeasy/mdPress/releases/latest/download/install.sh | sh
```

下面是手动安装的步骤。

### 下载并生成第一本书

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

可单独安装桌面版或命令行版，也可以同时安装。[Homebrew 系统要求](https://docs.brew.sh/Installation#macos-requirements)

**原生 Mac 版**

```sh
brew install --cask yeasy/tap/mdpress-desktop
```

Homebrew 7 或更高版本会下载并校验适合本机芯片的桌面安装包。在访达的「应用程序」中打开 **mdPress**，也可以在终端运行 `mdpress-desktop`。如果之前从 ZIP 安装过，请先把那一份应用移出「应用程序」。

**命令行版**

```sh
brew install --cask yeasy/tap/mdpress-cli
mdpress-cli --version
```

命令行版提供 `mdpress-cli` 和 `mdpress` 两个命令，已有脚本可以继续使用原命令。

如果以前通过 Homebrew 安装过旧包名的命令行版，先运行 `brew update`，再运行 `brew upgrade --cask yeasy/tap/mdpress-cli`。

## 更新桌面版

随时可以从「mdPress → 检查更新…」查询新版本。应用打开时默认每天检查一次，发现新版会在应用内提示。你可以在「mdPress → 设置… → 通用」关闭「自动检查更新」。

如果是用 ZIP 安装的，同样点「更新并重启」。mdPress 会从 GitHub 下载适合本机芯片的新版，用发布页和 Homebrew tap 两处公布的 SHA-256 校验后替换正在运行的应用，再自动重新打开。整个过程不需要 Homebrew，macOS 也不会再要求你确认打开新版。如果 mdPress 无法替换自己，例如当前账户不能写入它所在的文件夹，或者是直接从「下载」文件夹打开的，提示里会改为「下载…」，点它打开发布页；退出 mdPress 后，用新版替换「应用程序」里的旧版即可。

如果是用 Homebrew 安装的，发现新版后点「更新并重启」。Homebrew 会在后台安装更新。安装完成后，mdPress 会检查未保存的内容，再自动打开新版。如果取消退出，可以稍后点「重启」。

也可以先退出 mdPress，再通过「终端」更新。

```sh
brew update && brew upgrade --cask yeasy/tap/mdpress-desktop
```

Homebrew 升级完成后，重新打开 mdPress。

如果旧版桌面应用由 `mdpress` Formula 安装，请先退出 mdPress，再运行下面的命令迁移一次。以前同时安装过桌面 Cask 的用户也可以使用这组命令。

```sh
brew update
brew unlink --formula mdpress
brew install --cask yeasy/tap/mdpress-desktop
```

确认新版能打开后，可用 `brew uninstall --formula mdpress` 移除旧桌面 Formula。通过 ZIP 安装的用户可以退出 mdPress，再把新版 ZIP 中的应用拖入「应用程序」进行替换。书稿和设置会保留。

## mdPress Desktop 预览版

这是面向 Windows、macOS 和 Linux 的跨平台实验版。Mac 用户日常写作推荐使用[原生 Mac 版](#macos-桌面版)。

1. 下载适合你电脑的安装包，链接始终指向最新版。
2. 按下表安装，然后打开 **mdPress Desktop**。
3. 点「试读一篇示例」，改一句话并保存。[打开第一篇笔记](../guide/cross-platform-desktop.md)

| 系统 | 下载 | 安装方法 |
| --- | --- | --- |
| Windows x64 | [`mdPress-Preview-Windows.exe`](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-Preview-Windows.exe) | 双击，为当前用户安装 |
| Debian、Ubuntu x64 | [`mdPress-Preview-Linux.deb`](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-Preview-Linux.deb) | 用系统的软件安装工具打开 |
| 其他 Linux x64 | [`mdPress-Preview-Linux.AppImage`](https://github.com/yeasy/mdPress/releases/latest/download/mdPress-Preview-Linux.AppImage) | 在文件属性的「权限」中允许执行，然后双击 |

校验值在发布页的 `checksums.txt` 里。Mac 的预览构建只在[构建列表](https://github.com/yeasy/mdPress/actions/workflows/desktop.yml?query=branch%3Amain+is%3Asuccess)中提供，需要登录 GitHub。

预览版的 Windows 安装包尚未签名。如果 Windows 提示已保护你的电脑，核对来源后点「更多信息 → 仍要运行」。Mac 版使用临时签名，未经 Apple 公证。系统可能提醒或阻止运行。请核对下载来源和校验值，遵守设备的安全策略。Linux 运行 AppImage 时如提示缺少 FUSE，在 Debian 或 Ubuntu 上可以直接改用上面的 DEB 包。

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

已安装 Go 1.26.7 或更新版本的用户可以从源码安装。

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
