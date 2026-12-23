# 深色与护眼模式

多页站点、实时预览和单文件 HTML 默认跟随读者的系统外观，也可以手动选择浅色、护眼或深色。这项设置只影响网页阅读。PDF 保留打印配色，EPUB 的阅读外观由电子书阅读器控制。

## 切换外观

在多页站点或 `mdpress serve` 预览中，可以点击页首的**更多**（⋯），选择浅色、护眼、跟随系统或深色。手机屏幕较窄时，打开左上角的目录就能看到这四个按钮。单文件 HTML 的工具栏只有一个外观按钮，每点一次就切换到下一种模式。浏览器允许保存偏好时，刷新页面会保留选择。选中跟随系统后，切换系统外观，页面也会随之变化。

护眼模式用淡绿的底色和深色的字，比白底黑字更暗，反差也小一些，适合长时间阅读。它只是看着更柔和，并没有保护视力的功效：让屏幕亮度接近周围环境、定时休息，比换底色更有用。代码、表格和链接的颜色随之调整，文字与底色的对比度仍不低于 4.5:1。跟随系统时不会自动进入护眼模式，需要读者自己选择。

## 让自定义样式跟随读者的选择

两种网页格式启用深色模式时，mdPress 都会在 `<html>` 上设置 `data-theme="dark"`。先写浅色样式，再用 `html[data-theme="dark"]` 指定深色配色。即使操作系统使用浅色，读者在页面内选择深色后，这条规则也会生效。护眼模式对应 `html[data-theme="warm"]`，这个名字来自它以前的米黄底色。

在多页网站上，`--color-text`、`--color-code-bg`、`--color-border` 等主题颜色变量会自动换成深色或护眼的颜色。使用这些变量的规则不用再写另外两个版本。

例如，在 `style.custom_css` 指向的文件里加入下面两条规则，可以改变 Markdown 引用段落（以 `>` 开头）的边线颜色。[添加自定义样式表](custom-css.md)

```css
#main-content blockquote {
  border-inline-start: 4px solid #265f70;
}
html[data-theme="dark"] #main-content blockquote {
  border-inline-start-color: #91d5e5;
}
```

## 检查两种配色

1. 运行 `mdpress serve --open`，打开含有引用段落的一章。选择浅色，引用左侧应出现一条深青色边线。
2. 切换到深色，边线应变为浅蓝色。刷新页面，检查浏览器是否保留了选择。
3. 选择跟随系统，再切换系统外观，观察边线是否跟着变色。也可以在浏览器开发者工具中模拟 `prefers-color-scheme`。
4. 要检查单文件 HTML，先按 Ctrl+C 停止预览，再运行 `mdpress build --format html`。打开生成的文件，用工具栏中的外观按钮重复上述检查。

## 代码高亮配色

在 `book.yaml` 中设置 `style.code_theme` 可选择代码高亮配色。使用下面的配置，浅色模式采用 `github`，深色模式自动切换为 `github-dark`。

```yaml
style:
  code_theme: github
```

如果选择 `monokai`、`dracula`、`nord` 这类深色配色，浅色、护眼和深色模式都使用它的颜色和深色底。浅色配色在深色模式下搭配 `github-dark`。省略 `code_theme` 时使用书稿主题的默认值。[内置主题](builtin-themes.md)
