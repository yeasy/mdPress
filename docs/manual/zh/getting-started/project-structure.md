# 项目结构

一篇 Markdown 就能单独发布。写到好几章时，把章节、图片和用到的文件放进同一个书稿文件夹。如果书稿只占仓库的一部分，把这个文件夹传给 mdPress 即可。

## 从一个文件夹开始

```text
handbook/
├── README.md
├── chapters/
│   ├── setup.md
│   └── first-day.md
└── images/
    └── workstation.png
```

在 `handbook/` 的上一级目录运行 `mdpress serve handbook`，然后打开终端显示的网址。没有配置文件和章节目录时，mdPress 会自动查找 Markdown。如果书稿顶层有 `README.md`，它会排在第一章。

如果只想把其中一章发给同事，可以运行 `mdpress build handbook/chapters/setup.md --format html`。终端会显示生成文件的位置。

## 安排章节顺序

在顶层 README 旁边新建 `SUMMARY.md`，写下读者看到的章节标题和顺序。上面的书稿可以这样编排：

```markdown
# 目录

- [欢迎加入](README.md)
- [准备工作环境](chapters/setup.md)
- [入职第一天](chapters/first-day.md)
```

将条目缩进一层，便可把它编为上一章的小节。文件路径从目录文件所在的文件夹算起。如果项目已经在 `book.yaml` 的 `chapters` 中列出了章节，直接修改那份列表即可。设置书名、作者和主题见[配置说明](configuration.md)。

## 引用章节和图片

正文中的相对路径从当前 Markdown 文件算起。例如，在 `chapters/setup.md` 里，下一章和它同级，图片目录则在上一级：

```markdown
![配置完成的工作台](../images/workstation.png)

接下来请阅读[入职第一天](first-day.md)。
```

要链接到某一节，可以在章节路径后加上标题的锚点。发布前，在书稿目录运行 `mdpress validate --strict`，可以查出缺失的章节、图片或失效的章节链接。

## 按需添加文件

| 文件或目录 | 什么时候需要 |
| --- | --- |
| `book.yaml` | 要设置书名、作者、主题，或明确列出章节时使用。见[配置说明](configuration.md)。 |
| `GLOSSARY.md` | 给书中的术语加释义。每个术语用二级标题，下面写一段解释。见 [Markdown 扩展](../guide/markdown-extensions.md)。 |
| `LANGS.md` | 同时发布几种语言的版本。把各版书稿分别放进 `en/`、`zh/` 等文件夹。见[多语言图书](../guide/multi-language.md)。 |
| `static/` | 随网站发布额外文件。例如用 `static/CNAME` 设置自定义域名，用 `static/downloads/form.pdf` 提供表单下载。发布后的对应路径是 `CNAME` 和 `downloads/form.pdf`。 |

请把书稿和资源文件保存在项目中。默认生成的网站位于 `_book/`，下次构建站点时会替换这个目录。
