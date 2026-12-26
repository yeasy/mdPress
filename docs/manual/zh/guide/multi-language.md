# 多语言书籍

多语言项目就是一个包含 `LANGS.md` 以及每种语言一个子目录的目录。**每个语言目录都是一个普通的、自包含的 mdPress 项目。** mdPress 会逐个构建它们，并在旁边写一个简单的着陆页。

不存在 `multiLanguage`、`languages`、`defaultLanguage`、`languageSwitcher` 之类的配置项。`LANGS.md` 就是全部机制：每种语言发布在哪里、站点根打开哪种语言，也都写在它里面。

## 目录布局

```
book/
├── LANGS.md          <- 让这个目录成为多语言项目的唯一标志
├── en/
│   ├── book.yaml
│   ├── README.md
│   └── guide.md
└── zh/
    ├── book.yaml
    ├── README.md
    └── guide.md
```

根目录的 `book.yaml` 是可选的。如果放了一个，它不需要有自己的章节 —— 旁边存在 `LANGS.md` 时章节要求会被豁免。如果没有 `LANGS.md`，同样这份没有章节的配置就只是一个普通的、坏掉的项目：

```
Error: failed to load config: config validation failed: at least one chapter is required (add chapters in book.yaml or create SUMMARY.md)
```

## LANGS.md

```markdown
# Languages

- [English](en/)
- [中文](zh/)
```

解析规则（与实现完全一致）：

