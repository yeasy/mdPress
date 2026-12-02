# 用 mdpress doctor 检查环境

如果书稿只在某台电脑上构建失败，或你想知道这台电脑能生成哪种 PDF，可以到书稿目录运行 `mdpress doctor`。它会检查构建环境，尝试加载书稿，并检查章节之间的链接。如果正在书稿的上一级目录，可以直接指定书稿文件夹。

```sh
mdpress doctor my-book
```

## 各项检查的含义

| 看到的提示 | 怎么处理 |
| --- | --- |
| 找不到 Chrome 或 Chromium | 使用 `--format pdf` 需要安装浏览器。已安装 Typst 命令行工具时，可改用 `--format typst`。只有文字和图片的书即使缺少 PDF 工具，也能生成 HTML、网站或 EPUB。 |
| 缺少中日韩字体 | 如果 PDF 中的汉字、日文或韩文显示异常，请在生成 PDF 的电脑上检查字体。 |
| 缓存目录尚未创建 | 首次构建时可以自动创建。用 `mdpress cache info` 查看配置的缓存位置。 |
| 找不到 Git 或连不上 GitHub | 直接从 GitHub 仓库地址构建时需要检查这两项。如果书稿和资源都在本机，可以离线构建。 |
| 某个插件检查失败 | 核对 `book.yaml` 中的可执行文件路径。运行 `mdpress doctor --verbose` 可查看插件响应的详情。 |
| 无法使用 PlantUML | 如果书稿中有 PlantUML 图表，需要配置渲染工具，否则成品会显示图表源码。 |

报告还会列出运行平台和编译这一版 mdPress 所用的 Go 版本。预编译的命令行工具已经包含 Go 运行时。[安装指南](../getting-started/installation.md) · [故障排查](common-issues.md)

## 核对书稿

- **`book.yaml` 中已经列出章节。** 这种书稿可以没有 `SUMMARY.md`。如果配置文件用了其他名称，运行 doctor 时传入与构建命令相同的 `--config` 路径。
- **书稿中只有 Markdown 文件。** doctor 会像构建时一样自动查找章节。若提示找不到书稿，核对指定的文件夹，加入一个章节，或运行 `mdpress quickstart my-book` 在新目录中创建示例书。
- **某个链接指向书稿以外的章节。** 核对提示中的来源文件和目标路径。如果目标文件属于本书，把它加入目录。运行 `mdpress validate` 可以进一步检查本地链接、图片和标题锚点。

## 报告

用 `--report` 保存检查结果。需要把报告附在问题单中时选 `.md`，需要用脚本读取时选 `.json`。建议把报告写到书稿目录以外，以免 Markdown 报告被自动收录为章节。

```sh
mdpress doctor my-book --report doctor-report.md
mdpress doctor my-book --report doctor-report.json
```

JSON 中的 `project_loadable` 表示能否加载书稿，`top_level_chapters` 是顶层章节数。`chromium_available` 和 `typst_available` 表示对应的 PDF 工具是否可用。`warnings` 字段出现时，其中可能同时包含警告和错误信息。

## 在 CI 中使用

需要让自动化任务在检查发现错误时停止，可加上 `--strict`。例如，明确指定的配置文件无法读取、插件不可用、两种 PDF 工具都缺失，都会让命令失败。一般警告不影响退出状态。特别要注意，已存在的空目录只会触发警告。需要确认书稿存在时，可检查报告中的 `project_loadable`，或运行 `mdpress validate`。默认模式只报告检查结果，但目标目录无效、报告无法写入等情况仍会让命令失败。

发布打印版时，可以依次检查环境、检查书稿，再真正生成 PDF。给 `validate` 加上 `--strict` 后，书稿中的警告也会让检查失败。

```sh
mdpress doctor my-book --strict --report doctor-report.json
mdpress validate my-book --strict
mdpress build my-book --format pdf
```

如果任务只发布网站，检查书稿后直接运行 `mdpress build my-book --format site` 即可。[自动构建与发布](../best-practices/ci-cd.md)
