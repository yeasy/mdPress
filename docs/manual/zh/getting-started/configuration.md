# 配置

要指定书名、作者、章节顺序或主题，可以在书稿顶层放一个 `book.yaml`。如果只是预览一个文件夹里的 Markdown，可以直接打开预览。

## 配置团队手册

以[项目结构](project-structure.md)中的团队手册为例，把下面的内容保存为 `handbook/book.yaml`，与 `README.md` 放在一起。请确认列表里的三个章节文件都存在。

```yaml
book:
  title: 团队手册
  author: 文档小组
  language: zh-CN

chapters:
  - title: 欢迎加入
    file: README.md
  - title: 准备工作环境
    file: chapters/setup.md
  - title: 入职第一天
    file: chapters/first-day.md
```

## 可配置的内容

- `book` —— 元数据、封面设置，以及站点品牌（`favicon`、`logo`、`copyright`）。
- `chapters` —— 阅读顺序，支持嵌套的 `sections`，另有 `section` 用于标注侧边栏分组。
- `style` —— 主题、字体、页面尺寸、页边距，以及页眉/页脚模板。
- `output` —— 生成的格式、PDF 设置，以及站点选项（`site_url`、`edit_base`、`footer_html`、`show_theme_badge`）。
- `markdown` —— 解析行为（`allow_html`）。
- `variables` —— 你自己的 `{{ key }}` 模板取值。
- `plugins` —— 外部可执行文件。

运行 `mdpress config show` 可以看到解析后的结果 —— 应用了全部默认值，还包括加载了哪个配置
文件以及主题来自哪里。全部键的说明见[配置参考](../reference/configuration.md)。

## 使用已有的项目

mdPress 优先读取项目根目录的 `book.yaml`，随后依次检查 GitBook 配置（`book.json` 或 `.gitbook.yaml`）、根目录的 `SUMMARY.md` 和 MkDocs 配置（`mkdocs.yml` 或 `mkdocs.yaml`）。没有目录配置时，自动查找 Markdown 文件。

迁移 MkDocs 项目时，在配置文件所在目录运行构建。mdPress 读取 `docs_dir`（默认 `docs/`）下由 `nav` 列出的本地 Markdown 页面，保留顺序和标题。多层分组会显示完整路径，例如 `指南 / API`。成品也会使用 `site_author`、`site_description` 和 `copyright` 中的作者、简介和版权信息。未列入导航的页面不收入书中。如果导航依赖外部网址或插件，可在配置文件旁创建 `SUMMARY.md`，按顺序列出要发布的页面。

Obsidian 双链（如 `[[主题/安装#环境|查看要求]]`）可跳转到网站、HTML 和 EPUB 中的相应章节。普通图片嵌入（如 `![[图片/示例.png]]`）支持从项目根目录开始的路径，单独写文件名也可引用笔记旁边的图片。用 `![[图片/示例.png|240]]` 可将图片宽度设为 240 像素，也可用 `![[图片/示例.png|320x180]]` 同时设置宽和高。引用其他笔记或 PDF 时可使用标准 Markdown 链接。

## 章节来源

- 如果存在 `chapters`，mdPress 使用其中列出的文件。
- 如果 `chapters` 为空或省略，则改为解析 `SUMMARY.md`。
- 路径相对于 `book.yaml`。

## 说明

- 存在 `LANGS.md` 时启用多语言构建。
- 会自动检测 `GLOSSARY.md`。
- `static/` 目录会被原样复制到站点根目录 —— `CNAME`、`.nojekyll` 之类的文件应该放在那里。
- `mdpress init` 可以从现有的 Markdown 文件生成初始的 `book.yaml`。
- `mdpress validate --strict` 会因为无法识别的配置键之类的告警而失败，因此可用作 CI 门禁。
