# 自定义 CSS

想让文档采用自己的配色或调整正文排版，可以给书稿添加一份样式表。下面先给章节中的链接和二级标题配上同一种颜色，多页站点和单文件 HTML 都会生效。

## 添加样式表

在书稿目录中创建 `styles/custom.css`。打开 `book.yaml`，在已有的 `style` 下填写样式表路径。相对路径从 `book.yaml` 所在目录算起。

```yaml
style:
  theme: technical
  custom_css: styles/custom.css
```

把下面的规则写入 `styles/custom.css`。

```css
:root {
  --color-link: #075e54;
}

html[data-theme="dark"] {
  --color-link: #83e1cd;
}

#main-content h2 {
  border-inline-start: 4px solid var(--color-link);
  padding-inline-start: 0.6em;
}

#main-content p a {
  color: var(--color-link);
  text-decoration: underline;
}
```

打开含有二级标题和正文链接的章节。标题左侧应出现绿色竖线，段落中的链接也会变成绿色，并带有下划线。切到深色模式，两处都会换成较浅的绿色。这里用 `var(--color-link)` 读取配色。也可以自己给颜色变量取名，然后在需要的规则里引用它。

运行 `mdpress serve --open` 可预览站点。要对照两种网页格式，先按 Ctrl+C 停止预览，再运行 `mdpress build --format site,html`。从 `_book/index.html` 进入章节，再打开构建结果中列出的单文件 HTML。

## 调整正文、表格和代码块

两种网页格式的阅读区域都在 `#main-content` 内。按需将以下规则加到同一份样式表中。它们分别设置段落的字体、字号和行距，给代码块加圆角，调整表格单元格的内边距，并加粗 Markdown 提示框（`> [!NOTE]`）左侧的边线。

```css
#main-content p {
  font-family: Georgia, serif;
  font-size: 1.125em;
  line-height: 1.7;
}

#main-content pre {
  border-radius: 8px;
}

#main-content table :is(th, td) {
  padding: 0.6em 0.9em;
}

#main-content .alert-note {
  border-inline-start-width: 6px;
}
```

窄屏可以使用不同的字号。下面的规则在浏览器窗口不超过 600 像素宽时，将段落字号从 `1.125em` 调整为 `1em`。字号用 `em`，读者[调整字号](../guide/output-formats.md#字号)时段落才会跟着变。

```css
@media (max-width: 600px) {
  #main-content p {
    font-size: 1em;
  }
}
```

要修改代码高亮配色，在 `book.yaml` 中设置 `style.code_theme`。内置主题使用 Chroma 为代码着色。[深色模式与代码配色](dark-mode.md)

## 调整中文换行和行宽

中文网页默认在词与词之间换行，段落两端对齐，多页网站的正文每行最多 44 个字。要改成左对齐、恢复逐字换行，或让宽屏上的行更长，加入对应的规则：

```css
/* 左对齐，字间距不变 */
#main-content .phrase-wrapped {
  text-align: start;
}

/* 同时左对齐并逐字换行 */
#main-content .phrase-wrapped {
  text-align: start;
  word-break: normal;
}

/* 加长每行 */
html:lang(zh) {
  --prose-measure: 60ric;
}
```

最后一条规则只对多页网站有效，实际行宽还受正文栏宽度限制。

## 调整站点导航

多页站点用 `aria-current="page"` 标记侧栏中的当前章节。下面的规则将当前章节加粗，并略微拉开页内目录标题的字间距。

```css
.sidebar .sidebar-nav .nav-chapter[aria-current="page"] {
  font-weight: 700;
}

.page-toc .page-toc-header {
  letter-spacing: 0.08em;
}
```

要调整章节正文中的其他元素，可在浏览器开发者工具中检查多页站点的 `.content` 或单文件 HTML 的 `.chapter-content`。选中元素后，在「计算样式」（Computed）中查看最终生效的属性。如果找不到自定义样式表，运行 `mdpress validate` 可检查 `book.yaml` 中的路径。
