# 从 GitBook 或 HonKit 迁移

在包含 `book.json`、Git Sync 配置文件 `.gitbook.yaml` 或独立目录文件 `SUMMARY.md` 的项目目录中操作。先用一个新目录存放预览，运行 `mdpress serve --open --output ../mdpress-preview` 查看原书，结束后在终端按 Ctrl+C。如果章节顺序和正文显示都符合预期，便可直接用现有书稿发布。需要生成 mdPress 配置或转换 GitBook 模板标签时，再执行迁移。

## 预览并执行迁移

```sh
mdpress migrate --dry-run
```

迁移报告会直接打印到终端。报告按需列出预计新建（`Created`）、修改（`Modified`）和跳过（`Skipped`）的文件，以及说明（`Notes`）和警告（`Warnings`）。这一步只预览变动。要留一份报告，可以自行指定保存位置，例如运行 `mdpress migrate --dry-run > ../migration-preview.txt`。

先提交手头的改动，或给项目另存一份完整副本。核对预览结果后，运行以下命令执行迁移。

```sh
mdpress migrate
```

如果有 `book.json`，mdPress 会在同一目录生成 `book.yaml`，并保留原来的 JSON 文件。已有 `book.yaml` 时，默认跳过配置文件，正文仍可能被改写。只有在确实要替换 YAML 配置并已另存副本时，才使用 `--force`。每次改写 Markdown 文件之前，mdPress 都会把当时的原文存为同目录下的 `<文件名>.bak`，例如 `setup.md.bak`。已有的备份不会被覆盖，后面的依次存为 `setup.md.bak.1`、`setup.md.bak.2`。这一备份只对应那篇文稿。

## 哪些内容需要核对

| 原有内容 | 处理方式 |
| --- | --- |
| `SUMMARY.md` 和图片 | mdPress 直接读取原有章节目录。图片留在原处，正文中的图片路径保持原样。 |
| `book.json` 中的书籍信息 | 书名、作者、简介、语言和版本会写入 `book.yaml`。如果 `root` 或 `structure.summary` 改变了章节目录的位置，迁移时会据此写入各章路径。术语表和语言列表若已更名或移动，请留意报告中的提示。 |
| GitBook 变量 | 比如 `book.json` 里定义了 `"variables": {"product": "Orchid"}`，迁移后 `book.yaml` 的 `variables` 下便会有 `book.product` 这个键。正文中的 `{{ book.product }}` 仍能替换为 `Orchid`。如果还用了模板引入、循环等 Nunjucks 语法，需要逐项处理。 |
| 插件、样式和链接设置 | 原来依赖 GitBook 插件或主题的功能需要逐项检查。可以先试生成网站的内置搜索，再查看章节中的代码高亮，按需移植自定义样式。[Markdown 扩展](markdown-extensions.md) · [自定义 CSS](../themes/custom-css.md) |

## 模板标签如何转换

这段 GitBook 原文用警告框提醒读者保存修改。

```markdown
{% hint style="warning" %}
关闭窗口前请先保存修改。
{% endhint %}
```

迁移后是 Markdown 警告块。

```markdown
> [!WARNING]
> 关闭窗口前请先保存修改。
```

其他几种样式中，`info` 转成 NOTE，`success` 转成 TIP，`danger` 转成 CAUTION。未识别的样式也会转成 NOTE。

下面的 GitBook 标签给一段 JavaScript 代码注明了文件名。

````markdown
{% code title="example.js" %}
```javascript
console.log("Hello")
```
{% endcode %}
````

mdPress 去掉外层标签和文件名，保留里面已有的 Markdown 代码围栏，所以迁移后仍能按 JavaScript 高亮。如果标签中只有纯代码，生成的围栏没有语言标记，可以手动补上。

下面是一段放在 macOS 选项卡中的操作说明。

```markdown
{% tabs %}
{% tab title="macOS" %}
打开终端。
{% endtab %}
{% endtabs %}
```

迁移后，选项卡标题变成四级标题，操作说明接在标题下面。

```markdown
#### macOS
打开终端。
```

## 检查迁移结果

在 Git 仓库中，用 `git status --short` 查看新生成的配置文件和备份。打开 `book.yaml` 核对书名、变量和章节目录，再用 `git diff` 查看已纳入版本管理的文稿改了哪些行。如果没有使用 Git，可以将改写后的章节与同目录的 `.bak` 文件逐一比较。

```sh
mdpress validate
mdpress build --format html --output ../handbook.html
```

打开生成的 HTML，找一处刚转换的提示框或代码块，试一个跨章链接，再看一张图片。如果最终还要发布网站或印刷版，也请用对应格式检查成品。[输出格式](output-formats.md)
