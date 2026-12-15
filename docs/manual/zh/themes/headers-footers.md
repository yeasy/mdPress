# 页眉和页脚

使用 Chromium 生成 PDF 时，mdPress 会自动添加页眉和页脚。可在 `book.yaml` 中自定义两者的内容。

## 默认行为

正文页眉左侧显示书名，右侧显示顶层章名。各节沿用所属章的章名。过长的标题仅在页眉中用省略号截短。

页脚居中显示页码。目录页有页码，默认不显示页眉。封面不显示页眉和页脚。

## 基本配置

用 `style.header` 和 `style.footer` 分别替换默认页眉和页脚。两者均支持 `left`、`center` 和 `right` 三个可选字段。下例保留左侧书名，将右侧章名换成作者名。

```yaml
style:
  header:
    left: "{title}"
    right: "{author}"

  footer:
    center: "{page} / {pages}"
```

自定义页眉不支持当前章名占位符。若想保留章名，只需配置 `style.footer`，省略整个 `style.header`。

## 关闭页眉和页脚

`output.header` 和 `output.footer` 布尔值是总开关：

```yaml
output:
  header: false   # 永不渲染页眉
  footer: false   # 永不渲染页脚（也会关闭默认页码）
```

两者默认均为 `true`。

## 封面页

封面计为第 1 页，但不显示页码。如果目录紧随封面，目录首页的页码为 2。若希望从目录开始编号，请设置 `output.cover: false`。

## 支持的占位符

| 占位符 | 替换为 |
| --- | --- |
| `{page}` | 当前页码 |
| `{pages}` | 总页数 |
| `{title}` | `book.yaml` 中的书名 |
| `{author}` | 来自 `book.author` 的作者 |

旧版本脚手架配置使用的 Go 模板风格占位符也仍然接受：`{{.PageNum}}`（= `{page}`）、`{{.TotalPages}}`（= `{pages}`）、`{{.Book.Title}}`（= `{title}`）、`{{.Book.Author}}`（= `{author}`）。`{{.Chapter.Title}}` 出于兼容会被接受，但会展开为空 —— Chrome 打印模板没有逐章上下文。

其余内容一律作为字面文本处理（并进行 HTML 转义以保证安全），因此可以自由地把占位符和固定文本组合：

```yaml
style:
  footer:
    left: "© 2026 Acme Corporation"
    center: "第 {page} 页，共 {pages} 页"
    right: "{title}"
```

## 示例

### 第 X 页，共 Y 页

```yaml
style:
  footer:
    center: "第 {page} 页，共 {pages} 页"
```

### 页眉书名、页脚页码

```yaml
style:
  header:
    left: "{title}"
  footer:
    center: "{page}"
```

### 草稿标记

```yaml
style:
  footer:
    center: "草稿 — {title} — {page}"
```

如果想要横跨页面的对角线草稿水印，请改用 `output.watermark`。

## 样式说明

自定义页眉和页脚采用系统字体，字号较小，颜色为灰色。可通过 `output.margin_top` 和 `output.margin_bottom` 增大上下页边距。

## 故障排查

### 占位符在 PDF 中按字面显示

1. 检查拼写 —— 支持的占位符只有 `{page}`、`{pages}`、`{title}` 和 `{author}`（区分大小写）。
2. 确认你在生成 PDF 输出；页眉页脚不适用于其他格式。

### 没有出现页眉

请查看正文页。默认页眉要求上边距至少为 12 毫米，左右页边距之间的正文宽度至少为 60 毫米。要恢复默认页眉，请确认已启用 `output.header`，并移除 `style.header` 设置。

### 页眉/页脚与正文重叠

增大 PDF 页边距：

```yaml
output:
  margin_top: "20mm"
  margin_bottom: "20mm"
```

## 完整示例

```yaml
book:
  title: "mdPress Documentation"
  author: "mdPress Team"

chapters:
  - title: 前言
    file: chapters/01-introduction.md
  - title: 安装
    file: chapters/02-installation.md

style:
  theme: technical
  header:
    left: "{title}"
    right: "{author}"
  footer:
    center: "第 {page} 页，共 {pages} 页"

output:
  header: true
  footer: true
  margin_top: "18mm"
  margin_bottom: "18mm"
```

参见[自定义 CSS](./custom-css.md)和[内置主题](./builtin-themes.md)了解更多样式选项，以及[模板占位符参考](../reference/template-variables.md)查看完整占位符列表。