- 任何包含 Markdown 链接 `[名称](目录)` 的行都会成为一种语言。以 `#` 开头的行和空行会被跳过，所以那个标题只是装饰。
- 链接文本是语言切换器中显示的名称。
- **链接目标必须是语言目录。** 结尾的斜杠可有可无。绝对路径和 `..` 会被拒绝。
- 条目可以指向目录（`[English](en/)`），也可以指向目录里的文件（`[English](en/README.md)`）；指向文件时会解析到它所在的目录。
- 列表符号无所谓，`-` 和 `*` 都可以。
- `LANGS.md` 只说明书有哪些语言、源文件在哪里。每种语言发布到哪里、站点根打开哪种语言，由发布这本书的一方设置（见[每种语言一个文件夹](#每种语言一个文件夹)）。

### 给已有的书增加一种语言

已经发布的书不用搬进子目录。用 `.` 表示 `LANGS.md` 所在的目录，把新语言放进自己的文件夹：

```markdown
- [中文](.)
- [English](en/)
```

```
book/
├── LANGS.md
├── SUMMARY.md        <- 中文版，留在原处
├── 01_intro/
└── en/
    ├── SUMMARY.md    <- 英文版，文件名与中文版相同
    └── 01_intro/
```

中文版的网址全部不变，英文版在 `/en/` 下。这时站点根就是中文版首页，不会按浏览器语言跳转。两种语言都要设好 `book.language`。

### 每种语言一个文件夹

源文件可以留在原处，同时让每种语言都发布在自己的文件夹里。`LANGS.md` 不用改。在它旁边的 `book.yaml` 里，或在托管这本书的站点的覆盖配置里（`mdpress build --overlay`），写明 `LANGS.md` 旁边那种语言发布到哪里、站点根打开哪种语言：

```yaml
output:
  language_paths:
    .: zh/                  # 按 LANGS.md 写的目录；"." 是它旁边的那本书
  default_language: zh-CN   # 站点根打开的语言
```

```
_book/
├── index.html        <- 打开中文版
├── zh/               <- 中文版，源文件在 LANGS.md 旁边
└── en/
```

这样所有语言的网址形式一致，以后增加语言或更换默认语言，都不会改动其他网址。`language_paths` 写的是输出里的文件夹，与源文件目录无关，所以任何语言都能用：`cn: zh/` 把 `cn/` 目录发布到 `/zh/`，`/` 表示发布在根上。没写到的语言发布在它自己的目录里。`default_language` 写语言标签，例如 `zh-CN`；只有一种语言是中文时也可以只写 `zh`。它要求每种语言都在自己的文件夹里。没有设置 `book.language` 时，语言发布所在的文件夹名也用来判断语言。

同一本书因此可以在不同地方按不同方式发布：托管站点给每种语言一个文件夹，仓库自己的站点和 PDF 仍保持原来的布局。

把已经发布的语言移进文件夹会改变它的网址。重新构建到同一个输出目录时，旧页面会原样留下，所以请构建到空目录，并让 Web 服务器把旧网址永久重定向（301）到新文件夹。

## 每种语言的配置

每个语言目录都按与独立项目相同的规则被发现：先 `book.yaml`，再 `book.json`，再 `SUMMARY.md`，最后是对目录下 `.md` 文件的零配置发现。

语言目录的 `book.yaml` 使用 mdPress 的正常 schema——是 `book:` 块，而不是顶层的 `title:`/`language:`：

`en/book.yaml`：

```yaml
book:
  title: "My Docs"
  author: "Your Name"
  description: "Complete guide to my project"
  language: "en-US"

chapters:
  - title: "Intro"
    file: "README.md"
  - title: "Guide"
    file: "guide.md"
```

`zh/book.yaml`：

```yaml
book:
  title: "我的文档"
  author: "你的名字"
  description: "我的项目的完整指南"
  language: "zh-CN"

chapters:
  - title: "简介"
    file: "README.md"
  - title: "指南"
    file: "guide.md"
```

把 `title:` 写在顶层而不是 `book:` 下面，会得到 unknown key 警告，并且书名变成 "Untitled Book"。

`book.language` 接受完整的 locale 标签，例如 `en-US` 或 `zh-CN`，它决定界面文案与封面。省略时 mdPress 会按目录名猜测（`en/` → 英文，`zh/` → 中文）。

其余配置——`style:`、`output:`、`plugins:`——都是按语言独立的。两种语言可以用不同主题。

## 构建

```bash
cd book
mdpress build --format site
```

mdPress 会逐个构建每种语言，产物汇入**同一棵输出树**：

```
book/
└── _book/                   <- 整个可部署站点
    ├── index.html           <- 语言切换页（站点根）
    ├── en/
    │   └── index.html
    └── zh/
        └── index.html
```

用 `--output` 可以构建到别处。它指定的是整棵树的根，所以 `./dist` 和 `./dist/` 等价：

```bash
mdpress build --format site --output ./dist
# -> dist/index.html、dist/en/index.html、dist/zh/index.html
```

看起来像文件的路径会解析成它本该所在的目录——`--output ./dist/book.html` 会构建到 `dist/book/`——因为多语言构建产出的是一棵树，不是单个文件。

文件类格式与各语言站点并列——`mdpress build --format pdf` 会生成 `_book/en/<name>.pdf`。在某个语言的 `book.yaml` 里设置 `output.filename` 可以控制这个名字：

```yaml
output:
  filename: "en-docs"     # -> _book/en/en-docs.pdf
```

### 切换语言

读者每次只看到一种语言。双语书的每个站点页面，工具栏里有一个安静的切换按钮，例如 `EN` 或 `中`。在手机上，以及有三种或更多语言时，各语言列在**更多**（⋯）菜单里。不运行脚本时，工具栏里直接列出各语言。

切换会打开另一种语言的**同一页**；两页标题结构相同时，还会停在正在读的那一节。页面按文件名对应：`en/guide/setup.md` 和 `zh/guide/setup.md` 就是同一页的两种语言，不用配置。没有译文的页面会转到所在章的首页（`guide/README.md`），再没有才转到另一种语言的首页。

各语言都在自己的目录里时，打开站点根地址会先按上次的选择，再按浏览器语言，最后用 `LANGS.md` 中的第一种语言。设置了 `output.default_language` 时，除非读者以前选过别的语言，站点根总是打开这种语言：不看浏览器语言，不运行脚本的读者和搜索引擎也会被带到这里。搜索引擎会被告知，其他语言的读者看默认语言（`hreflang="x-default"`）。直接打开某一页的链接不会跳转。想查看包括 PDF 和 ePub 在内的全部成品，在根地址末尾加上 `#languages`。

### 搜索引擎

在每种语言的 `book.yaml` 里，把 `output.site_url` 设为该语言的地址：

```yaml
output:
  site_url: "https://docs.example.com/zh/"
```

互为译文的页面会用 `hreflang` 链接标明对应关系，搜索引擎据此向读者提供合适的语言。

托管图书的网站可以在书稿之外一次设好所有语言的地址。见[托管图书](output-formats.md#托管图书)。

### 共用图片

各语言可以共用放在 `LANGS.md` 旁边的图片。例如图片在 `images/court.png`，`en/guide.md` 里写 `![](../images/court.png)`。单独构建或预览一种语言时同样有效。

目录名取自 `LANGS.md` 而不是书名，所以标题里的空格或中文永远不会进入 URL 路径。

`LANGS.md` 旁边可以有一个根 `book.yaml`，它不需要 `chapters`，因为每个语言目录都有自己的。但它**不是**放共享元数据的地方：每个语言只根据自己目录下的配置构建，因此在根目录设置的标题、作者或主题不会被任何一本书继承。根配置仍然会被加载和校验，所以那里的非法取值（例如未知主题）会让整个构建失败。

### 构建单一语言

没有 `--lang` 参数，但语言目录本身就是一个完整项目，直接指向它即可：

```bash
mdpress build ./en --format site --output ./dist/en
```

需要各语言分开部署时用这种方式。想要一棵覆盖所有语言的可部署树，用上面的整项目构建。

### 预览

在 `LANGS.md` 所在目录运行 `mdpress serve`，可以预览全部语言。在浏览器里直接编辑时，每次编辑一种语言，请指向该语言的目录：

```bash
mdpress serve ./en --edit
```

## 跨语言链接

跨语言链接就是普通相对链接，mdPress **不会**改写它们；从 `en/guide.md` 指向 `../zh/guide.md` 的链接落在英文书的构建图之外，`mdpress doctor` 会报告：

```
⚠ Detected 1 Markdown link(s) outside the build graph
    - ../zh/guide.md (from guide.md)
```

要让链接在部署后的站点里可用，请直接写部署后的 URL：

```markdown
[English version](/en/guide.html)
```

## 部署

输出树就是一棵普通的静态站点，可以直接上传：

```
https://docs.example.com/          <- 语言切换页
https://docs.example.com/en/
https://docs.example.com/zh/
```

根路径上是真正的 `index.html`，Web 服务器无需额外配置即可提供。能做重定向的服务器也可以自己把根路径转到默认语言。它会直接打开适合读者的语言；没有构建站点时打开该语言的单文件 HTML。每个 `<lang>/` 目录也是自包含的，可以单独部署到各自的域名或存储桶。

## 排查

| 现象 | 原因 |
| --- | --- |
| 根目录报 `at least one chapter is required` | 根目录有 `book.yaml` 但旁边没有 `LANGS.md`。有 `LANGS.md` 时，没有章节的根 `book.yaml` 是允许的。 |
| `no language definitions found in LANGS.md` | `LANGS.md` 里没有任何一行包含 Markdown 链接。 |
| 书名显示为 "Untitled Book" | 语言目录的 `book.yaml` 用了顶层 `title:` 而不是 `book: { title: … }`。在*根* `book.yaml` 里设置标题没有用，它不会被继承。 |
| 站点界面语言不对 | 在该语言的 `book.yaml` 里设置 `book.language`（`en-US`、`zh-CN` 等）。 |
| 产物落在了意料之外的位置 | `--output` 指定的是整棵树的根。`./dist` 和 `./dist/` 都构建到 `dist/`；像文件的路径会解析成它所在的目录，`./dist/book.html` 构建到 `dist/book/`。 |
